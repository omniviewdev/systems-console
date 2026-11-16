// Package packages presents native inventory and explicitly entered management views.
// Management authority comes only from qualified SDK evidence and exact approval.
package packages

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"

	"github.com/omniviewdev/systems-console/internal/pane"
	"github.com/omniviewdev/systems-console/internal/session"
	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	maxQueryBytes           = 256
	maxViewWidth            = 4096
	maxViewHeight           = 512
	sidebarMinimumWidth     = 110
	sidebarWidth            = 40
	requestTimeout          = 15 * time.Second
	keyEnter                = "enter"
	keyEscape               = "esc"
	keyUp                   = "up"
	keyDown                 = "down"
	keyPageUp               = "pgup"
	keyPageDown             = "pgdown"
	keyHome                 = "home"
	keyEnd                  = "end"
	keyControlU             = "ctrl+u"
	keyControlD             = "ctrl+d"
	keyBackspace            = "backspace"
	valueNotObserved        = "not observed"
	valueNotEstablished     = "not established"
	packageHeaderLines      = 2
	versionColumnWidth      = 18
	architectureColumnWidth = 8
	stateColumnWidth        = 16
	frameBorderCells        = 2
)

type viewEpoch uint64

type inventoryMsg struct {
	err          error
	result       inventory
	sessionEpoch uint64
	viewEpoch    viewEpoch
}

type packageClient interface {
	inventoryClient
	packageInspector
	packageProviderClient
}

// Model owns native inventory, provider evidence and bounded management views.
type Model struct {
	theme           *ui.Theme
	table           *ui.Table
	sdk             packageClient
	ctx             context.Context
	cancel          context.CancelFunc
	query           string
	queryBefore     string
	selectionBefore string
	err             string
	rows            packageRows
	inspection      packageInspection
	providers       providerBrowser
	management      managementWorkspace
	inventory       inventory
	sessionEpoch    uint64
	viewEpoch       viewEpoch
	width           int
	height          int
	detailOffset    int
	errCode         v1.Code
	active          bool
	loading         bool
	searching       bool
	details         bool
	diagnostics     bool
	providerView    bool
	subtab          packageSubtab
}

var _ pane.Pane = (*Model)(nil)

// New creates an inactive pane; Bind reads inventory and Enter inspects a selection.
func New(theme *ui.Theme) *Model {
	if theme == nil {
		theme = ui.NewTheme(false, true)
	}
	return &Model{
		theme:      theme,
		providers:  newProviderBrowser(),
		management: newManagementWorkspace(),
		table: ui.NewTable(
			ui.Column{Title: "Package"},
			ui.Column{Title: "Version", Width: versionColumnWidth},
			ui.Column{Title: "Arch", Width: architectureColumnWidth},
			ui.Column{Title: "State", Width: stateColumnWidth},
		),
	}
}

// Init has no background subscriptions or timers.
func (model *Model) Init() tea.Cmd { return nil }

// Resize bounds terminal-derived allocations before rendering.
func (model *Model) Resize(width, height int) {
	if model.width != min(max(0, width), maxViewWidth) {
		model.management.reviewSeen = 0
	}
	model.width = min(max(0, width), maxViewWidth)
	model.height = min(max(0, height), maxViewHeight)
	if model.management.approving && !model.approvalFits() {
		model.management.approving, model.management.approval = false, ""
		model.management.err = "Approval closed: resize to show the full required phrase and caret, then review and type approval again"
	}
	model.resizeTable()
}

// Bind resets all host facts before starting the active view request.
func (model *Model) Bind(connection *session.Session) tea.Cmd {
	previousEpoch := model.sessionEpoch
	model.Close()
	model.providers.clear()
	model.inventory = inventory{}
	model.rows.entries = nil
	model.query, model.queryBefore, model.err = "", "", ""
	model.errCode = v1.Code_OK
	model.table.Sync(&model.rows)
	if connection == nil {
		model.management = newManagementWorkspace()
		return nil
	}
	model.active = true
	model.sdk, model.ctx = connection.Client(), connection.Context()
	model.sessionEpoch = connection.Epoch()
	model.bindManagement(previousEpoch)
	return model.refresh()
}

