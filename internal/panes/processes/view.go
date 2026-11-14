package processes

import (
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/ui"
)

type helpText struct {
	summary string
	detail  string
}

// View renders only visible table rows and one bounded selected-process preview.
func (model *Model) View() tea.View {
	if model.width == 0 || model.height == 0 {
		return tea.NewView("")
	}
	if model.width < minPaneWidth || model.height < minPaneHeight {
		return tea.NewView(ui.Clip("Processes needs at least 52×14 cells. "+model.watchStatus, model.width))
	}
	lines := make([]string, 0, model.height)
	lines = append(lines,
		model.theme.Heading.Render(ui.Clip("Processes • "+strconv.Itoa(model.forest.Len())+
			" lifetimes • "+strconv.Itoa(model.rows.Len())+" shown", model.width)),
		model.theme.Warning.Render(ui.Clip(model.continuityText(), model.width)),
		model.theme.Dim.Render(ui.Clip(model.coverageText(), model.width)),
		model.theme.Dim.Render(ui.Clip(model.limitationsText(), model.width)),
		model.theme.Accent.Render(ui.Clip(model.controlsText(), model.width)),
	)
	body := model.table.View(model.theme, &model.rows)
	if model.rows.Len() == 0 && model.tableHeight > tableHeaderLines {
		body += "\n" + model.theme.Warning.Render(ui.Clip(model.emptyText(), model.width))
	}
	lines = append(lines, fitLines(body, model.tableHeight)...)
	if model.confirmation != nil {
		lines = append(lines, model.confirmationView()...)
	} else if model.detailsOpen {
		lines = append(lines, model.detailView()...)
	}
	lines = append(lines, ui.Clip(model.searchLine(), model.width))
	help := model.helpLines()
	lines = append(lines, model.theme.Dim.Render(ui.Clip(help.summary, model.width)),
		model.theme.Dim.Render(ui.Clip(help.detail, model.width)))
	return tea.NewView(strings.Join(lines[:min(len(lines), model.height)], "\n"))
}

func fitLines(content string, height int) []string {
	if height <= 0 {
		return nil
	}
	lines := strings.SplitN(content, "\n", height+1)
	lines = lines[:min(len(lines), height)]
	for len(lines) < height {
		lines = append(lines, "")
	}
	return lines
}

func (model *Model) continuityText() string {
	if model.watchStatus != "" {
		return model.watchStatus
	}
	state := "SYNCHRONIZED watch"
	if model.syncState == v1.SyncState_PARTIAL || model.metadata.GetPartial() {
		state = "PARTIAL native visibility"
	}
	age := max(time.Duration(0), time.Since(model.lastReceived))
	if !model.lastReceived.IsZero() && age > sampleStaleAfter(model.intervalMS) {
		state = "STALE sample; watch continuity is not freshness"
	}
	text := state + " • age=" + observedAge(model.metadata) + " • received " + receivedAge(model.lastReceived)
	if model.intervalMS != 0 {
		text += " • sampling " + strconv.FormatUint(uint64(model.intervalMS), 10) + "ms"
	}
	text += " • seq=" + strconv.FormatUint(model.sequence, 10)
	return text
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
	return "Signals enabled by profile + broker policy; t TERM / K KILL require typed confirmation"
}

func (model *Model) emptyText() string {
	switch {
	case model.forest.Len() != 0:
		return "No search matches; Esc clears the contextual filter"
	case !model.committed:
		return "No committed snapshot; empty display does not prove an empty host"
	case !model.continuous:
		return "No current baseline; press r to resync"
	case model.metadata == nil || !model.metadata.GetEnumerationComplete() ||
		model.metadata.GetPartial() || model.syncState == v1.SyncState_PARTIAL || model.forest.ignored != 0:
		return "No visible records; incomplete/unknown coverage is not a healthy empty host"
	default:
		return "Zero processes in the completed caller-scoped native sample"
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
		return "/ " + ui.Safe(model.search.Value()) + " • contextual ancestry; Esc clears"
	}
	if model.notice != "" {
		return model.theme.Warning.Render(model.notice)
	}
	return "CPU/core = supplied cpu_cores × 100%; no subtree sums. — means unavailable, not zero."
}

func (model *Model) helpLines() helpText {
	if model.confirmation != nil {
		return helpText{
			summary: "Exact phrase + Enter sends signal • Esc cancels • no automatic retries",
			detail:  "TERM=15 • KILL=9 • broker/native permission and lifetime checks still apply",
		}
	}
	if model.searching {
		return helpText{
			summary: "Search name / PID / user ID / state; matches keep verified ancestors",
			detail:  "Enter keeps filter and exits typing • Esc clears filter and exits",
		}
	}
	return helpText{
		summary: "↑↓/jk move • PgUp/Dn • / search • space fold • Enter detail/reload",
		detail:  "Esc clear/close • [ ] detail scroll • r resync • t TERM • K KILL",
	}
}

func (model *Model) detailView() []string {
	lines := make([]string, 0, basicDetailLines+len(model.detailLines))
	row := model.selectedRow()
	if row != nil {
		process := row.Record.GetProcess()
		lines = append(lines,
			"Lifetime: "+processTarget(process.GetRef())+" • "+knownText(process.GetName())+rowFlags(row),
			"Host="+knownText(process.GetRef().GetHostId())+" boot="+knownText(process.GetRef().GetBootId()),
			"Namespace="+knownText(process.GetRef().GetNamespace())+" • parent "+parentText(process),
			"Virtual="+optionalBytes(process.GetVirtualBytes(), process.VirtualBytes != nil)+
				" • threads="+threadText(process),
			"cwd / fds / maps: unsupported by the broker process schema",
		)
	}
	lines = append(lines, model.detailLines...)
	visible := max(0, model.detailHeight-1)
	offset := min(model.detailOffset, max(0, len(lines)-visible))
	heading := "Detail • " + model.detailStatus + " • [ ] scroll " + strconv.Itoa(
		offset+1,
	) + "/" + strconv.Itoa(
		len(lines),
	)
	result := make([]string, 0, model.detailHeight)
	result = append(result, model.theme.Heading.Render(ui.Clip(heading, model.width)))
	for _, line := range lines[offset:min(len(lines), offset+visible)] {
		result = append(result, ui.Clip(line, model.width))
	}
	for len(result) < model.detailHeight {
		result = append(result, "")
	}
	return result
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
		model.theme.Danger.Render("Confirm " + target.label + " (" + strconv.FormatInt(int64(target.signal), 10) +
			"); native signal does not prove process exit"),
		"Target " + processTarget(target.reference) + " • " + target.name,
		"Host: " + knownText(target.reference.GetHostId()),
		"Boot: " + knownText(target.reference.GetBootId()),
		"Namespace: " + knownText(target.reference.GetNamespace()),
		"Type exactly: " + target.phrase,
		model.confirmInput.View(),
	}
	for index := range lines {
		lines[index] = ui.Clip(lines[index], model.width)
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
