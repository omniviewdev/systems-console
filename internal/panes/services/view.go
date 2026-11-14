package services

import (
	"errors"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"

	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	maxDetailLines     = 256
	detailLineCapacity = 32
	detailFrameLines   = 3
	confirmFrameLines  = 4
)

// View returns pane content only; the root owns the terminal frame and alternate screen.
func (m *Model) View() tea.View {
	if m.width < minPaneWidth || m.height < minPaneHeight {
		return tea.View{
			Content: ui.Clip(
				"Services needs at least 48 columns × 12 rows; enlarge the pane. No control confirmation is available.",
				m.width,
			),
		}
	}
	if m.confirm != nil {
		return tea.View{Content: m.confirmView()}
	}
	if m.details {
		return tea.View{Content: m.detailView()}
	}
	return tea.View{Content: m.listView()}
}

func (m *Model) listView() string {
	var out strings.Builder
	out.Grow(m.width * m.height)
	m.writeLine(&out, m.theme.Heading.Render(ui.Safe("Services · "+knownLabel(m.host))))
	m.writeLine(&out, ui.Safe(m.coverageLine()))
	m.writeLine(&out, ui.Safe(m.observationLine()))
	m.writeLine(&out, m.theme.Dim.Render(ui.Safe(m.sourceLine())))
	if m.search.Focused() {
		m.writeLine(&out, m.search.View())
	} else {
		m.writeLine(&out, "Loaded-unit filter: /"+ui.Safe(m.search.Value()))
	}
	notice := m.notice
	if notice == "" {
		notice = "Read-only until fresh exact-unit inspection; observation never grants control."
	}
	m.writeLine(&out, m.theme.Warning.Render(ui.Safe(notice)))
	out.WriteString(m.table.View(m.theme, &m.rows))
	if m.rows.Len() == 0 {
		out.WriteByte('\n')
		out.WriteString(ui.Clip("No visible loaded units. This does not prove an empty all-unit inventory.", m.width))
	}
	out.WriteByte('\n')
	m.writeLine(
		&out,
		m.theme.Dim.Render("Enter details · / filter · R refresh · s start · x stop · r restart · l reload"),
	)
	out.WriteString(ui.Clip(m.theme.Dim.Render(ui.Safe(m.executionSummary())), m.width))
	return out.String()
}

func (m *Model) writeLine(out *strings.Builder, value string) {
	out.WriteString(ui.Clip(value, m.width))
	out.WriteByte('\n')
}

func (m *Model) coverageLine() string {
	return strconv.Itoa(m.rows.Len()) + " shown / " + strconv.Itoa(len(m.rows.records)) + " loaded · " + m.coverage()
}

func (m *Model) coverage() string {
	switch m.metadata.GetSource() {
	case "linux:systemd-system-bus":
		return "loaded system .service units only; unloaded files and user managers excluded"
	case "windows:local-service-control-manager":
		return "readable local SCM services only; drivers excluded; control unsupported"
	default:
		return "native coverage unknown; only received records are shown"
	}
}

func (m *Model) observationLine() string {
	mode := "cached/not current"
	if m.live {
		mode = "live sampled"
	}
	partial := labelUnknown
	if m.metadata != nil {
		partial = "no"
		if m.metadata.GetPartial() || m.syncState == v1.SyncState_PARTIAL || m.rows.unrecognized != 0 {
			partial = "yes"
		}
	}
	gap := "none reported (sampling can miss transitions)"
	if m.gap {
		gap = "detected; fresh baseline does not restore lost history"
	}
	return mode + " · age " + observationAge(m.observed, time.Now()) + " · partial " + partial +
		" · lost " + strconv.FormatUint(m.lost, 10) + " · gap " + gap
}

func (m *Model) sourceLine() string {
	line := m.status + " · source " + knownLabel(m.metadata.GetSource())
	if limitations := m.metadata.GetLimitations(); len(limitations) != 0 {
		line += " · " + limitations[0]
	}
	return line
}

func observationAge(observed int64, now time.Time) string {
	if observed <= 0 {
		return labelUnknown
	}
	age := now.Sub(time.Unix(0, observed))
	if age < 0 {
		return "clock skew (future timestamp)"
	}
	if age < time.Second {
		return "<1s"
	}
	return age.Truncate(time.Second).String()
}

