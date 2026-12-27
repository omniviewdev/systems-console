package services

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"

	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	maxDetailLines            = 256
	detailLineCapacity        = 32
	toolbarLines              = 2
	confirmFrameLines         = 5
	widePaneWidth             = 100
	frameBorderSize           = 2
	maxInspectorWidth         = 42
	inspectorWidthDivisor     = 3
	maxDrawerHeight           = 11
	drawerHeightDivisor       = 2
	toolbarBadgeCapacity      = 4
	minToolbarLeftWidth       = 16
	toolbarLeftWidthDivisor   = 3
	toolbarColumnGap          = 2
	maxActionLines            = 3
	staleObservationIntervals = 3
	inspectorActionCapacity   = len("↵ Inspect   s Start   x Stop   r Restart   l Reload")
)

type serviceLayout struct {
	listWidth       int
	listHeight      int
	inspectorWidth  int
	inspectorHeight int
}

// View returns pane content only; the root owns the terminal frame and alternate screen.
func (m *Model) View() tea.View {
	if m.width < minPaneWidth || m.height < minPaneHeight {
		message := "Services"
		if m.confirm != nil {
			message = "Expand pane to review confirmation"
		}
		return tea.View{Content: ui.Frame(m.theme, "Services", message, m.width, m.height)}
	}
	if m.confirm != nil {
		return tea.View{Content: m.confirmView()}
	}
	if m.diagnostics {
		return tea.View{Content: m.diagnosticView()}
	}
	return tea.View{Content: m.listView()}
}

func (m *Model) layout() serviceLayout {
	bodyHeight := max(0, m.height-toolbarLines)
	if m.width >= widePaneWidth {
		inspectorWidth := min(maxInspectorWidth, m.width/inspectorWidthDivisor)
		return serviceLayout{
			listWidth:       m.width - inspectorWidth,
			listHeight:      bodyHeight,
			inspectorWidth:  inspectorWidth,
			inspectorHeight: bodyHeight,
		}
	}
	inspectorHeight := min(maxDrawerHeight, bodyHeight/drawerHeightDivisor)
	return serviceLayout{
		listWidth:       m.width,
		listHeight:      bodyHeight - inspectorHeight,
		inspectorWidth:  m.width,
		inspectorHeight: inspectorHeight,
	}
}

func (m *Model) listView() string {
	layout := m.layout()
	if m.rows.Len() == 0 {
		body := ui.Frame(m.theme, "Services", m.theme.Dim.Render(m.emptyServicesText()), m.width, m.height-toolbarLines)
		return lipgloss.JoinVertical(lipgloss.Left, m.toolbar(), body)
	}
	content := m.table.View(m.theme, &m.rows)
	title := "Received services"
	if m.unitMode {
		title = "Service units · services and timers"
	}
	switch m.metadata.GetSource() {
	case sourceSystemdSystemBus:
		title = "Loaded units"
		if m.unitMode {
			title = "Loaded units · services and timers"
		}
	case sourceDarwinLaunchd:
		title = "Launchd labels"
	}
	title += " · " + strconv.Itoa(m.table.Index()+1) + "/" + strconv.Itoa(m.rows.Len())
	if !m.details {
		title += " · list focus"
	}
	list := ui.Frame(m.theme, title, content, layout.listWidth, layout.listHeight)
	inspector := m.inspectorView(layout.inspectorWidth, layout.inspectorHeight)
	var body string
	if m.width >= widePaneWidth {
		body = lipgloss.JoinHorizontal(lipgloss.Top, list, inspector)
	} else {
		body = lipgloss.JoinVertical(lipgloss.Left, list, inspector)
	}
	return lipgloss.JoinVertical(lipgloss.Left, m.toolbar(), body)
}

