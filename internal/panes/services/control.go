package services

import (
	"context"
	"errors"
	"net"
	"slices"
	"strconv"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/config"
)

type inspectMsg struct {
	err    error
	result *v1.ServiceControlInspectResult
	key    string
	stamp  stamp
	id     requestID
}

type executeMsg struct {
	err    error
	result *v1.ServiceControlExecuteResult
	stamp  stamp
	id     requestID
}

type confirmation struct {
	target     *v1.ServiceControlRef
	key        string
	host       string
	hostID     string
	inspection requestID
	offset     int
	action     v1.ServiceControlAction
}

type executionReport struct {
	err    error
	target *v1.ServiceControlRef
	result *v1.ServiceControlExecuteResult
	host   string
	action v1.ServiceControlAction
}

func (m *Model) invalidateInspection() {
	if m.inspectCancel != nil {
		m.inspectCancel()
		m.inspectCancel = nil
	}
	m.inspectID++
	m.inspectPending = false
	m.inspectAction = v1.ServiceControlAction_SERVICE_CONTROL_ACTION_UNSPECIFIED
	m.inspection = nil
	m.inspectionKey = ""
	m.confirm = nil
}

func (m *Model) beginInspect(action v1.ServiceControlAction) tea.Cmd {
	if m.executing {
		m.notice = "A native operation is already in flight. No second submission is allowed."
		return nil
	}
	m.invalidateInspection()
	m.details = true
	m.resizeTable()
	row := m.selected()
	if row == nil {
		m.notice = "No loaded unit is selected. An empty observation is not proof that no units exist."
		return nil
	}
	if !m.active || m.sdk == nil || m.ctx == nil || m.ctx.Err() != nil {
		m.notice = "Disconnected: cached rows cannot authorize control. Connect and inspect this exact unit again."
		return nil
	}
	if row.native.GetManager() == "" {
		m.notice = "Native manager is unknown; no control target can be inspected."
		return nil
	}
	ctx, cancel := context.WithTimeout(m.ctx, inspectionTimeout)
	m.inspectCancel = cancel
	m.inspectPending = true
	m.inspectAction = action
	m.notice = "Inspecting exact native unit and explicit action grants…"
	selector := &v1.ServiceControlInspectRequest{
		Manager: row.native.GetManager(), Scope: row.scope, Unit: row.native.GetName(),
	}
	current, id, key, sdk := m.stamp(), m.inspectID, row.key, m.sdk
	return func() tea.Msg {
		defer cancel()
		result, err := sdk.ServiceInspect(ctx, selector)
		return inspectMsg{stamp: current, id: id, key: key, result: result, err: err}
	}
}

func (m *Model) inspected(message *inspectMsg) {
	if !m.accepts(message.stamp) || message.id != m.inspectID || !m.inspectPending ||
		message.key != m.table.Selected() {
		return
	}
	if m.inspectCancel != nil {
		m.inspectCancel()
		m.inspectCancel = nil
	}
	m.inspectPending = false
	if message.err != nil {
		m.notice = "Inspection unavailable: " + statusText(message.err) + ". No service control is enabled."
		return
	}
	row := m.selected()
	if !inspectionMatches(message.result, row, m.sdk.InstanceID()) {
		m.notice = "Inspection target or manager generation is invalid. Control remains disabled; inspect again."
		return
	}
	m.inspection, m.inspectionKey = message.result, message.key
	m.notice = "Fresh native inspection. Grants do not guarantee native permission."
	if len(message.result.GetAllowedActions()) == 0 {
		m.notice = "Read-only policy: no actions are explicitly granted for this exact unit."
	}
	if m.inspectAction != v1.ServiceControlAction_SERVICE_CONTROL_ACTION_UNSPECIFIED {
		m.confirmInspectedAction()
	}
	m.resizeTable()
}

func inspectionMatches(result *v1.ServiceControlInspectResult, row *serviceRow, instance string) bool {
	if result == nil || row == nil || instance == "" {
		return false
	}
	reference := result.GetReference()
	return reference.GetInstanceId() == instance && reference.GetManagerGeneration() != "" &&
		reference.GetManager() == row.native.GetManager() && reference.GetScope() == row.scope &&
		reference.GetUnit() == row.native.GetName()
}