func (m *Model) detailView() string {
	lines := m.detailLines()
	height := m.height - detailFrameLines
	offset := min(m.detailOffset, max(0, len(lines)-height))
	var out strings.Builder
	out.Grow(m.width * m.height)
	m.writeLine(&out, m.theme.Heading.Render(ui.Safe("Service details · "+m.host)))
	for _, line := range lines[offset:min(len(lines), offset+height)] {
		m.writeLine(&out, line)
	}
	m.writeLine(&out, m.theme.Warning.Render(ui.Safe(m.notice)))
	out.WriteString(
		ui.Clip(
			m.theme.Dim.Render("Esc units · ↑↓/PgUp/PgDn scroll · Enter inspect · s/x/r/l action · R refresh"),
			m.width,
		),
	)
	return out.String()
}

func (m *Model) detailLines() []string {
	lines := make([]string, 0, detailLineCapacity)
	if row := m.selected(); row != nil {
		native := row.native
		lines = append(
			lines,
			"Exact observed unit: "+native.GetName(),
			"Manager: "+knownLabel(native.GetManager())+" · scope: "+row.scope,
			"Observed state: "+knownLabel(
				native.GetLoadState(),
			)+" / "+knownLabel(
				native.GetActiveState(),
			)+" / "+knownLabel(
				native.GetSubState(),
			),
			"Description: "+knownLabel(native.GetDescription()),
			"Main PID association: "+observedPID(native.GetMainPid())+"; never a process-control reference",
			"Dependencies observed: "+strconv.Itoa(
				len(native.GetRequires()),
			)+" requires / "+strconv.Itoa(
				len(native.GetWants()),
			)+" wants; missing properties may be unknown",
		)
	} else {
		lines = append(lines, "No selected loaded unit. This is not proof that no native units exist.")
	}
	lines = append(lines, m.coverageLine(), m.observationLine(), "Observation: "+m.status,
		"Source: "+knownLabel(m.metadata.GetSource())+" · "+enumerationText(m.metadata))
	for _, limitation := range m.metadata.GetLimitations() {
		lines = append(lines, "Observation limit: "+limitation)
	}
	if m.rows.unrecognized != 0 {
		lines = append(
			lines,
			"Partial: "+strconv.Itoa(m.rows.unrecognized)+" records lacked a usable native service identity",
		)
	}
	lines = append(lines, m.inspectionLines()...)
	lines = append(lines, m.executionLines()...)
	return wrapLines(lines, m.width, maxDetailLines)
}

func (m *Model) inspectionLines() []string {
	if m.inspectPending {
		return []string{"Inspection pending: native state and grants are unknown; all controls disabled."}
	}
	if m.inspection == nil {
		return []string{
			"No current native inspection. Enter inspects this exact unit; cached observation cannot authorize control.",
		}
	}
	inspection := m.inspection
	reference := inspection.GetReference()
	lines := []string{
		"Fresh inspection: " + optionalText(
			inspection.LoadState,
		) + " / " + optionalText(
			inspection.ActiveState,
		) + " / " + optionalText(
			inspection.SubState,
		),
		"Inspected MainPID: " + optionalPID(inspection.MainPid) + "; association only",
		"Broker instance: " + reference.GetInstanceId(),
		"Manager generation: " + reference.GetManagerGeneration(),
		"Explicitly allowed actions: " + allowedActions(
			inspection.GetAllowedActions(),
		) + "; native permission remains separate",
	}
	for _, limitation := range inspection.GetLimitations() {
		lines = append(lines, "Inspection limit: "+limitation)
	}
	return lines
}

func (m *Model) executionSummary() string {
	if m.execution == nil {
		return "MainPID is observation only. No elevation, shell fallback, or implicit service grants."
	}
	target := actionName(m.execution.action) + " " + m.execution.target.GetUnit() + " @ " + m.execution.host
	if m.executing {
		return "Last operation: submission pending / outcome unknown · " + target + " · Enter details"
	}
	if m.execution.err != nil {
		return "Last operation: " + statusText(m.execution.err) + " / outcome unknown; no automatic retry · " + target
	}
	result := m.execution.result
	return "Last operation: " + submissionName(
		result.GetSubmission(),
	) + " / " + outcomeName(
		result.GetOutcome(),
	) + " · " + target + " · Enter details"
}