func (m *Model) emptyServicesText() string {
	switch {
	case m.search.Value() != "" && len(m.rows.records) != 0:
		return "No matching services\n/ change filter · Esc return to list"
	case m.observationErr != "":
		switch m.observationCode {
		case v1.Code_UNSUPPORTED:
			return "Service observation unsupported on this host\nChoose a supported host · d diagnostics"
		case v1.Code_PERMISSION_DENIED, v1.Code_POLICY_DENIED:
			return "Service observation access denied\nCheck native read access and broker policy · R retry · d diagnostics"
		case v1.Code_OK, v1.Code_INVALID_ARGUMENT, v1.Code_NOT_FOUND, v1.Code_RESOURCE_GONE,
			v1.Code_STALE_IDENTITY, v1.Code_RESOURCE_EXHAUSTED, v1.Code_DEADLINE_EXCEEDED,
			v1.Code_CANCELLED, v1.Code_INTERNAL, v1.Code_TRANSPORT, v1.Code_DATA_GAP,
			v1.Code_RESYNC_REQUIRED, v1.Code_INCOMPATIBLE_VERSION:
			// Other native errors use the common unavailable state.
		}
		return "Service observation unavailable\nCheck host connection and native manager · R retry · d diagnostics"
	case !m.active:
		return "No active host\nConnect to a host to observe native services"
	case !m.live:
		return m.status + "\nR retry · d diagnostics"
	case m.metadata.GetPartial() || m.syncState == v1.SyncState_PARTIAL || m.rows.unrecognized != 0 ||
		(m.metadata != nil && m.metadata.EnumerationComplete != nil && !m.metadata.GetEnumerationComplete()):
		return "No readable services returned within partial native coverage\nR refresh · d coverage and limits"
	case m.metadata == nil || m.metadata.EnumerationComplete == nil:
		return "No services returned; native coverage unknown\nR refresh · d coverage and limits"
	default:
		return "No services returned within native coverage\nR refresh · d coverage"
	}
}

func (m *Model) toolbar() string {
	count := strconv.Itoa(m.rows.Len()) + "/" + strconv.Itoa(len(m.rows.records))
	source, coverage := knownLabel(m.metadata.GetSource()), "received"
	switch m.metadata.GetSource() {
	case sourceSystemdSystemBus:
		source, coverage = "systemd/system", "loaded"
	case sourceWindowsSCM:
		source, coverage = "SCM/local", "services"
	case sourceDarwinLaunchd:
		source, coverage = managerLaunchd, "labels"
	}
	left := m.theme.Heading.Render(ui.Safe(count + " " + coverage + " · " + source))
	badges := make([]string, 0, toolbarBadgeCapacity)
	now := time.Now()
	switch {
	case m.observationErr != "" && len(m.rows.records) == 0:
		badges = append(badges, m.theme.Danger.Render("UNAVAILABLE"))
	case !m.active:
		badges = append(badges, m.theme.Dim.Render("OFFLINE"))
	case !m.live && m.observed <= 0:
		badges = append(badges, m.theme.Accent.Render("READING"))
	case !m.live || m.observed <= 0 || now.Before(time.Unix(0, m.observed)) ||
		!m.unitMode && now.Sub(time.Unix(0, m.observed)) > staleObservationIntervals*watchIntervalMS*time.Millisecond:
		badges = append(badges, m.theme.Warning.Render("STALE"))
	case m.unresponsive(now):
		badges = append(badges, m.theme.Danger.Render("NO RESPONSE"))
	case m.unitMode && now.Sub(time.Unix(0, m.observed)) > staleObservationIntervals*watchIntervalMS*time.Millisecond:
		// Event-driven: no change for a while, but the broker still answers.
		badges = append(badges, m.theme.Success.Render("LIVE · quiet"))
	default:
		badges = append(badges, m.theme.Success.Render("LIVE"))
	}
	if m.metadata.GetPartial() || m.syncState == v1.SyncState_PARTIAL || m.rows.unrecognized != 0 ||
		(m.metadata != nil && m.metadata.EnumerationComplete != nil && !m.metadata.GetEnumerationComplete()) {
		badges = append(badges, m.theme.Warning.Render("PARTIAL"))
	}
	if m.gap {
		badges = append(badges, m.theme.Danger.Render("GAP"))
	}
	badges = append(badges, m.theme.Dim.Render(observationAge(m.observed, now)))
	first := alignedLine(left, strings.Join(badges, " "), m.width)
	if m.search.Focused() {
		return first + "\n" + alignedLine(m.search.View(), "", m.width)
	}
	filter := "Filter  —"
	if m.search.Value() != "" {
		filter = "Filter  " + ui.Safe(m.search.Value())
	}
	status := m.executionSummary()
	if !m.live {
		status = m.status
	}
	if m.notice != "" {
		status = m.notice
	}
	return first + "\n" + alignedLine(
		m.theme.Dim.Render(filter),
		m.theme.Warning.Render(ui.Safe(status)),
		m.width,
	)
}