// Close cancels display work only; durable-owner native writes continue independently.
func (model *Model) Close() tea.Cmd {
	if model.cancel != nil {
		model.cancel()
		model.cancel = nil
	}
	model.resetInspection()
	model.providers.stop()
	model.management.stop()
	model.subtab = subtabInstalled
	model.viewEpoch++
	model.active, model.loading, model.searching, model.details = false, false, false, false
	model.diagnostics = false
	model.providerView = false
	model.sdk, model.ctx = nil, nil
	return nil
}

// CapturesInput reserves only typed search and approval input.
// Read-only details leave global navigation and help available.
func (model *Model) CapturesInput() bool {
	return model.searching || model.management.searching || model.management.approving
}

const (
	helpGroupBrowse     = "Browse"
	helpGroupDetails    = "Details"
	helpGroupFilter     = "Filter"
	helpGroupProviders  = "Providers"
	helpGroupManagement = "Management"
)

// Help supplies the root's on-demand key overlay.
func (model *Model) Help() []pane.HelpBinding {
	return append([]pane.HelpBinding{
		{Keys: "Tab / Shift+Tab", Action: "Installed · Available · Updates · Jobs · Providers", Group: helpGroupBrowse},
		{Keys: "↑/↓ · j/k", Action: "Select package or provider", Group: helpGroupBrowse},
		{Keys: "PgUp/PgDn", Action: "Page visible rows or details", Group: helpGroupBrowse},
		{Keys: "/", Action: "Search current view; Enter applies", Group: helpGroupBrowse},
		{Keys: "Enter", Action: "Read selected details; never directly applies updates", Group: helpGroupBrowse},
		{Keys: "r", Action: "Explicitly refresh selected view only", Group: helpGroupBrowse},
		{Keys: "d", Action: "Toggle inventory diagnostics", Group: helpGroupBrowse},
		{Keys: "v", Action: "Read native provider evidence", Group: helpGroupBrowse},
		{Keys: "m", Action: "Explicitly enter package management", Group: helpGroupBrowse},
		{Keys: "Enter", Action: "Open provider fields, format and limits", Group: helpGroupProviders},
		{Keys: "d", Action: "Toggle provider provenance and selectors", Group: helpGroupProviders},
		{Keys: "v · Esc", Action: "Return to unchanged inventory", Group: helpGroupProviders},
		{Keys: "↑/↓ · j/k · PgUp/PgDn", Action: "Scroll details", Group: helpGroupDetails},
		{Keys: "Home/End · g/G", Action: "First or last detail line", Group: helpGroupDetails},
		{Keys: "Enter · Esc", Action: "Close read-only details", Group: helpGroupDetails},
		{Keys: "Enter / Esc", Action: "Apply / cancel search", Group: helpGroupFilter},
		{Keys: "Ctrl+U", Action: "Clear typed text", Group: helpGroupFilter},
	}, managementHelp()...)
}

func (model *Model) refresh() tea.Cmd {
	if model.subtab.managed() {
		return model.refreshManagement()
	}
	if model.providerView {
		return model.refreshProviders()
	}
	if !model.active || model.sdk == nil || model.ctx == nil {
		return nil
	}
	if model.cancel != nil {
		model.cancel()
	}
	model.resetInspection()
	model.viewEpoch++
	model.loading, model.err = true, ""
	model.errCode = v1.Code_OK
	ctx, cancel := context.WithTimeout(model.ctx, requestTimeout)
	model.cancel = cancel
	brokerClient := model.sdk
	sessionEpoch, epoch := model.sessionEpoch, model.viewEpoch
	return func() tea.Msg {
		defer cancel()
		result, err := readInventory(ctx, brokerClient)
		return inventoryMsg{sessionEpoch: sessionEpoch, viewEpoch: epoch, result: result, err: err}
	}
}