func (m *Model) executionLines() []string {
	if m.execution == nil {
		return nil
	}
	report := m.execution
	lines := []string{
		"Last exact operation: " + actionName(report.action) + " " + report.target.GetUnit(),
		"Operation host: " + report.host,
		"Operation manager/scope: " + report.target.GetManager() + "/" + report.target.GetScope() + " · generation: " + report.target.GetManagerGeneration(),
	}
	if m.executing {
		return append(
			lines,
			"Submission: pending; not yet established",
			"Outcome: unknown; disconnect/cancellation does not undo effects. No automatic retry.",
		)
	}
	if report.err != nil {
		return append(lines, errorResultLines(report.err)...)
	}
	result := report.result
	lines = append(lines,
		"Submission: "+submissionName(result.GetSubmission())+" (queued is not completed)",
		"Outcome: "+outcomeName(result.GetOutcome()),
		"Native job: "+knownLabel(result.GetJob()),
		"Native result: "+knownLabel(result.GetNativeResult()),
		"No automatic retry. Enter obtains fresh state and grants before another operation.",
	)
	if after := result.GetAfter(); after != nil {
		lines = append(
			lines,
			"Post-operation state: "+optionalText(
				after.LoadState,
			)+" / "+optionalText(
				after.ActiveState,
			)+" / "+optionalText(
				after.SubState,
			),
			"Post-operation manager generation: "+after.GetReference().
				GetManagerGeneration()+
				"; this does not enable another action",
		)
		for _, limitation := range after.GetLimitations() {
			lines = append(lines, "Post-operation limit: "+limitation)
		}
	}
	for _, limitation := range result.GetLimitations() {
		lines = append(lines, "Operation limit: "+limitation)
	}
	return lines
}

func errorResultLines(err error) []string {
	lines := []string{"Operation status: " + statusText(err)}
	if status, ok := errors.AsType[*client.Error](err); ok &&
		(status.Code == v1.Code_POLICY_DENIED || status.Code == v1.Code_STALE_IDENTITY ||
			status.Code == v1.Code_INVALID_ARGUMENT || status.Code == v1.Code_UNSUPPORTED) {
		lines = append(lines, "Submission: not submitted (policy, identity, or provider rejected the request)")
	} else {
		lines = append(lines, "Submission: unknown; native effects may have occurred")
	}
	return append(lines, "Outcome: unknown; no automatic retry. Inspect the exact unit again before another operation.")
}

func (m *Model) detailUpdate(message tea.Msg) {
	step := 0
	if key, ok := message.(tea.KeyPressMsg); ok {
		switch key.String() {
		case "down", "j":
			step = 1
		case "up", "k":
			step = -1
		case "pgdown", "ctrl+d", "end", "G":
			step = m.height - detailFrameLines
		case "pgup", "ctrl+u", "home", "g":
			step = -(m.height - detailFrameLines)
		}
	}
	if wheel, ok := message.(tea.MouseWheelMsg); ok {
		switch wheel.Button {
		case ansi.MouseWheelDown:
			step = wheelScrollRows
		case ansi.MouseWheelUp:
			step = -wheelScrollRows
		case ansi.MouseNone, ansi.MouseLeft, ansi.MouseMiddle, ansi.MouseRight,
			ansi.MouseWheelLeft, ansi.MouseWheelRight, ansi.MouseBackward, ansi.MouseForward,
			ansi.MouseButton10, ansi.MouseButton11:
			return
		}
	}
	if step != 0 {
		m.detailOffset = min(
			max(0, m.detailOffset+step),
			max(0, len(m.detailLines())-max(1, m.height-detailFrameLines)),
		)
	}
}

func (m *Model) confirmLines() []string {
	pending := m.confirm
	return wrapLines([]string{
		"Action: " + actionName(pending.action),
		"Exact host: " + pending.host,
		"Native host ID: " + knownLabel(pending.hostID),
		"Exact unit: " + pending.target.GetUnit(),
		"Manager/scope: " + pending.target.GetManager() + "/" + pending.target.GetScope(),
		"Inspected manager generation: " + pending.target.GetManagerGeneration(),
		"Broker instance: " + pending.target.GetInstanceId(),
		"Operational impact: " + operationImpact(pending.action),
		"Native permission is separate from the explicit broker grant.",
		"Submission can outlive cancellation or disconnect. Unknown outcomes are never retried automatically.",
		"Only y confirms this exact action. Enter does not submit. n or Esc cancels.",
	}, m.width, 0)
}