func alignedLine(left, right string, width int) string {
	if right == "" {
		left = ui.Clip(left, width)
		return left + strings.Repeat(" ", max(0, width-ansi.StringWidth(left)))
	}
	right = ui.Clip(right, max(0, width-max(minToolbarLeftWidth, width/toolbarLeftWidthDivisor)-toolbarColumnGap))
	left = ui.Clip(left, max(0, width-ansi.StringWidth(right)-toolbarColumnGap))
	return left + strings.Repeat(" ", max(0, width-ansi.StringWidth(left)-ansi.StringWidth(right))) + right
}

func (m *Model) inspectorView(width, height int) string {
	title := "Inspector"
	if row := m.selected(); row != nil {
		title = row.native.GetName()
	}
	innerWidth, innerHeight := max(0, width-frameBorderSize), max(0, height-frameBorderSize)
	actions := m.inspectorActions(innerWidth)
	actions = actions[:min(len(actions), innerHeight)]
	available := max(0, innerHeight-len(actions))
	var lines []string
	if m.details {
		title = "Details focus · " + title
		all := m.detailLines()
		offset := min(m.detailOffset, max(0, len(all)-available))
		lines = all[offset:min(len(all), offset+available)]
	} else {
		lines = m.inspectorSummary()
	}
	body := make([]string, 0, innerHeight)
	for index := range available {
		line := ""
		if index < len(lines) {
			line = ui.Clip(lines[index], innerWidth)
		}
		body = append(body, line)
	}
	for _, action := range actions {
		body = append(body, m.theme.Accent.Render(action))
	}
	return ui.Frame(m.theme, title, strings.Join(body, "\n"), width, height)
}

