package observations

import (
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/pane"
	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	panelBorderSize               = 2
	minimumPaneHeight             = panelBorderSize + 1
	detailSplitMinimumHeight      = 8
	detailSidebarMinimumWidth     = 104
	detailSidebarMaximumWidth     = 46
	detailSidebarShareNumerator   = 2
	detailSidebarShareDenominator = 5
	detailDrawerMaximumHeight     = 10
	detailDrawerHeightDivisor     = 2
	mountSummaryMinimumHeight     = 9
	mountSummaryHeight            = 2
	compactTabsMinimumWidth       = 44
	dashboardMinimumWidth         = 60
	dashboardMinimumHeight        = 20
	badgeInitialCapacity          = 5
)

type paneLayout struct {
	width, height             int
	detailWidth, detailHeight int
	headers, summary          int
	horizontal                bool
}

func (model *Model) layout() paneLayout {
	layout := paneLayout{width: model.width, height: max(0, model.height-1), headers: 1}
	if (model.searching || model.query != "") && model.height >= minimumPaneHeight {
		layout.headers++
		layout.height--
	}
	if model.details && layout.height >= detailSplitMinimumHeight {
		if model.width >= detailSidebarMinimumWidth {
			layout.horizontal = true
			layout.detailWidth = min(detailSidebarMaximumWidth,
				model.width*detailSidebarShareNumerator/detailSidebarShareDenominator)
			layout.detailHeight = layout.height
			layout.width -= layout.detailWidth
		} else {
			layout.detailHeight = min(detailDrawerMaximumHeight, layout.height/detailDrawerHeightDivisor)
			layout.detailWidth = model.width
			layout.height -= layout.detailHeight
		}
	}
	if model.hasSummary() && layout.height >= mountSummaryMinimumHeight {
		layout.summary = mountSummaryHeight
	}
	return layout
}

// hasSummary reports whether the active table has a two-line header over its rows.
func (model *Model) hasSummary() bool {
	mode := model.current().mode
	return mode == mountRows || mode == cpuRows || mode == diskRows || mode == groupRows || mode == zfsRows ||
		mode == driveRows || mode == policyRows || mode == policyRecordRows
}

func (model *Model) tableSummary(width int) string {
	switch model.current().mode {
	case cpuRows:
		return model.topologyHeader(width)
	case diskRows:
		return model.ioPressureSummary(width)
	case groupRows:
		return model.groupHeader(width)
	case zfsRows:
		return model.zfsHeader(width)
	case driveRows:
		return model.driveHeader(width)
	case policyRows:
		return model.policyHeader(width)
	case policyRecordRows:
		return model.policyRecordHeader(width)
	case hostRows, mountRows, interfaceRows, routeRows, neighborRows, socketRows, identityRows, capabilityRows,
		schemaRows, metadataRows, diagnosticRows, historyRows, traceAccessRows, pressureRows, logRows,
		memoryRows, sensorRows:
	}
	return model.mountSummary(width)
}

// View fills only the body allocation; the application owns global navigation.
func (model *Model) View() tea.View {
	if model.width <= 0 || model.height <= 0 {
		return tea.NewView("")
	}
	if model.width < panelBorderSize || model.height < minimumPaneHeight {
		return tea.NewView(fitArea(model.tabs(), model.width, model.height))
	}
	if model.current().mode == logRows {
		return tea.NewView(fitArea(
			model.tabs()+"\n"+model.logs.View().Content, model.width, model.height))
	}
	layout := model.layout()
	lines := []string{fitArea(model.tabs(), model.width, 1)}
	if layout.headers > 1 {
		query := "/ " + ui.Safe(model.query)
		if model.searching {
			query += "▏"
		}
		lines = append(lines, fitArea(model.theme.Accent.Render(query), model.width, 1))
	}
	body := model.primaryView(layout)
	if layout.detailHeight > 0 {
		details := model.detailView(layout.detailWidth, layout.detailHeight)
		if layout.horizontal {
			body = lipgloss.JoinHorizontal(lipgloss.Top, body, details)
		} else {
			body = lipgloss.JoinVertical(lipgloss.Left, body, details)
		}
	}
	lines = append(lines, body)
	return tea.NewView(strings.Join(lines, "\n"))
}

func (model *Model) primaryView(layout paneLayout) string {
	if model.details && layout.detailHeight == 0 {
		return model.detailView(layout.width, layout.height)
	}
	if model.current().mode == hostRows && model.rows.Len() > 0 && model.query == "" &&
		!model.searching && layout.width >= dashboardMinimumWidth && layout.height >= dashboardMinimumHeight {
		return model.dashboard(layout.width, layout.height)
	}
	content := ui.DescriptionWarning(model.theme, "State", model.emptyReason())
	if model.observationTone() == detailDanger {
		content = ui.DescriptionDanger(model.theme, "State", model.emptyReason())
	}
	if model.rows.Len() > 0 {
		content = model.table.View(model.theme, &model.rows)
		if layout.summary > 0 {
			content = model.tableSummary(max(0, layout.width-panelBorderSize)) + "\n" + content
		}
	}
	return ui.Frame(model.theme, model.viewTitle(), content, layout.width, layout.height)
}

