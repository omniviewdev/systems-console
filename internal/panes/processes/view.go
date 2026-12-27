package processes

import (
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/pane"
	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	helpGroupNavigation = "Navigation"
	helpGroupSorting    = "Sorting"
	helpGroupInspector  = "Inspector"
	helpGroupMetrics    = "Metrics"
	diagnosticBaseLines = 27
)

// View formats only visible rows and one bounded selected-process inspector.
func (model *Model) View() tea.View {
	if model.width == 0 || model.height == 0 {
		return tea.NewView("")
	}
	if model.height <= paneStatusLines {
		return tea.NewView(ui.Frame(model.theme, "Processes", model.summaryLine(), model.width, model.height))
	}
	contentHeight := model.height - paneStatusLines
	var content string
	switch {
	case model.confirmation != nil:
		content = ui.Frame(model.theme, "Confirm "+model.confirmation.label,
			strings.Join(model.confirmationView(), "\n"), model.width, contentHeight)
	case model.tableWidth == 0:
		content = ui.Frame(model.theme, model.inspectorTitle(),
			strings.Join(model.detailView(), "\n"), model.detailWidth, contentHeight)
	default:
		body := model.table.View(model.theme, &model.rows)
		if model.rows.Len() == 0 && model.tableHeight > tableHeaderLines {
			body += "\n" + model.theme.Dim.Render(model.emptyText())
		}
		content = ui.Frame(model.theme, model.processTableTitle(), body, model.tableWidth, contentHeight)
		if model.detailWidth > 0 {
			inspector := ui.Frame(model.theme, model.inspectorTitle(),
				strings.Join(model.detailView(), "\n"), model.detailWidth, contentHeight)
			content = lipgloss.JoinHorizontal(lipgloss.Top, content, inspector)
		}
	}
	return tea.NewView(lipgloss.JoinVertical(lipgloss.Left, model.summaryLine(), content, model.footerLine()))
}

func (model *Model) totalProcesses() (int, bool) {
	known := model.committed && model.continuous && !model.loading &&
		model.metadata.GetEnumerationComplete() && model.forest.ignored == 0
	return model.forest.Len(), known
}

func (model *Model) summaryLine() string {
	total := "—"
	if count, known := model.totalProcesses(); known {
		total = strconv.Itoa(count)
	}
	left := "Total " + total + " · loaded " + strconv.Itoa(model.forest.Len()) +
		" · shown " + strconv.Itoa(model.rows.Len())
	if model.width < fullSummaryWidth {
		left = "Loaded " + strconv.Itoa(model.forest.Len()) + " · shown " + strconv.Itoa(model.rows.Len())
	}
	left += " · " + model.orderBadge() + model.cgroupBadge() + model.missingCPUText()
	badge := "LIVE"
	switch {
	case model.syncState == v1.SyncState_SYNC_RESYNC_REQUIRED:
		badge = "GAP"
	case model.loading:
		badge = "LOADING"
	case !model.active:
		badge = "OFFLINE"
	case !model.continuous || !model.lastReceived.IsZero() &&
		time.Since(model.lastReceived) > sampleStaleAfter(model.intervalMS):
		badge = "STALE"
	}
	if model.committed && (model.syncState == v1.SyncState_PARTIAL || model.metadata.GetPartial() ||
		!model.metadata.GetEnumerationComplete() || model.forest.ignored != 0) {
		badge += " · PARTIAL"
	}
	if !model.lastReceived.IsZero() {
		badge += " · " + max(time.Duration(0), time.Since(model.lastReceived)).Truncate(time.Second).String()
	}
	style := model.theme.Success
	if !strings.HasPrefix(badge, "LIVE") || strings.Contains(badge, "PARTIAL") {
		style = model.theme.Warning
	}
	return joinLine(model.theme.Heading.Render(left), style.Render(badge), model.width)
}

func (model *Model) footerLine() string {
	position := "—"
	if model.rows.Len() > 0 {
		position = strconv.Itoa(model.table.Index()+1) + "/" + strconv.Itoa(model.rows.Len())
	}
	if model.cgroup.editing {
		return joinLine(model.cgroupPrompt(), "", model.width)
	}
	if model.searching || model.actionStatus != "" {
		return joinLine(model.searchLine(), "", model.width)
	}
	right := model.orderBadge() + " · " + position
	return joinLine(model.searchLine(), model.theme.Dim.Render(right), model.width)
}

func joinLine(left, right string, width int) string {
	if width <= 0 {
		return ""
	}
	if right != "" {
		left = ui.Clip(left, max(0, width-lipgloss.Width(right)-statusColumnGap))
	}
	gap := max(0, width-lipgloss.Width(left)-lipgloss.Width(right))
	return ui.Clip(left+strings.Repeat(" ", gap)+right, width)
}