func (m *Model) requestAction(action v1.ServiceControlAction) tea.Cmd {
	if m.executing {
		m.notice = "A native operation is already in flight. No second submission is allowed."
		return nil
	}
	if m.inspection == nil || m.inspectionKey != m.table.Selected() {
		m.details = true
		m.notice = "Enter inspects this exact unit first. Only explicitly granted actions can be requested."
		m.resizeTable()
		return nil
	}
	if !slices.Contains(m.inspection.GetAllowedActions(), action) {
		m.notice = "Read-only for " + actionName(
			action,
		) + ": this action is not explicitly granted for this exact unit."
		return nil
	}
	// Reinspect even when details are cached; only this fresh response can open confirmation.
	return m.beginInspect(action)
}

func (m *Model) confirmInspectedAction() {
	if !slices.Contains(m.inspection.GetAllowedActions(), m.inspectAction) {
		m.notice = "Policy changed: " + actionName(
			m.inspectAction,
		) + " is not explicitly granted. Nothing was submitted."
		return
	}
	m.confirm = &confirmation{
		target: copyReference(m.inspection.GetReference()), action: m.inspectAction,
		key: m.inspectionKey, inspection: m.inspectID, host: m.host,
		hostID: m.metadata.GetHostId(),
	}
	m.notice = ""
}

func (m *Model) confirmUpdate(message tea.Msg) tea.Cmd {
	if key, ok := message.(tea.KeyPressMsg); ok {
		switch key.String() {
		case keyEscape, "n":
			m.confirm = nil
			m.notice = "Confirmation canceled. Nothing was submitted."
			return nil
		case "y":
			return m.submitConfirmed()
		case "down", "j":
			m.scrollConfirmation(1)
		case "up", "k":
			m.scrollConfirmation(-1)
		case "pgdown", "ctrl+d", "end", "G":
			m.scrollConfirmation(m.height)
		case "pgup", "ctrl+u", "home", "g":
			m.scrollConfirmation(-m.height)
		}
	}
	if wheel, ok := message.(tea.MouseWheelMsg); ok {
		switch wheel.Button {
		case ansi.MouseWheelDown:
			m.scrollConfirmation(wheelScrollRows)
		case ansi.MouseWheelUp:
			m.scrollConfirmation(-wheelScrollRows)
		case ansi.MouseNone, ansi.MouseLeft, ansi.MouseMiddle, ansi.MouseRight,
			ansi.MouseWheelLeft, ansi.MouseWheelRight, ansi.MouseBackward, ansi.MouseForward,
			ansi.MouseButton10, ansi.MouseButton11:
			return nil
		}
	}
	return nil
}

func (m *Model) submitConfirmed() tea.Cmd {
	if m.executing || m.confirm == nil {
		return nil
	}
	if !m.confirmationCurrent() {
		m.invalidateInspection()
		m.notice = "Confirmation is stale. Nothing was submitted; inspect the exact unit again."
		return nil
	}
	if !m.confirmationReviewed() {
		m.notice = "Review the full exact target with Down/PgDn before confirming."
		return nil
	}
	request := &v1.ServiceControlExecuteRequest{
		Target: copyReference(m.confirm.target), Action: m.confirm.action,
	}
	m.execution = &executionReport{
		target: copyReference(request.GetTarget()),
		action: request.GetAction(),
		host:   m.confirm.host,
	}
	m.invalidateInspection()
	m.executeID++
	m.executing = true
	m.notice = "Native submission in progress. Cancellation or disconnect does not undo possible effects."
	m.resizeTable()
	ctx, cancel := context.WithTimeout(m.ctx, executionTimeout)
	current, id, sdk := m.stamp(), m.executeID, m.sdk
	return func() tea.Msg {
		defer cancel()
		result, err := sdk.ServiceExecute(ctx, request)
		return executeMsg{stamp: current, id: id, result: result, err: err}
	}
}

func (m *Model) confirmationCurrent() bool {
	return m.active && m.ctx != nil && m.ctx.Err() == nil && m.sdk != nil &&
		m.confirm.inspection == m.inspectID && m.confirm.key == m.table.Selected() &&
		m.inspectionKey == m.confirm.key && sameReference(m.confirm.target, m.inspection.GetReference()) &&
		m.confirm.target.GetInstanceId() == m.sdk.InstanceID() &&
		slices.Contains(m.inspection.GetAllowedActions(), m.confirm.action)
}