func (m *Model) inspectorSummary() []string {
	row := m.selected()
	if row == nil {
		return []string{m.theme.Dim.Render("No selected service")}
	}
	native := row.native
	state, substate, load := native.GetActiveState(), native.GetSubState(), native.GetLoadState()
	pid, evidence := observedPID(native.GetMainPid()), "sampled"
	if row.unit != nil {
		pid = "not in the unit list · Enter reads it"
	}
	if inspection := m.inspection; inspection != nil && native.GetManager() != managerLaunchd {
		state, substate, load = optionalText(
			inspection.ActiveState,
		), optionalText(
			inspection.SubState,
		), optionalText(
			inspection.LoadState,
		)
		pid, evidence = optionalPID(inspection.MainPid), "VERIFIED"
	}
	lines := make([]string, 0, detailLineCapacity)
	lines = append(lines, m.stateDescription(state, evidence))
	if row.unit != nil {
		lines = append(lines, ui.Description(m.theme, "Kind", knownLabel(row.unit.GetKind())))
	}
	if row.scope == "" {
		lines = append(lines, ui.DescriptionWarning(m.theme, "Scope", labelUnknown))
	} else {
		lines = append(lines, ui.Description(m.theme, "Scope", row.scope))
	}
	if pid == labelUnknown || native.GetMainPid() == 0 && evidence == "sampled" {
		lines = append(lines, ui.DescriptionWarning(m.theme, "PID", pid))
	} else {
		lines = append(lines, ui.Description(m.theme, "PID", pid))
	}
	substateLabel := "Substate"
	if native.GetManager() == managerLaunchd {
		substateLabel = "Last exit"
		lines = append(lines, ui.Description(m.theme, "Exit status", launchdExit(native)))
	}
	if substate == "" || substate == labelUnknown {
		lines = append(lines, ui.DescriptionWarning(m.theme, substateLabel, labelUnknown))
	} else {
		lines = append(lines, ui.Description(m.theme, substateLabel, substate))
	}
	nativeValue := knownLabel(native.GetManager()) + " · " + knownLabel(load)
	switch load {
	case "error", "not-found", "bad-setting":
		lines = append(lines, ui.DescriptionDanger(m.theme, "Native", nativeValue))
	case "", labelUnknown:
		lines = append(lines, ui.DescriptionWarning(m.theme, "Native", nativeValue))
	default:
		lines = append(lines, ui.Description(m.theme, "Native", nativeValue))
	}
	if dependencies := reportedDependencyCounts(native); dependencies != "" {
		lines = append(lines, ui.Description(m.theme, "Links", dependencies))
	}
	lines = append(lines, m.inspectionFacts()...)
	if description := native.GetDescription(); description != "" {
		width := max(1, m.layout().inspectorWidth-frameBorderSize)
		lines = m.appendDescriptionLines(lines, "About", description, width)
	}
	return lines
}

func reportedDependencyCounts(native *v1.Service) string {
	if native.GetManager() == managerLaunchd {
		return ""
	}
	requires, wants := len(native.GetRequires()), len(native.GetWants())
	switch {
	case requires > 0 && wants > 0:
		return strconv.Itoa(requires) + " requires · " + strconv.Itoa(wants) + " wants"
	case requires > 0:
		return strconv.Itoa(requires) + " requires"
	case wants > 0:
		return strconv.Itoa(wants) + " wants"
	default:
		return ""
	}
}

func (m *Model) stateDescription(state, evidence string) string {
	value := knownLabel(state) + " · " + evidence
	switch state {
	case "active", "running":
		return ui.DescriptionSuccess(m.theme, "State", value)
	case "failed":
		return ui.DescriptionDanger(m.theme, "State", value)
	case "", labelUnknown, "activating", "deactivating", "reloading", "maintenance", "refreshing":
		return ui.DescriptionWarning(m.theme, "State", value)
	default:
		return ui.Description(m.theme, "State", value)
	}
}

func (m *Model) inspectorActions(width int) []string {
	navigation := "↑/↓ select · Tab details · d evidence"
	if m.details {
		navigation = "↑/↓ scroll · Esc/Tab list · d evidence"
	}
	lines := appendActionLines(nil, navigation, width)
	if m.executing {
		return appendActionLines(lines, "Pending · outcome unknown", width)
	}
	if m.inspectPending {
		return appendActionLines(lines, "Inspecting…", width)
	}
	if !m.active {
		return appendActionLines(lines, "Offline", width)
	}
	if row := m.selected(); row != nil && row.native.GetManager() == managerLaunchd {
		return appendActionLines(lines, "↵ Observe · read-only · launchd control not implemented", width)
	}
	var actions strings.Builder
	actions.Grow(inspectorActionCapacity)
	actions.WriteString("↵ Inspect   p Procs   u Units")
	if m.inspection != nil {
		if len(m.inspection.GetAllowedActions()) == 0 {
			actions.WriteString("   Read-only")
		}
		for _, option := range [...]struct {
			label  string
			action v1.ServiceControlAction
		}{
			{"   s Start", v1.ServiceControlAction_SERVICE_CONTROL_ACTION_START},
			{"   x Stop", v1.ServiceControlAction_SERVICE_CONTROL_ACTION_STOP},
			{"   r Restart", v1.ServiceControlAction_SERVICE_CONTROL_ACTION_RESTART},
			{"   l Reload", v1.ServiceControlAction_SERVICE_CONTROL_ACTION_RELOAD},
		} {
			if slices.Contains(m.inspection.GetAllowedActions(), option.action) {
				actions.WriteString(option.label)
			}
		}
	}
	return appendActionLines(lines, actions.String(), width)
}