func (model *Model) continuityText() string {
	state := model.watchStatus
	if state == "" {
		state = model.syncState.String()
	}
	return state + " · observed " + observedAge(model.metadata) + " · received " +
		receivedAge(model.lastReceived) + " · " + strconv.FormatUint(uint64(model.intervalMS), 10) +
		"ms · seq " + strconv.FormatUint(model.sequence, 10)
}

func sampleStaleAfter(interval uint32) time.Duration {
	const missedSamples = 3
	return time.Duration(interval)*time.Millisecond*missedSamples + requestTimeout
}

func receivedAge(received time.Time) string {
	if received.IsZero() {
		return "never"
	}
	return max(time.Duration(0), time.Since(received)).Truncate(time.Second).String() + " ago"
}

func (model *Model) coverageText() string {
	coverage := "UNKNOWN"
	if model.metadata != nil && model.metadata.EnumerationComplete != nil {
		coverage = "INCOMPLETE"
		if model.metadata.GetEnumerationComplete() {
			coverage = "complete (caller-scoped)"
		}
	}
	text := "Enumeration: " + coverage + " • source=" + knownText(model.metadata.GetSource())
	if model.lost != 0 {
		text = "Known loss=" + strconv.FormatUint(model.lost, 10) + " • " + text
	}
	return text
}

func (model *Model) limitationsText() string {
	text := "Orphan roots=" + strconv.Itoa(model.forest.orphans) + " • cycles cut=" +
		strconv.Itoa(model.forest.cycles)
	if model.forest.unqualified != 0 || model.forest.ignored != 0 {
		text += " • identity missing=" + strconv.Itoa(model.forest.unqualified) +
			" • unusable records=" + strconv.Itoa(model.forest.ignored)
	}
	limitations := model.metadata.GetLimitations()
	if len(limitations) != 0 {
		text += " • " + safeFact(limitations[0])
		if len(limitations) > 1 {
			text += " (and " + strconv.Itoa(len(limitations)-1) + " more native limitations)"
		}
	}
	return text
}

func (model *Model) controlsText() string {
	if reason := model.controlDisabledReason(); reason != "" {
		return "Signals disabled: " + reason
	}
	return "Signals enabled"
}

func (model *Model) grantText(granted bool, field string) string {
	if granted {
		return "granted · requested only for the selected lifetime"
	}
	return "not granted · profile " + field
}

func (model *Model) emptyText() string {
	switch {
	case model.forest.Len() != 0:
		return "No matches"
	case model.cgroup.ignored:
		return filterIgnored
	case model.loading:
		return "Loading processes…"
	case !model.committed:
		return "No snapshot"
	case !model.continuous:
		return noBaselineText
	case !model.metadata.GetEnumerationComplete() || model.forest.ignored != 0:
		return "No visible processes · coverage unknown"
	case model.cgroup.subtree != "":
		return "No processes in control group " + ui.Safe(model.cgroup.subtree)
	default:
		return "No processes in scope"
	}
}

func (model *Model) searchLine() string {
	if model.searching {
		return model.search.View()
	}
	if model.actionStatus != "" {
		return model.theme.Warning.Render(ui.Safe(model.actionStatus))
	}
	if model.search.Value() != "" {
		return model.theme.Accent.Render("/ " + ui.Safe(model.search.Value()))
	}
	if model.notice != "" {
		return model.theme.Warning.Render(ui.Safe(model.notice))
	}
	if model.watchStatus != "" {
		return model.theme.Dim.Render(ui.Safe(model.watchStatus))
	}
	return model.theme.Dim.Render("c CPU · m RSS · T tree · o cgroup · d info · Enter detail · ? help")
}