func (m *Model) executed(message *executeMsg) tea.Cmd {
	if !m.accepts(message.stamp) || message.id != m.executeID || !m.executing || m.execution == nil {
		return nil
	}
	m.executing = false
	m.execution.err = message.err
	if message.err == nil && !executionMatches(message.result, m.execution) {
		m.execution.err = errors.New(
			"broker result did not match the exact confirmed unit, action and manager generation",
		)
	}
	if m.execution.err != nil {
		m.notice = "No automatic retry. Enter must obtain a fresh inspection before another action."
		m.resizeTable()
		return nil
	}
	m.execution.result = message.result
	m.notice = "Native result received. No automatic retry; Enter inspects again before any new action."
	m.resizeTable()
	if knownChange(message.result) {
		return m.startWatch("Refreshing observations after the native operation; submission is not completion.")
	}
	return nil
}

func executionMatches(result *v1.ServiceControlExecuteResult, report *executionReport) bool {
	return result != nil && sameReference(result.GetTarget(), report.target) && result.GetAction() == report.action
}

func knownChange(result *v1.ServiceControlExecuteResult) bool {
	if result.GetAfter() != nil {
		return true
	}
	return result.GetSubmission() == v1.ServiceControlSubmission_SERVICE_CONTROL_SUBMISSION_SUBMITTED &&
		result.GetOutcome() != v1.ServiceControlOutcome_SERVICE_CONTROL_OUTCOME_UNKNOWN &&
		result.GetOutcome() != v1.ServiceControlOutcome_SERVICE_CONTROL_OUTCOME_UNSPECIFIED
}

func sameReference(left, right *v1.ServiceControlRef) bool {
	return left != nil && right != nil && left.GetInstanceId() == right.GetInstanceId() &&
		left.GetManagerGeneration() == right.GetManagerGeneration() && left.GetManager() == right.GetManager() &&
		left.GetScope() == right.GetScope() && left.GetUnit() == right.GetUnit()
}

func copyReference(reference *v1.ServiceControlRef) *v1.ServiceControlRef {
	return &v1.ServiceControlRef{
		InstanceId: reference.GetInstanceId(), Manager: reference.GetManager(), Scope: reference.GetScope(),
		Unit: reference.GetUnit(), ManagerGeneration: reference.GetManagerGeneration(),
	}
}

func actionForKey(key string) v1.ServiceControlAction {
	switch key {
	case "s":
		return v1.ServiceControlAction_SERVICE_CONTROL_ACTION_START
	case "x":
		return v1.ServiceControlAction_SERVICE_CONTROL_ACTION_STOP
	case "r":
		return v1.ServiceControlAction_SERVICE_CONTROL_ACTION_RESTART
	case "l":
		return v1.ServiceControlAction_SERVICE_CONTROL_ACTION_RELOAD
	default:
		return v1.ServiceControlAction_SERVICE_CONTROL_ACTION_UNSPECIFIED
	}
}

func actionName(action v1.ServiceControlAction) string {
	switch action {
	case v1.ServiceControlAction_SERVICE_CONTROL_ACTION_START:
		return "start"
	case v1.ServiceControlAction_SERVICE_CONTROL_ACTION_STOP:
		return "stop"
	case v1.ServiceControlAction_SERVICE_CONTROL_ACTION_RESTART:
		return "restart"
	case v1.ServiceControlAction_SERVICE_CONTROL_ACTION_RELOAD:
		return "reload"
	case v1.ServiceControlAction_SERVICE_CONTROL_ACTION_UNSPECIFIED:
		return "unspecified"
	default:
		return labelUnknown
	}
}

func hostLabel(server *config.Server) string {
	if server.Local {
		if server.Name != "" {
			return "local broker (" + server.Name + ")"
		}
		return "local broker"
	}
	port := server.Port
	if port == 0 {
		port = 22
	}
	endpoint := net.JoinHostPort(server.Host, strconv.FormatUint(uint64(port), 10))
	if server.User != "" {
		endpoint = server.User + "@" + endpoint
	}
	if server.Name != "" {
		endpoint += " (" + server.Name + ")"
	}
	return endpoint
}