// Update accepts results only from the current host and explicit request epoch.
func (model *Model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	defer model.resizeTable()
	defer model.syncInspectionSelection()
	if handled, command := model.updateManagementMessage(message); handled {
		return model, command
	}
	if result, ok := message.(inventoryMsg); ok {
		command := model.acceptInventory(&result)
		return model, command
	}
	if result, ok := message.(packageInspectionMsg); ok {
		model.acceptInspection(&result)
		return model, nil
	}
	if result, ok := message.(packageProvidersMsg); ok {
		model.acceptProviders(&result)
		return model, nil
	}
	if !model.active {
		return model, nil
	}
	if !model.CapturesInput() {
		if key, ok := message.(tea.KeyPressMsg); ok {
			if handled, command := model.updateSubtabKey(key.String()); handled {
				return model, command
			}
		}
	}
	if model.subtab.managed() {
		command := model.updateManagement(message)
		return model, command
	}
	if model.providerView {
		command := model.updateProviders(message)
		if !model.providerView {
			model.subtab = subtabInstalled
		}
		return model, command
	}
	if model.searching {
		model.updateSearch(message)
		return model, nil
	}
	if key, ok := message.(tea.KeyPressMsg); ok {
		command := model.updateKey(key)
		return model, command
	}
	if !model.details {
		model.table.Update(message, &model.rows)
	}
	return model, nil
}

func (model *Model) acceptInventory(result *inventoryMsg) tea.Cmd {
	if !model.active || model.providerView || model.subtab != subtabInstalled ||
		result.sessionEpoch != model.sessionEpoch || result.viewEpoch != model.viewEpoch {
		return nil
	}
	model.loading = false
	if model.cancel != nil {
		model.cancel()
		model.cancel = nil
	}
	if result.err != nil {
		model.err = boundedSafe(result.err.Error(), maxMetadataBytes)
		if status, ok := errors.AsType[*client.Error](result.err); ok {
			model.errCode = status.Code
		}
		return nil
	}
	model.inventory = result.result
	model.filter()
	model.detailOffset = 0
	if model.details && !model.diagnostics {
		return model.inspectSelected()
	}
	return nil
}

func (model *Model) updateKey(key tea.KeyPressMsg) tea.Cmd {
	switch key.String() {
	case "v":
		return model.selectSubtab(subtabProviders)
	case "d":
		model.diagnostics = !model.diagnostics
		model.details = model.diagnostics
		if !model.details && model.inspection.loading {
			model.resetInspection()
		}
		model.detailOffset = 0
		return nil
	case "r":
		return model.refresh()
	}
	if model.details {
		model.updateDetails(key.String())
		return nil
	}
	switch key.String() {
	case "/":
		model.searching = true
		model.queryBefore = model.query
		model.selectionBefore = model.table.Selected()
	case keyEnter:
		model.details = true
		model.detailOffset = 0
		return model.inspectSelected()
	case keyEscape:
		model.query = ""
		model.filter()
	default:
		model.table.Update(key, &model.rows)
	}
	return nil
}

func (model *Model) updateSearch(message tea.Msg) {
	switch event := message.(type) {
	case tea.KeyPressMsg:
		switch event.String() {
		case keyEnter:
			model.searching = false
		case keyEscape:
			model.cancelSearch()
			return
		case keyBackspace:
			_, size := utf8.DecodeLastRuneInString(model.query)
			model.query = model.query[:len(model.query)-size]
		case keyControlU:
			model.query = ""
		default:
			model.appendQuery(event.Key().Text)
		}
	case tea.PasteMsg:
		model.appendQuery(event.Content)
	default:
		return
	}
	model.filter()
}

func (model *Model) cancelSearch() {
	model.searching = false
	model.query = model.queryBefore
	model.filter()
	for index := range model.rows.Len() {
		if model.rows.Key(index) == model.selectionBefore {
			model.table.SetIndex(index, &model.rows)
			break
		}
	}
}

func (model *Model) appendQuery(text string) {
	for _, character := range text[:min(len(text), maxQueryBytes)] {
		if !unicode.IsGraphic(character) || len(model.query)+utf8.RuneLen(character) > maxQueryBytes {
			continue
		}
		model.query += string(character)
	}
}

func (model *Model) filter() {
	model.rows.entries = model.rows.entries[:0]
	query := strings.ToLower(model.query)
	for index := range model.inventory.entries {
		entry := &model.inventory.entries[index]
		if matches(entry.native, query) {
			model.rows.entries = append(model.rows.entries, entry)
		}
	}
	model.table.Sync(&model.rows)
	model.syncInspectionSelection()
}