// Help is shown only by the root's on-demand help overlay.
func (model *Model) Help() []pane.HelpBinding {
	return []pane.HelpBinding{
		{Keys: "↑↓ / j k", Action: "Select a process", Group: helpGroupNavigation},
		{Keys: "PgUp / PgDn", Action: "Page through processes", Group: helpGroupNavigation},
		{Keys: "/", Action: "Filter by name, PID, user ID, or state", Group: helpGroupNavigation},
		{Keys: "Space", Action: "Fold or unfold a verified tree branch", Group: helpGroupNavigation},
		{
			Keys:   "o",
			Action: "Show only one Linux control group and below, such as lxc/201; empty clears",
			Group:  helpGroupNavigation,
		},
		{Keys: "c / m", Action: "Global CPU / resident-memory order, highest first", Group: helpGroupSorting},
		{Keys: "p / N", Action: "PID / name order, lowest first", Group: helpGroupSorting},
		{Keys: "s", Action: "Reverse the current order; unknown values stay last", Group: helpGroupSorting},
		{Keys: "T", Action: "Switch between verified tree and global order", Group: helpGroupSorting},
		{Keys: "d", Action: "Toggle diagnostics without loading sensitive detail", Group: helpGroupInspector},
		{Keys: "Enter", Action: "Explicitly load sensitive detail; d reveals its contents", Group: helpGroupInspector},
		{
			Keys:   "f / n / h",
			Action: "Open files / connections / threads of the selected lifetime; needs process_inventory",
			Group:  helpGroupInspector,
		},
		{Keys: "[ / ]", Action: "Scroll diagnostics", Group: helpGroupInspector},
		{Keys: "Esc", Action: "Close diagnostics or clear the filter", Group: helpGroupInspector},
		{Keys: "r", Action: "Resync the process watch", Group: "Watch"},
		{Keys: "t / K", Action: "Confirm TERM / KILL; requires a process-control grant", Group: "Actions"},
		{
			Keys:   cpuPercentMetricLabel,
			Action: "100% is one logical core; multicore use can exceed 100%",
			Group:  helpGroupMetrics,
		},
		{
			Keys:   rssMetricLabel,
			Action: "Resident bytes; meter uses the selected history peak, not host memory",
			Group:  helpGroupMetrics,
		},
		{
			Keys:   "— / ·",
			Action: "Unavailable value / missing graph sample; history is selected-only",
			Group:  helpGroupMetrics,
		},
		{
			Keys:   "without CPU",
			Action: "Processes whose CPU needs a second sample of their lifetime (250 ms–30 s apart); never 0%",
			Group:  helpGroupMetrics,
		},
	}
}

func (model *Model) detailView() []string {
	lines := model.inspectorLines()
	visible := max(0, model.detailHeight)
	offset := 0
	if model.diagnostics {
		offset = min(model.detailOffset, max(0, len(lines)-visible))
	}
	result := make([]string, 0, visible)
	for _, line := range lines[offset:min(len(lines), offset+visible)] {
		result = append(result, ui.Clip(line, max(0, model.detailWidth-panelBorderCells)))
	}
	for len(result) < visible {
		result = append(result, "")
	}
	return result
}

func (model *Model) inspectorLines() []string {
	row := model.selectedRow()
	if row == nil {
		return []string{noSelectionText}
	}
	if !model.diagnostics {
		return model.selectedResourceLines(row)
	}
	return model.diagnosticLines(row)
}

func (model *Model) inspectorTitle() string {
	if model.diagnostics {
		return "Diagnostics · Esc back"
	}
	return "Selected process"
}

func (model *Model) processTableTitle() string {
	title := "Tree"
	if model.order.Flat {
		title = "Processes"
	}
	return title + " · " + model.orderBadge()
}

func (model *Model) orderBadge() string {
	var metric string
	switch model.order.Metric {
	case SortPID:
		metric = "PID"
	case SortCPU:
		metric = cpuPercentMetricLabel
	case SortMemory:
		metric = rssMetricLabel
	case SortName:
		metric = "Name"
	default:
		metric = "PID"
	}
	direction := "↑"
	if model.order.Descending {
		direction = "↓"
	}
	return metric + direction
}