func (m *Model) detailHeight() int {
	if m.diagnostics {
		return max(1, m.height-toolbarLines-frameBorderSize)
	}
	layout := m.layout()
	return max(
		1,
		layout.inspectorHeight-frameBorderSize-len(m.inspectorActions(max(0, layout.inspectorWidth-frameBorderSize))),
	)
}

func (m *Model) coverageLine() string {
	return strconv.Itoa(m.rows.Len()) + " shown / " + strconv.Itoa(len(m.rows.records)) + " received · " + m.coverage()
}

func (m *Model) coverage() string {
	switch m.metadata.GetSource() {
	case sourceSystemdSystemBus:
		return "loaded system .service units only; unloaded files and user managers excluded"
	case sourceWindowsSCM:
		return "readable local SCM services only; drivers excluded; control unsupported"
	case sourceDarwinLaunchd:
		return "readable launchd labels in reported system/caller-user scopes only; API-limited; control not implemented"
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
	return m.status + " · source " + knownLabel(m.metadata.GetSource())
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

func (m *Model) detailLines() []string {
	width := max(1, m.layout().inspectorWidth-frameBorderSize)
	lines := make([]string, 0, detailLineCapacity)
	if row := m.selected(); row != nil {
		label := "Service"
		if row.native.GetManager() == managerLaunchd {
			label = "Label"
		}
		lines = m.appendDescriptionLines(lines, label, row.native.GetName(), width)
	}
	lines = append(lines, m.inspectorSummary()...)
	lines = append(lines, m.auxLines()...)
	return lines[:min(len(lines), maxDetailLines)]
}

func (m *Model) appendDescriptionLines(lines []string, label, value string, width int) []string {
	valueWidth := max(1, width-ansi.StringWidth(ui.Description(m.theme, label, "")))
	for line := range strings.SplitSeq(ansi.Wrap(ui.Safe(value), valueWidth, ""), "\n") {
		if len(lines) == maxDetailLines {
			break
		}
		lines = append(lines, ui.Description(m.theme, label, line))
		label = ""
	}
	return lines
}

func (m *Model) diagnosticView() string {
	lines := m.diagnosticLines(max(1, m.width-frameBorderSize))
	height := m.detailHeight()
	offset := min(m.detailOffset, max(0, len(lines)-height))
	end := min(len(lines), offset+height)
	title := "Diagnostics focus · Esc/Tab list · " + strconv.Itoa(
		offset+1,
	) + "–" + strconv.Itoa(
		end,
	) + "/" + strconv.Itoa(
		len(lines),
	)
	frame := ui.Frame(m.theme, title, strings.Join(lines[offset:end], "\n"), m.width, m.height-toolbarLines)
	return lipgloss.JoinVertical(lipgloss.Left, m.toolbar(), frame)
}

func (m *Model) diagnosticLines(width int) []string {
	lines := []string{m.coverageLine(), m.observationLine(), m.sourceLine(), enumerationText(m.metadata)}
	if m.observationErr != "" {
		lines = append(lines, "Observation error: "+m.observationErr)
	}
	if m.notice != "" {
		lines = append(lines, m.notice)
	}
	if inspection := m.inspection; inspection != nil {
		reference := inspection.GetReference()
		lines = append(lines,
			"Broker instance: "+reference.GetInstanceId(),
			"Manager generation: "+reference.GetManagerGeneration(),
			"Granted actions: "+allowedActions(inspection.GetAllowedActions()),
		)
		for _, limitation := range inspection.GetLimitations() {
			if len(lines) == maxDetailLines {
				break
			}
			lines = append(lines, "Inspection limit: "+limitation)
		}
	}
	lines = append(lines, m.executionLines()...)
	for _, limitation := range m.metadata.GetLimitations() {
		if len(lines) >= maxDetailLines {
			break
		}
		lines = append(lines, "Observation limit: "+limitation)
	}
	if m.rows.unrecognized != 0 {
		lines = append(lines, "Unrecognized service records: "+strconv.Itoa(m.rows.unrecognized))
	}
	return wrapLines(lines, width, maxDetailLines)
}

func (m *Model) executionSummary() string {
	if m.execution == nil {
		return ""
	}
	target := actionName(m.execution.action) + " " + m.execution.target.GetUnit() + " @ " + m.execution.host
	if m.executing {
		return "Pending / outcome unknown · " + target
	}
	if m.execution.err != nil {
		return "Outcome unknown · no automatic retry · " + target + " · " + statusText(m.execution.err)
	}
	result := m.execution.result
	return submissionName(result.GetSubmission()) + " · outcome " + outcomeName(result.GetOutcome()) + " · " + target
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
		"Recovery: "+recoveryText(result.GetRecovery())+" (separate from the job outcome; no future-health claim)",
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
			step = m.detailHeight()
		case "pgup", "ctrl+u", "home", "g":
			step = -m.detailHeight()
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
		var count int
		if m.diagnostics {
			count = len(m.diagnosticLines(max(1, m.width-frameBorderSize)))
		} else {
			count = len(m.detailLines())
		}
		m.detailOffset = min(max(0, m.detailOffset+step), max(0, count-m.detailHeight()))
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
	}, max(1, m.width-frameBorderSize), 0)
}

