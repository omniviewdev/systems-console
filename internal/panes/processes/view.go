package processes

import (
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/ui"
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
		content = ui.Frame(model.theme, "Inspector",
			strings.Join(model.detailView(), "\n"), model.detailWidth, contentHeight)
	default:
		body := model.table.View(model.theme, &model.rows)
		if model.rows.Len() == 0 && model.tableHeight > tableHeaderLines {
			body += "\n" + model.theme.Dim.Render(model.emptyText())
		}
		content = ui.Frame(model.theme, "Process tree", body, model.tableWidth, contentHeight)
		if model.detailWidth > 0 {
			inspector := ui.Frame(model.theme, "Inspector",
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
	if model.searching || model.actionStatus != "" {
		return joinLine(model.searchLine(), "", model.width)
	}
	return joinLine(model.searchLine(), model.theme.Dim.Render(position), model.width)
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

func (model *Model) emptyText() string {
	switch {
	case model.forest.Len() != 0:
		return "No matches"
	case model.loading:
		return "Loading processes…"
	case !model.committed:
		return "No snapshot"
	case !model.continuous:
		return "No current baseline"
	case !model.metadata.GetEnumerationComplete() || model.forest.ignored != 0:
		return "No visible processes · coverage unknown"
	default:
		return "No processes in scope"
	}
}

func (model *Model) searchLine() string {
	if model.searching {
		return model.search.View()
	}
	if model.actionStatus != "" {
		return model.theme.Warning.Render(model.actionStatus)
	}
	if model.search.Value() != "" {
		return model.theme.Accent.Render("/ " + ui.Safe(model.search.Value()))
	}
	if model.notice != "" {
		return model.theme.Warning.Render(model.notice)
	}
	if model.watchStatus != "" {
		return model.theme.Dim.Render(model.watchStatus)
	}
	return model.theme.Dim.Render("All processes")
}

// Help is shown only by the root's on-demand help overlay.
func (model *Model) Help() string {
	return "↑↓ / j k   Select process       PgUp/PgDn   Page\n" +
		"/          Filter name, PID, user, or state\n" +
		"Space      Fold tree           Enter       Load selected detail\n" +
		"Esc        Clear filter / close detail\n" +
		"[ / ]      Scroll inspector    r           Resync\n" +
		"t / K      Confirm TERM / KILL; requires process-control grant\n" +
		"CPU/core   Supplied CPU × 100%; — means unavailable\n" +
		"Total      Complete caller-scoped sample; loaded/shown differ"
}

func (model *Model) detailView() []string {
	lines := model.inspectorLines()
	visible := max(0, model.detailHeight)
	offset := min(model.detailOffset, max(0, len(lines)-visible))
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
		return []string{"No selection"}
	}
	process := row.Record.GetProcess()
	lines := make([]string, 0, basicDetailLines+len(model.detailLines)+maxInspectorNotes)
	lines = append(
		lines,
		model.theme.Heading.Render(knownText(process.GetName())+rowFlags(row)),
		"PID "+strconv.FormatUint(uint64(process.GetRef().GetPid()), 10)+" · "+knownText(process.GetState()),
		"CPU/core "+cpuText(process)+" · RSS "+optionalBytes(process.GetRssBytes(), process.RssBytes != nil),
		"Virtual="+optionalBytes(
			process.GetVirtualBytes(),
			process.VirtualBytes != nil,
		)+" • threads="+threadText(
			process,
		),
		"User "+knownText(process.GetUserId())+" · group "+knownText(process.GetGroupId()),
		"Parent "+parentText(process),
		"Started "+processStarted(process),
		"CPU user "+cpuDuration(process.CpuUserNs)+" · system "+cpuDuration(process.CpuSystemNs),
	)
	if model.detailsOpen {
		lines = append(lines, model.theme.Accent.Render(knownText(model.detailStatus)))
		lines = append(lines, model.detailLines...)
		lines = append(lines,
			"Lifetime "+processTarget(process.GetRef()),
			"Host "+knownText(process.GetRef().GetHostId()),
			"Boot "+knownText(process.GetRef().GetBootId()),
			"Namespace "+knownText(process.GetRef().GetNamespace()),
			model.continuityText(),
			model.coverageText(),
			model.limitationsText(),
			model.controlsText(),
			"[O] orphan · [C] cycle · [?] identity unavailable · [A] filter ancestor",
			"Parent edges use complete lifetimes, including zero start tokens; never PID alone.",
			"Filter reveals verified ancestors without changing saved folds.",
			"Total is caller-scoped, not a host-global process count.",
		)
	}
	width := max(0, model.detailWidth-panelBorderCells)
	if model.detailsOpen && width > 0 {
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
		lines = append(lines, model.theme.Warning.Render(model.actionStatus))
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