func (model *Model) diagnosticLines(row *TreeRow) []string {
	process := row.Record.GetProcess()
	lines := make([]string, 0, diagnosticBaseLines+len(model.detailLines))
	lines = append(
		lines,
		model.theme.Heading.Render(knownText(process.GetName())+rowFlags(row)),
		ui.Description(
			model.theme,
			"PID",
			strconv.FormatUint(uint64(process.GetRef().GetPid()), 10)+" · "+knownText(process.GetState()),
		),
		"Virtual="+optionalBytes(
			process.GetVirtualBytes(),
			process.VirtualBytes != nil,
		)+" • threads="+threadText(
			process,
		),
	)
	lines = append(lines, model.inventoryBlock()...)
	if model.detailsOpen {
		lines = append(lines, ui.Description(model.theme, "Detail", knownText(model.detailStatus)))
		lines = append(lines, model.detailLines...)
	} else {
		lines = append(lines, ui.Description(model.theme, "Detail", "Enter loads executable and arguments explicitly."))
	}
	lines = append(
		lines,
		model.theme.Heading.Render("Native facts"),
		ui.Description(
			model.theme,
			"CPU%",
			cpuValueText(process)+" · RSS "+optionalBytes(process.GetRssBytes(), process.RssBytes != nil),
		),
		ui.Description(model.theme, "User", knownText(process.GetUserId())+" · group "+knownText(process.GetGroupId())),
		ui.Description(model.theme, "Parent", parentText(process)),
		ui.Description(model.theme, "Started", processStarted(process)),
		ui.Description(
			model.theme,
			"CPU time",
			"user "+cpuDuration(process.CpuUserNs)+" · system "+cpuDuration(process.CpuSystemNs),
		),
		ui.Description(model.theme, "Lifetime", processTarget(process.GetRef())),
		ui.Description(model.theme, "Host", knownText(process.GetRef().GetHostId())),
		ui.Description(model.theme, "Boot", knownText(process.GetRef().GetBootId())),
		ui.Description(model.theme, "Namespace", knownText(process.GetRef().GetNamespace())),
		model.theme.Heading.Render("Watch and authority"),
		ui.Description(model.theme, "Watch", model.continuityText()),
		ui.Description(model.theme, "Coverage", model.coverageText()),
		ui.DescriptionWarning(model.theme, "Limits", model.limitationsText()),
		ui.Description(model.theme, "Authority", model.controlsText()),
		ui.Description(model.theme, "Detail", model.grantText(model.profileDetail, "process_detail")),
		ui.Description(model.theme, "Inventory", model.grantText(model.profileInventory, "process_inventory")),
		"[O] orphan · [C] cycle · [?] identity unavailable · [A] filter ancestor",
		"Parent edges use complete lifetimes, including zero start tokens; never PID alone.",
		"Filter reveals verified ancestors without changing saved folds.",
		"Total is caller-scoped, not a host-global process count.",
		"Esc or d returns to resource graphs. [ / ] scroll.",
	)
	width := max(0, model.detailWidth-panelBorderCells)
	if width > 0 {
		lines = strings.Split(lipgloss.NewStyle().Width(width).Render(strings.Join(lines, "\n")), "\n")
	}
	return lines
}

func (model *Model) scrollDetail(delta int) {
	if model.detailHeight > 0 {
		model.detailOffset = min(max(0, model.detailOffset+delta),
			max(0, len(model.inspectorLines())-model.detailHeight))
	}
}

func processStarted(process *v1.Process) string {
	if process.GetStartUnixNano() == 0 {
		return "—"
	}
	return time.Unix(0, process.GetStartUnixNano()).Format("Jan 02 15:04:05")
}

func cpuDuration(value *uint64) string {
	if value == nil {
		return "—"
	}
	const nanosPerSecond = uint64(time.Second)
	return strconv.FormatUint(*value/nanosPerSecond, 10) + "." +
		strconv.FormatUint(*value%nanosPerSecond/uint64(time.Millisecond)/100, 10) + "s"
}

func threadText(process *v1.Process) string {
	if process.Threads == nil {
		return "—"
	}
	return strconv.FormatUint(uint64(process.GetThreads()), 10)
}

func parentText(process *v1.Process) string {
	if referenceKey(process.GetParent()) != "" {
		return processTarget(process.GetParent()) + " (verified lifetime)"
	}
	if process.GetParentPid() != 0 {
		return strconv.FormatUint(uint64(process.GetParentPid()), 10) + " (PID only; not attached)"
	}
	return "none established"
}

func (model *Model) confirmationView() []string {
	target := model.confirmation
	lines := []string{
		model.theme.Danger.Render(
			target.label + " (" + strconv.FormatInt(int64(target.signal), 10) + ") · exit unverified",
		),
		"Target " + processTarget(target.reference) + " · " + target.name,
		"Host " + knownText(target.reference.GetHostId()),
		"Boot " + knownText(target.reference.GetBootId()),
		"Namespace " + knownText(target.reference.GetNamespace()),
		"Type exactly: " + target.phrase,
		model.confirmInput.View(),
	}
	if model.actionStatus != "" {
		lines = append(lines, model.theme.Warning.Render(ui.Safe(model.actionStatus)))
	}
	for index := range lines {
		lines[index] = ui.Clip(lines[index], max(0, model.width-panelBorderCells))
	}
	return lines
}

func observedAge(metadata *v1.Metadata) string {
	if metadata.GetObservedUnixNano() == 0 {
		return "unknown"
	}
	age := time.Since(time.Unix(0, metadata.GetObservedUnixNano()))
	if age < -time.Second {
		return "unknown (host clock ahead)"
	}
	return "~" + max(time.Duration(0), age).Truncate(time.Second).String() + " (host clock)"
}