func (m *Model) confirmView() string {
	lines := m.confirmLines()
	height := m.height - confirmFrameLines
	offset := min(m.confirm.offset, max(0, len(lines)-height))
	body := make([]string, 0, m.height-frameBorderSize)
	for index := range height {
		line := ""
		if offset+index < len(lines) {
			line = lines[offset+index]
		}
		body = append(body, line)
	}
	body = append(body, m.theme.Warning.Render(ui.Safe(m.notice)))
	review := "Reviewed"
	if !m.confirmationReviewed() {
		review = "Scroll to end to enable confirmation"
	}
	body = append(body,
		m.theme.Warning.Render(review+" · "+strconv.Itoa(min(len(lines), offset+height))+"/"+strconv.Itoa(len(lines))),
		m.theme.Danger.Render("y submit once · n/Esc cancel · ↑↓ scroll"),
	)
	return ui.Frame(
		m.theme,
		"Confirm "+strings.ToUpper(actionName(m.confirm.action)),
		strings.Join(body, "\n"),
		m.width,
		m.height,
	)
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
		return "enumeration complete within declared native coverage, not all services"
	}
	return "enumeration incomplete"
}

func submissionName(submission v1.ServiceControlSubmission) string {
	return strings.ToLower(strings.TrimPrefix(submission.String(), "SERVICE_CONTROL_SUBMISSION_"))
}

func outcomeName(outcome v1.ServiceControlOutcome) string {
	return strings.ToLower(strings.TrimPrefix(outcome.String(), "SERVICE_CONTROL_OUTCOME_"))
}

func appendActionLines(lines []string, value string, width int) []string {
	if len(lines) >= maxActionLines {
		return lines
	}
	for line := range strings.SplitSeq(ansi.Wrap(ui.Safe(value), max(1, width), ""), "\n") {
		if len(lines) == maxActionLines {
			break
		}
		lines = append(lines, line)
	}
	return lines
}