func (model *Model) updateDetails(key string) {
	switch key {
	case keyEscape, keyEnter, "q":
		if model.inspection.loading {
			model.resetInspection()
		}
		model.details = false
		model.diagnostics = false
		model.detailOffset = 0
	case keyUp, "k":
		model.detailOffset = max(0, model.detailOffset-1)
	case keyDown, "j":
		model.detailOffset++
	case keyPageUp, keyControlU:
		model.detailOffset = max(0, model.detailOffset-model.detailHeight())
	case keyPageDown, keyControlD:
		model.detailOffset += model.detailHeight()
	case keyHome, "g":
		model.detailOffset = 0
	case keyEnd, "G":
		model.detailOffset = maxInspectionLines
	}
	model.detailOffset = min(model.detailOffset, max(0, len(model.currentDetailLines())-model.detailHeight()))
}

// bodyHeight reserves the subtab strip, count strip and optional filter strip.
func (model *Model) bodyHeight() int {
	height := model.height - packageHeaderLines
	if !model.providerView && (model.searching || model.query != "") {
		height--
	}
	return max(0, height)
}

func (model *Model) detailHeight() int { return max(1, model.bodyHeight()-frameBorderCells) }

func (model *Model) resizeTable() {
	if model.subtab.managed() {
		model.resizeManagement()
		return
	}
	if model.providerView {
		model.providers.resize(model.width, model.bodyHeight())
		return
	}
	width := model.width
	if width >= sidebarMinimumWidth {
		width -= sidebarWidth + 1
	}
	model.table.Resize(max(0, width-frameBorderCells), max(0, model.bodyHeight()-frameBorderCells))
	model.table.SetIndex(model.table.Index(), &model.rows)
}

func (model *Model) summary() string {
	if model.providerView {
		return model.providerSummary()
	}
	if !model.inventory.received {
		switch {
		case model.loading:
			return model.theme.Accent.Render("READING")
		case model.err != "":
			return model.theme.Danger.Render("UNAVAILABLE")
		case !model.active:
			return model.theme.Dim.Render("No active host")
		default:
			return model.theme.Dim.Render("No inventory")
		}
	}
	count := fmt.Sprintf("%d packages", len(model.inventory.entries))
	if model.query != "" {
		count = fmt.Sprintf("%d/%d packages", model.rows.Len(), len(model.inventory.entries))
	}
	badge := ""
	switch {
	case model.err != "":
		badge = model.theme.Danger.Render("STALE")
	case model.loading:
		badge = model.theme.Accent.Render("READING")
	case model.inventory.partial || !model.inventory.complete || !model.inventory.coverageKnown:
		badge = model.theme.Warning.Render("PARTIAL")
	}
	if badge != "" {
		count = badge + " · " + count
	}
	var summary strings.Builder
	summary.WriteString(count)
	for index, label := range model.inventory.counts.labels {
		if label != "" {
			fmt.Fprintf(&summary, " · %d %s", model.inventory.counts.totals[index], label)
		}
	}
	if additional := model.inventory.counts.additional; additional != 0 {
		fmt.Fprintf(&summary, " · %d more", additional)
	}
	return summary.String()
}

func (model *Model) detailsView(width, height int) string {
	lines := model.currentDetailLines()
	available := max(0, height-frameBorderCells)
	offset := min(model.detailOffset, max(0, len(lines)-available))
	content := strings.Join(lines[offset:min(len(lines), offset+available)], "\n")
	title := "Selected"
	if model.providerView {
		title = "Provider fields"
	} else if model.rows.Len() == 0 {
		title = "Inventory"
	}
	if model.diagnostics {
		title = "Diagnostics"
	}
	if model.details {
		title += " · " + fmt.Sprintf("%d/%d", offset+1, len(lines))
	}
	return ui.Frame(model.theme, title, content, width, height)
}

func (model *Model) currentDetailLines() []string {
	if model.providerView {
		return wrapInspectionLines(model.providerDetailLines(), max(1, model.width-frameBorderCells))
	}
	lines := model.detailLines()
	if model.diagnostics {
		lines = model.diagnosticsLines()
	}
	if !model.details {
		return lines
	}
	width := model.width
	if width >= sidebarMinimumWidth && !model.diagnostics {
		width = sidebarWidth
	}
	return wrapInspectionLines(lines, max(1, width-frameBorderCells))
}

