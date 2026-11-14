package processes

import (
	"context"
	"errors"
	"slices"
	"strconv"

	tea "charm.land/bubbletea/v2"

	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"
)

const (
	signalTerminate = 15
	signalKill      = 9
)

type capabilitiesMsg struct {
	reason  string
	stamp   messageStamp
	allowed bool
}

type signalConfirmation struct {
	reference *v1.ProcessRef
	key       string
	recordID  string
	name      string
	label     string
	phrase    string
	signal    int32
}

type signalMsg struct {
	status string
	stamp  messageStamp
}

func capabilitiesCommand(ctx context.Context, broker *client.Client, stamp messageStamp) tea.Cmd {
	return func() tea.Msg {
		requestContext, cancel := context.WithTimeout(ctx, requestTimeout)
		defer cancel()
		for _, id := range [...]string{processControlID, processProbeID} {
			capability, err := getCapability(requestContext, broker, id)
			if err != nil {
				return capabilitiesMsg{stamp: stamp, reason: "capability unavailable: " + errorText(err)}
			}
			if capability == nil {
				return capabilitiesMsg{stamp: stamp, reason: id + " capability was not returned"}
			}
			status := capability.GetStatus()
			if status != v1.CapabilityStatus_AVAILABLE && status != v1.CapabilityStatus_DEGRADED {
				return capabilitiesMsg{stamp: stamp, reason: id + " " + status.String() + ": " +
					safeFact(capability.GetReason())}
			}
			if !slices.Contains(capability.GetDescriptor_().GetOperations(), v1.Operation_EXECUTE) {
				return capabilitiesMsg{stamp: stamp, reason: id + " does not advertise typed process EXECUTE"}
			}
		}
		return capabilitiesMsg{stamp: stamp, allowed: true}
	}
}

func getCapability(ctx context.Context, broker *client.Client, id string) (*v1.Capability, error) {
	batch, err := broker.Call(ctx, &v1.Request{Probe: capabilitiesProbeID, Operation: v1.Operation_GET, Id: id})
	if err != nil {
		return nil, err
	}
	for _, record := range batch.GetRecords() {
		capability := record.GetCapability()
		if record.GetId() == id && capability.GetDescriptor_().GetId() == id {
			return capability, nil
		}
	}
	return nil, &client.Error{Code: v1.Code_UNSUPPORTED, Message: id + " capability missing from response"}
}

func (model *Model) applyCapabilities(message *capabilitiesMsg) {
	if !model.valid(message.stamp) || message.stamp != model.capsStamp {
		return
	}
	model.nativeControl, model.controlReason = message.allowed, message.reason
}

func (model *Model) controlDisabledReason() string {
	switch {
	case !model.active:
		return noActiveSession
	case !model.profileControl:
		return "Server.ProcessControl is false; service grants never authorize process signals"
	case !model.nativeControl:
		return model.controlReason
	case !model.continuous || model.loading || !model.committed:
		return "no current committed baseline; r resync"
	case model.actionPending:
		return "one signal is pending; outcome not yet known"
	case model.width < 56 || model.height < 12:
		return "confirmation needs 56×12 cells"
	}
	row := model.selectedRow()
	if row == nil {
		return "no selected lifetime"
	}
	if !row.Qualified {
		return "selected process lacks a complete lifetime identity"
	}
	return ""
}

func (model *Model) confirmSignal(signal int32, label string) tea.Cmd {
	if reason := model.controlDisabledReason(); reason != "" {
		model.actionStatus = "Signal disabled: " + reason
		return nil
	}
	row := model.selectedRow()
	reference := copyReference(row.Record.GetProcess().GetRef())
	model.confirmation = &signalConfirmation{
		reference: reference, key: row.Key, recordID: row.Record.GetId(),
		name: safeFact(row.Record.GetProcess().GetName()), label: label, signal: signal,
		phrase: label + " " + processTarget(reference),
	}
	model.confirmInput.Reset()
	model.actionStatus = "Confirmation required; no signal sent"
	model.inputStamp = model.nextStamp()
	model.layout()
	return wrapInputCommand(model.viewContext, model.inputStamp, model.confirmInput.Focus())
}