// tabs shows every subview when they fit. Otherwise it shows a window that always holds the active
// tab, with ‹ and › marking hidden tabs on either side, so a narrow terminal never hides the selection.
func (model *Model) tabs() string {
	if model.width < compactTabsMinimumWidth {
		return model.theme.Accent.Render(model.current().name)
	}
	window := tabWindow(model.views, model.active, model.width)
	first, last := window.first, window.last
	tabs := make([]string, 0, last-first+tabMarkers)
	if first > 0 {
		tabs = append(tabs, model.theme.Dim.Render("‹"))
	}
	for index := first; index <= last; index++ {
		label := " " + model.views[index].name + " "
		if index == model.active {
			tabs = append(tabs, model.theme.Selected.Render(label))
		} else {
			tabs = append(tabs, model.theme.Dim.Render(label))
		}
	}
	if last < len(model.views)-1 {
		tabs = append(tabs, model.theme.Dim.Render("›"))
	}
	return strings.Join(tabs, " ")
}

const tabMarkers = 2

// tabRange is the first and last visible tab.
type tabRange struct{ first, last int }

// tabWindow returns the widest run of tabs around active that fits width, markers included.
func tabWindow(views []subview, active, width int) tabRange {
	if len(views) == 0 {
		return tabRange{0, -1}
	}
	size := func(index int) int { return ansi.StringWidth(views[index].name) + tabMarkers + 1 }
	used := size(active) - 1
	first, last := active, active
	for grew := true; grew; {
		grew = false
		markers := 0
		if first > 0 {
			markers += tabMarkers
		}
		if last < len(views)-1 {
			markers += tabMarkers
		}
		if last < len(views)-1 && used+size(last+1)+markers <= width {
			last++
			used += size(last)
			grew = true
		}
		if first > 0 && used+size(first-1)+markers <= width {
			first--
			used += size(first)
			grew = true
		}
	}
	return tabRange{first, last}
}

func (model *Model) viewTitle() string {
	title := model.current().name
	if model.current().mode == schemaRows {
		title += " · " + model.schemaProbe
	}
	if model.rows.Len() > 0 {
		title += " · " + strconv.Itoa(model.table.Index()+1) + "/" + strconv.Itoa(model.rows.Len())
		if model.query != "" {
			title += " of " + strconv.Itoa(len(model.rows.items))
		}
	}
	if badges := model.badges(); badges != "" {
		title += " · " + badges
	}
	return title
}

func (model *Model) badges() string {
	badges := make([]string, 0, badgeInitialCapacity)
	if model.current().mode == traceAccessRows {
		badges = append(badges, "INVENTORY")
	}
	if model.loading {
		badges = append(badges, "SYNC")
	}
	if model.stale && model.rows.Len() > 0 {
		badges = append(badges, "STALE")
	}
	badges = model.appendCoverageBadges(badges)
	badges = model.appendContinuityBadge(badges)
	if model.rows.Len() == 0 && !model.loading && strings.HasPrefix(model.status, "Unavailable") {
		badges = append(badges, "ERROR")
	}
	if age := model.ageBadge(); age != "" {
		badges = append(badges, age)
	}
	return strings.Join(badges, " · ")
}

func (model *Model) appendCoverageBadges(badges []string) []string {
	coverage := model.coverageState()
	if coverage.unknown {
		badges = append(badges, "COV?")
	}
	if coverage.partial {
		badges = append(badges, "PARTIAL")
	}
	return badges
}

type coverageFlags struct {
	partial bool
	unknown bool
}

func (model *Model) coverageState() coverageFlags {
	coverage := coverageFlags{partial: model.limited}
	if batch := model.metadata; batch != nil {
		metadata := batch.GetMetadata()
		coverage.partial = coverage.partial || metadata.GetPartial() || batch.GetSyncState() == v1.SyncState_PARTIAL
		if model.enumeratedView() {
			message := metadata.ProtoReflect()
			field := message.Descriptor().Fields().ByName("enumeration_complete")
			coverage.unknown = !message.Has(field)
			coverage.partial = coverage.partial || (!coverage.unknown && !metadata.GetEnumerationComplete())
		}
	}
	return coverage
}

func (model *Model) observationTone() detailTone {
	if model.rows.Len() == 0 && !model.loading && strings.HasPrefix(model.status, "Unavailable") {
		return detailDanger
	}
	coverage := model.coverageState()
	sync := model.metadata.GetSyncState()
	if model.metadata == nil || model.loading || model.stale || model.gap || model.lost > 0 ||
		coverage.partial || coverage.unknown || sync == v1.SyncState_GAP_DETECTED || sync == v1.SyncState_SYNC_RESYNC_REQUIRED {
		return detailWarning
	}
	return detailNormal
}

