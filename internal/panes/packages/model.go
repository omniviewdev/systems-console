// Package packages presents a bounded, read-only native package inventory.
// Compact rows expose native state; selected details retain coverage evidence.
package packages

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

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

// Model owns one active, explicitly refreshed package inventory.
type Model struct {
	theme        *ui.Theme
	table        *ui.Table
	session      *session.Session
	cancel       context.CancelFunc
	query        string
	queryBefore  string
	err          string
	rows         packageRows
	inventory    inventory
	sessionEpoch uint64
	viewEpoch    viewEpoch
	width        int
	height       int
	detailOffset int
	active       bool
	loading      bool
	searching    bool
	details      bool
	diagnostics  bool
}

var _ pane.Pane = (*Model)(nil)

// New creates an inactive pane; Bind starts its only inventory request.
func New(theme *ui.Theme) *Model {
	if theme == nil {
		theme = ui.NewTheme(false, true)
	}
	return &Model{
		theme: theme,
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
	model.width = min(max(0, width), maxViewWidth)
	model.height = min(max(0, height), maxViewHeight)
	model.resizeTable()
}

// Bind resets all host facts before starting the active view request.
func (model *Model) Bind(connection *session.Session) tea.Cmd {
	model.Close()
	model.session = connection
	model.inventory = inventory{}
	model.rows.entries = nil
	model.query, model.queryBefore, model.err = "", "", ""
	model.table.Sync(&model.rows)
	if connection == nil {
		return nil
	}
	model.active = true
	model.sessionEpoch = connection.Epoch()
	return model.refresh()
}

// Close cancels immediately; inventory requests own no disposable native handles.
func (model *Model) Close() tea.Cmd {
	if model.cancel != nil {
		model.cancel()
		model.cancel = nil
	}
	model.viewEpoch++
	model.active, model.loading, model.searching, model.details = false, false, false, false
	model.diagnostics = false
	model.session = nil
	return nil
}

// CapturesInput keeps local search and detail navigation ahead of root shortcuts.
func (model *Model) CapturesInput() bool { return model.searching || model.details }

// Help supplies the root's on-demand key overlay.
func (model *Model) Help() string {
	return strings.Join([]string{
		"↑/↓, j/k  Select package · PgUp/PgDn  Page",
		"/  Filter · Enter  Selected details",
		"r  Refresh native inventory · d  Diagnostics",
		"Esc  Close details / clear filter",
		"Details: ↑/↓ scroll · Home/End first/last",
		"Native database only · read-only",
		"dpkg only; other providers unsupported",
	}, "\n")
}

func (model *Model) refresh() tea.Cmd {
	if !model.active || model.session == nil {
		return nil
	}
	if model.cancel != nil {
		model.cancel()
	}
	model.viewEpoch++
	model.loading, model.err = true, ""
	ctx, cancel := context.WithTimeout(model.session.Context(), requestTimeout)
	model.cancel = cancel
	client := model.session.Client()
	sessionEpoch, epoch := model.sessionEpoch, model.viewEpoch
	return func() tea.Msg {
		defer cancel()
		result, err := readInventory(ctx, client)
		return inventoryMsg{sessionEpoch: sessionEpoch, viewEpoch: epoch, result: result, err: err}
	}
}

// Update accepts results only from the current host and explicit request epoch.
func (model *Model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	defer model.resizeTable()
	if result, ok := message.(inventoryMsg); ok {
		model.acceptInventory(&result)
		return model, nil
	}
	if !model.active {
		return model, nil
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

func (model *Model) acceptInventory(result *inventoryMsg) {
	if !model.active || result.sessionEpoch != model.sessionEpoch || result.viewEpoch != model.viewEpoch {
		return
	}
	model.loading = false
	if model.cancel != nil {
		model.cancel()
		model.cancel = nil
	}
	if result.err != nil {
		model.err = boundedSafe(result.err.Error(), maxMetadataBytes)
		return
	}
	model.inventory = result.result
	model.filter()
	model.detailOffset = 0
}

func (model *Model) updateKey(key tea.KeyPressMsg) tea.Cmd {
	switch key.String() {
	case "d":
		model.diagnostics = !model.diagnostics
		model.details = model.diagnostics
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
	case keyEnter:
		model.details = true
		model.detailOffset = 0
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
			model.searching = false
			model.query = model.queryBefore
		case "backspace":
			_, size := utf8.DecodeLastRuneInString(model.query)
			model.query = model.query[:len(model.query)-size]
		case "ctrl+u":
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
}

func (model *Model) updateDetails(key string) {
	switch key {
	case keyEscape, keyEnter, "q":
		model.details = false
		model.diagnostics = false
		model.detailOffset = 0
	case "up", "k":
		model.detailOffset = max(0, model.detailOffset-1)
	case "down", "j":
		model.detailOffset++
	case "pgup", "ctrl+u":
		model.detailOffset = max(0, model.detailOffset-model.detailHeight())
	case "pgdown", "ctrl+d":
		model.detailOffset += model.detailHeight()
	case "home", "g":
		model.detailOffset = 0
	case "end", "G":
		model.detailOffset = maxViewHeight
	}
	model.detailOffset = min(model.detailOffset, max(0, len(model.currentDetailLines())-model.detailHeight()))
}

// bodyHeight reserves a single count strip and an optional filter strip.
func (model *Model) bodyHeight() int {
	height := model.height - 1
	if model.searching || model.query != "" {
		height--
	}
	return max(0, height)
}

func (model *Model) detailHeight() int { return max(1, model.bodyHeight()-frameBorderCells) }

func (model *Model) resizeTable() {
	width := model.width
	if width >= sidebarMinimumWidth {
		width -= sidebarWidth + 1
	}
	model.table.Resize(max(0, width-frameBorderCells), max(0, model.bodyHeight()-frameBorderCells))
	model.table.SetIndex(model.table.Index(), &model.rows)
}

func (model *Model) summary() string {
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
	return fmt.Sprintf("%s · %d installed · %d residual · %d broken · %d other",
		count, model.inventory.counts.installed, model.inventory.counts.residual,
		model.inventory.counts.broken, model.inventory.counts.other)
}

func (model *Model) detailsView(width, height int) string {
	lines := model.currentDetailLines()
	available := max(0, height-frameBorderCells)
	offset := min(model.detailOffset, max(0, len(lines)-available))
	content := strings.Join(lines[offset:min(len(lines), offset+available)], "\n")
	title := "Selected"
	if model.rows.Len() == 0 {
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
	if model.diagnostics {
		return model.diagnosticsLines()
	}
	return model.detailLines()
}

// View formats only visible rows and the selected bounded detail record.
func (model *Model) View() tea.View {
	if model.width <= 0 || model.height <= 0 {
		return tea.NewView("")
	}
	lines := []string{ui.Clip(model.summary(), model.width)}
	if model.searching || model.query != "" {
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
	height := model.bodyHeight()
	if model.diagnostics || (model.details && model.width < sidebarMinimumWidth) {
		return model.detailsView(model.width, height)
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
	content := model.table.View(model.theme, &model.rows)
	if model.rows.Len() == 0 {
		content += "\n" + model.theme.Dim.Render(model.emptyInventoryLabel())
	}
	title := "Packages"
	if model.inventory.source != "" {
		title += " · " + model.inventory.source
	}
	return ui.Frame(model.theme, title, content, width, height)
}

func (model *Model) emptyInventoryLabel() string {
	switch {
	case model.inventory.received && model.query != "":
		return "No matching packages"
	case !model.inventory.received && model.loading:
		return "Reading native database…"
	case !model.inventory.received:
		return "No inventory"
	default:
		return "No package records"
	}
}