func (m *Model) confirmView() string {
	lines := m.confirmLines()
	height := m.height - confirmFrameLines
	offset := min(m.confirm.offset, max(0, len(lines)-height))
	var out strings.Builder
	out.Grow(m.width * m.height)
	m.writeLine(&out, m.theme.Danger.Render("Confirm native service operation"))
	for _, line := range lines[offset:min(len(lines), offset+height)] {
		m.writeLine(&out, line)
	}
	m.writeLine(&out, m.theme.Warning.Render(ui.Safe(m.notice)))
	m.writeLine(
		&out,
		"Review "+strconv.Itoa(
			offset+1,
		)+"–"+strconv.Itoa(
			min(len(lines), offset+height),
		)+"/"+strconv.Itoa(
			len(lines),
		)+" lines; scroll to the end before confirming.",
	)
	out.WriteString(ui.Clip(m.theme.Danger.Render("y submit once · n/Esc cancel · ↑↓/PgUp/PgDn scroll"), m.width))
	return out.String()
}

func (m *Model) scrollConfirmation(step int) {
	height := max(1, m.height-confirmFrameLines)
	m.confirm.offset = min(max(0, m.confirm.offset+step), max(0, len(m.confirmLines())-height))
}

func (m *Model) confirmationReviewed() bool {
	if m.width < minPaneWidth || m.height < minPaneHeight {
		return false
	}
	lines := m.confirmLines()
	height := m.height - confirmFrameLines
	offset := min(m.confirm.offset, max(0, len(lines)-height))
	return offset+height >= len(lines)
}

func operationImpact(action v1.ServiceControlAction) string {
	switch action {
	case v1.ServiceControlAction_SERVICE_CONTROL_ACTION_START:
		return "Start may activate dependencies, launch processes, and expose workload resources."
	case v1.ServiceControlAction_SERVICE_CONTROL_ACTION_STOP:
		return "Stop interrupts this service and can disrupt dependent workloads or connectivity."
	case v1.ServiceControlAction_SERVICE_CONTROL_ACTION_RESTART:
		return "Restart interrupts availability, replaces service processes, and can disrupt dependent workloads or connectivity."
	case v1.ServiceControlAction_SERVICE_CONTROL_ACTION_RELOAD:
		return "Reload invokes this unit's native configuration reload; traffic or dependent workloads may be disrupted. This is not manager reload."
	case v1.ServiceControlAction_SERVICE_CONTROL_ACTION_UNSPECIFIED:
		return "No valid operation is selected."
	default:
		return "Unknown operation; do not submit."
	}
}

func wrapLines(values []string, width, limit int) []string {
	lines := make([]string, 0, len(values))
	for _, value := range values {
		for line := range strings.SplitSeq(ansi.Hardwrap(ui.Safe(value), max(1, width), true), "\n") {
			if limit > 0 && len(lines) == limit-1 {
				return append(lines, ui.Clip("Additional detail text omitted; completeness is not implied.", width))
			}
			lines = append(lines, line)
		}
	}
	return lines
}

func allowedActions(actions []v1.ServiceControlAction) string {
	if len(actions) == 0 {
		return "none (read-only policy)"
	}
	var out strings.Builder
	for index, action := range actions {
		if index != 0 {
			out.WriteString(", ")
		}
		out.WriteString(actionName(action))
	}
	return out.String()
}

func optionalText(value *string) string {
	if value == nil {
		return labelUnknown
	}
	return *value
}

func optionalPID(value *uint32) string {
	if value == nil {
		return labelUnknown
	}
	return strconv.FormatUint(uint64(*value), 10)
}

func observedPID(value uint32) string {
	if value == 0 {
		return "unknown/not reported"
	}
	return strconv.FormatUint(uint64(value), 10)
}

func enumerationText(metadata *v1.Metadata) string {
	if metadata == nil || metadata.EnumerationComplete == nil {
		return "enumeration completeness unknown"
	}
	if metadata.GetEnumerationComplete() {
		return "enumeration complete within declared native coverage, not all units"
	}
	return "enumeration incomplete"
}

func submissionName(submission v1.ServiceControlSubmission) string {
	return strings.ToLower(strings.TrimPrefix(submission.String(), "SERVICE_CONTROL_SUBMISSION_"))
}

func outcomeName(outcome v1.ServiceControlOutcome) string {
	return strings.ToLower(strings.TrimPrefix(outcome.String(), "SERVICE_CONTROL_OUTCOME_"))
}