// View formats only visible rows and the selected bounded detail record.
func (model *Model) View() tea.View {
	if model.width <= 0 || model.height <= 0 {
		return tea.NewView("")
	}
	if model.subtab.managed() {
		return tea.NewView(model.managementView())
	}
	lines := []string{model.subtabLine(), ui.Clip(model.summary(), model.width)}
	if !model.providerView && (model.searching || model.query != "") {
		lines = append(lines, model.filterLine())
	}
	lines = append(lines, model.bodyView())
	// Frame owns normal geometry; this bounds even one-row terminal allocations.
	return tea.NewView(lipgloss.NewStyle().MaxWidth(model.width).MaxHeight(model.height).
		Render(strings.Join(lines, "\n")))
}

func (model *Model) filterLine() string {
	filter := "Filter: " + ui.Safe(model.query)
	if model.searching {
		filter += "▏"
	}
	return ui.Clip(model.theme.Accent.Render(filter), model.width)
}

func (model *Model) bodyView() string {
	if model.providerView {
		return model.providerBodyView()
	}
	height := model.bodyHeight()
	if model.diagnostics || (model.details && model.width < sidebarMinimumWidth) {
		return model.detailsView(model.width, height)
	}
	if model.rows.Len() == 0 {
		return model.inventoryFrame(model.width, height)
	}
	width := model.width
	wide := width >= sidebarMinimumWidth
	if wide {
		width -= sidebarWidth + 1
	}
	body := model.inventoryFrame(width, height)
	if !wide {
		return body
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, body, " ",
		model.detailsView(sidebarWidth, height))
}

func (model *Model) inventoryFrame(width, height int) string {
	var content string
	if model.rows.Len() == 0 {
		content = model.theme.Dim.Render(model.emptyInventoryLabel())
	} else {
		content = model.table.View(model.theme, &model.rows)
	}
	title := "Packages"
	switch model.inventory.source {
	case "darwin:homebrew-installed-metadata":
		title += " · Homebrew"
	case "linux:dpkg-status", "dpkg:configured-status-file":
		title += " · dpkg"
	case "linux:apk-installed", "apk:configured-installed-file":
		title += " · APK"
	}
	return ui.Frame(model.theme, title, content, width, height)
}

func (model *Model) emptyInventoryLabel() string {
	switch {
	case model.err != "" && !model.inventory.received:
		switch model.errCode {
		case v1.Code_UNSUPPORTED:
			return "Package inventory unsupported on this host\nChoose a supported host · d diagnostics"
		case v1.Code_PERMISSION_DENIED, v1.Code_POLICY_DENIED:
			return "Package inventory access denied\nCheck native read access and broker policy · r retry · d diagnostics"
		case v1.Code_OK, v1.Code_INVALID_ARGUMENT, v1.Code_NOT_FOUND, v1.Code_RESOURCE_GONE,
			v1.Code_STALE_IDENTITY, v1.Code_RESOURCE_EXHAUSTED, v1.Code_DEADLINE_EXCEEDED,
			v1.Code_CANCELLED, v1.Code_INTERNAL, v1.Code_TRANSPORT, v1.Code_DATA_GAP,
			v1.Code_RESYNC_REQUIRED, v1.Code_INCOMPATIBLE_VERSION:
			// Other native errors use the common unavailable state.
		}
		return "Package inventory unavailable\nCheck host connection and provider · r retry · d diagnostics"
	case model.err != "":
		return "Cached inventory is empty; refresh failed\nr retry · d diagnostics"
	case model.inventory.received && model.query != "":
		return "No matching packages\n/ change filter · Esc clear filter"
	case !model.inventory.received && model.loading:
		return "Reading native installed metadata…"
	case !model.active:
		return "No active host\nConnect to a host to read package inventory"
	case !model.inventory.received:
		return "No inventory received\nr retry · d diagnostics"
	case model.inventory.partial || !model.inventory.complete || !model.inventory.coverageKnown:
		return "No package records within partial native coverage\nr refresh · d coverage and limits"
	default:
		return "No package records within native coverage\nr refresh · d coverage"
	}
}