func (model *Model) appendContinuityBadge(badges []string) []string {
	batch := model.metadata
	gap := model.gap || model.lost > 0 || batch.GetSyncState() == v1.SyncState_GAP_DETECTED ||
		batch.GetSyncState() == v1.SyncState_SYNC_RESYNC_REQUIRED
	if !gap {
		return badges
	}
	badge := "GAP"
	if model.lost > 0 {
		badge += " " + number(model.lost)
	}
	return append(badges, badge)
}

func (model *Model) ageBadge() string {
	observed := model.metadata.GetMetadata().GetObservedUnixNano()
	if observed <= 0 {
		return ""
	}
	now := time.Now()
	age := observedAge(observed, now)
	if observed > now.UnixNano() {
		age = "clock?"
	}
	return "age " + age
}

func (model *Model) enumeratedView() bool {
	switch model.current().mode {
	case mountRows, diskRows, interfaceRows, routeRows, neighborRows, socketRows,
		identityRows, capabilityRows, schemaRows, traceAccessRows, groupRows, zfsRows, sensorRows, driveRows,
		policyRows, policyRecordRows:
		return true
	case hostRows, cpuRows, metadataRows, diagnosticRows, historyRows, pressureRows, logRows, memoryRows:
		return false
	}
	return false
}

const (
	helpGroupBrowse  = "Browse"
	helpGroupInspect = "Inspect"
	helpGroupSearch  = "Search"
)

// Help is used only by the application's on-demand help overlay.
func (model *Model) Help() []pane.HelpBinding {
	if model.current().mode == logRows {
		return append([]pane.HelpBinding{
			{Keys: "Tab / Shift+Tab", Action: "Switch subview", Group: helpGroupBrowse},
		}, model.logs.Help()...)
	}
	bindings := []pane.HelpBinding{
		{Keys: "Tab / Shift+Tab", Action: "Switch subview", Group: helpGroupBrowse},
		{Keys: "↑/↓ · j/k", Action: "Select row", Group: helpGroupBrowse},
		{Keys: "PgUp/PgDn · Home/End", Action: "Page or jump to first / last row", Group: helpGroupBrowse},
		{Keys: "/", Action: "Search loaded rows", Group: helpGroupBrowse},
		{
			Keys:   "r / Ctrl+R",
			Action: "Refresh active dataset; Drives reads only here, never by itself",
			Group:  helpGroupBrowse,
		},
		{Keys: "Enter", Action: "Toggle selected facts", Group: helpGroupInspect},
		{Keys: "[ / ]", Action: "Scroll selected detail", Group: helpGroupInspect},
		{Keys: "d", Action: "Toggle diagnostic context", Group: helpGroupInspect},
		{
			Keys:   "o",
			Action: "Groups: choose the cgroup root to read below (needs resource_groups)",
			Group:  helpGroupBrowse,
		},
		{Keys: "‹ / ›", Action: "More tabs to the left / right; Tab moves to them", Group: helpGroupBrowse},
		{
			Keys:   "Drives",
			Action: "Physical drives and slots (needs drive_topology); SES status only with enclosure_queries",
			Group:  helpGroupInspect,
		},
		{
			Keys:   "? / — / sampling ?",
			Action: "Rate needs a second collection / no value / not yet sampled; never a zero",
			Group:  helpGroupInspect,
		},
		{Keys: "Esc", Action: "Back / close selected detail", Group: helpGroupInspect},
		{Keys: "Enter", Action: "Finish search", Group: helpGroupSearch},
		{Keys: "Esc", Action: "Cancel / clear search", Group: helpGroupSearch},
		{Keys: "Backspace / Ctrl+H", Action: "Delete last search character", Group: helpGroupSearch},
		{Keys: "Ctrl+U", Action: "Clear search text", Group: helpGroupSearch},
	}
	return slices.Concat(bindings, model.policyHelp())
}

// policyHelp lists the Policies keys, which only Capabilities has.
func (model *Model) policyHelp() []pane.HelpBinding {
	if model.destination != pane.Capabilities {
		return nil
	}
	return []pane.HelpBinding{
		{
			Keys:   "v / l",
			Action: "Policies: validate / load a local policy file; loading needs collection_grants",
			Group:  helpGroupInspect,
		},
		{Keys: "u", Action: "Policies: unload the selected policy; y confirms", Group: helpGroupInspect},
		{Keys: "Tab", Action: "Policies → Policy records: watch the selected record type", Group: helpGroupBrowse},
	}
}

func fitArea(content string, width, height int) string {
	if width <= 0 || height <= 0 {
		return ""
	}
	var out strings.Builder
	out.Grow(width * height)
	for index := range height {
		if index > 0 {
			out.WriteByte('\n')
		}
		line, rest, _ := strings.Cut(content, "\n")
		content = rest
		line = ui.Clip(line, width)
		out.WriteString(line)
		out.WriteString(strings.Repeat(" ", max(0, width-ansi.StringWidth(line))))
	}
	return out.String()
}