func (model *Model) confirmationKey(message tea.KeyPressMsg) tea.Cmd {
	switch message.String() {
	case keyEscape:
		model.clearConfirmation()
		model.actionStatus = "Signal cancelled; no request sent"
		return nil
	case keyEnter:
		return model.submitSignal()
	default:
		return model.updateInput(message)
	}
}

func (model *Model) submitSignal() tea.Cmd {
	confirmation := model.confirmation
	if model.confirmInput.Value() != confirmation.phrase {
		model.actionStatus = "Confirmation does not match; no signal sent"
		return nil
	}
	if reason := model.controlDisabledReason(); reason != "" {
		model.clearConfirmation()
		model.actionStatus = "Signal disabled: " + reason
		return nil
	}
	if _, present := model.forest.byKey[confirmation.key]; !present {
		model.clearConfirmation()
		model.actionStatus = "Signal cancelled: target lifetime is no longer in the committed view"
		return nil
	}
	model.clearConfirmation()
	model.actionPending, model.actionStamp = true, model.nextStamp()
	model.actionStatus = "Signal pending: " + confirmation.label + " " + processTarget(confirmation.reference)
	ctx, cancel := context.WithTimeout(model.viewContext, requestTimeout)
	model.cancelAction = cancel
	return signalCommand(ctx, cancel, model.broker, confirmation, model.actionStamp)
}

func signalCommand(
	ctx context.Context, cancel context.CancelFunc, broker *client.Client,
	target *signalConfirmation, stamp messageStamp,
) tea.Cmd {
	return func() tea.Msg {
		defer cancel()
		batch, err := broker.Call(ctx, &v1.Request{
			Probe: processProbeID, Operation: v1.Operation_EXECUTE, Id: target.recordID,
			Action: &v1.Action{Process: target.reference, Signal: target.signal},
		})
		prefix := target.label + " " + processTarget(target.reference) + ": "
		if err != nil {
			outcome := "Broker reports "
			if unknownSignalOutcome(err) {
				outcome = "Outcome UNKNOWN; no automatic retry: "
			}
			return signalMsg{stamp: stamp, status: outcome + prefix + errorText(err)}
		}
		if batch.GetMetadata().GetSource() == "" {
			return signalMsg{stamp: stamp, status: "Outcome UNKNOWN; no native source evidence: " + prefix}
		}
		return signalMsg{stamp: stamp, status: "Native signal accepted: " + prefix +
			knownText(batch.GetMetadata().GetSource()) + "; process exit unverified"}
	}
}

func unknownSignalOutcome(err error) bool {
	remote, ok := errors.AsType[*client.Error](err)
	if !ok {
		return true
	}
	return remote.Code == v1.Code_TRANSPORT || remote.Code == v1.Code_CANCELLED ||
		remote.Code == v1.Code_DEADLINE_EXCEEDED || remote.Code == v1.Code_INTERNAL
}

func processTarget(reference *v1.ProcessRef) string {
	return strconv.FormatUint(uint64(reference.GetPid()), 10) + "/" +
		strconv.FormatUint(reference.GetStartToken(), 10)
}

func (model *Model) applySignal(message *signalMsg) {
	if !model.valid(message.stamp) || message.stamp != model.actionStamp {
		return
	}
	model.cancelAction, model.actionPending, model.actionStatus = nil, false, message.status
}

func (model *Model) cancelSignal() {
	if model.cancelAction != nil {
		model.cancelAction()
	}
	model.cancelAction = nil
	if model.actionPending {
		model.actionStatus = "Outcome UNKNOWN; no automatic retry: " + model.actionStatus
	}
	model.actionPending, model.actionStamp = false, messageStamp{}
}

func (model *Model) clearConfirmation() {
	model.confirmation = nil
	model.confirmInput.Reset()
	model.confirmInput.Blur()
	model.inputStamp = messageStamp{}
	model.layout()
}
