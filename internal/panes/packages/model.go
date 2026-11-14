// Package packages presents offline native package database observations only.
// Inventory refresh never updates repositories, downloads, or changes packages.
package packages

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/omniviewdev/systems-console/internal/pane"
	"github.com/omniviewdev/systems-console/internal/session"
	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	maxQueryBytes           = 256
	maxViewWidth            = 4096
	maxViewHeight           = 512
	minimumWidth            = 60
	minimumHeight           = 12
	requestTimeout          = 15 * time.Second
	keyEnter                = "enter"
	keyEscape               = "esc"
	versionColumnWidth      = 20
	architectureColumnWidth = 12
	stateColumnWidth        = 23
	paneFrameLines          = 7
	detailPageFrameLines    = paneFrameLines + 1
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
			ui.Column{Title: "Name"},
			ui.Column{Title: "Version", Width: versionColumnWidth},
			ui.Column{Title: "Architecture", Width: architectureColumnWidth},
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
	model.table.Resize(model.width, max(0, model.height-paneFrameLines))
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
	model.session = nil
	return nil
}

// CapturesInput keeps local search and detail navigation ahead of root shortcuts.
func (model *Model) CapturesInput() bool { return model.searching || model.details }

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
	if result, ok := message.(inventoryMsg); ok {
		if !model.active || result.sessionEpoch != model.sessionEpoch || result.viewEpoch != model.viewEpoch {
			return model, nil
		}
		model.loading = false
		if model.cancel != nil {
			model.cancel()
			model.cancel = nil
		}
		if result.err != nil {
			model.err = boundedSafe(result.err.Error(), maxMetadataBytes)
			return model, nil
		}
		model.inventory = result.result
		model.filter()
		model.detailOffset = 0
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
		if model.details {
			if key.String() == "r" {
				command := model.refresh()
				return model, command
			}
			model.updateDetails(key.String())
			return model, nil
		}
		switch key.String() {
		case "/":
			model.searching = true
			model.queryBefore = model.query
		case "r":
			command := model.refresh()
			return model, command
		case keyEnter:
			model.details = model.rows.Len() != 0
			model.detailOffset = 0
		case keyEscape:
			model.query = ""
			model.filter()
		default:
			model.table.Update(message, &model.rows)
		}
	} else if !model.details {
		model.table.Update(message, &model.rows)
	}
	return model, nil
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
	case "up", "k":
		model.detailOffset = max(0, model.detailOffset-1)
	case "down", "j":
		model.detailOffset++
	case "pgup", "ctrl+u":
		model.detailOffset = max(0, model.detailOffset-max(1, model.height-detailPageFrameLines))
	case "pgdown", "ctrl+d":
		model.detailOffset += max(1, model.height-detailPageFrameLines)
	case "home", "g":
		model.detailOffset = 0
	case "end", "G":
		model.detailOffset = maxViewHeight
	}
	model.detailOffset = min(model.detailOffset, max(0, len(model.detailLines())-max(1, model.height-paneFrameLines)))
}

// View formats only visible table records or the selected bounded detail record.
func (model *Model) View() tea.View {
	if model.width < minimumWidth || model.height < minimumHeight {
		return tea.NewView(ui.Clip("Packages requires at least 60×12 terminal cells.", model.width))
	}
	lines := make([]string, 0, model.height)
	add := func(line string) { lines = append(lines, ui.Clip(line, model.width)) }
	add(model.theme.Heading.Render("Packages · offline dpkg only · other providers unsupported"))
	status := fmt.Sprintf("%d/%d loaded · installed %d · residual %d · broken %d · other %d",
		model.rows.Len(), len(model.inventory.entries), model.inventory.counts.installed,
		model.inventory.counts.residual, model.inventory.counts.broken, model.inventory.counts.other)
	add(status)
	add(model.inventory.providerLine())
	add(model.inventory.coverageLine())
	add(model.inventory.ageLine(time.Now()))
	switch {
	case model.err != "":
		add(model.theme.Danger.Render("Unavailable · retained facts stale: " + model.err))
	case model.loading:
		add("Reading native database… · previous facts retained until completion")
	case !model.active:
		add("No active host · no package provider queried")
	case model.inventory.partial:
		reason := "native visibility or continuity is incomplete"
		if len(model.inventory.limitations) != 0 {
			reason = model.inventory.limitations[len(model.inventory.limitations)-1]
		}
		add(model.theme.Warning.Render("PARTIAL: " + reason))
	case model.inventory.received:
		add("Status database only; not payload integrity or an SBOM · no transactions")
	default:
		add("No package provider observation available")
	}
	if model.details {
		available := model.height - paneFrameLines
		details := model.detailLines()
		offset := min(model.detailOffset, max(0, len(details)-available))
		for _, line := range details[offset:min(len(details), offset+available)] {
			add(line)
		}
		add(fmt.Sprintf("Details %d–%d/%d · ↑↓ scroll · r reread · Esc/Enter back", offset+1,
			min(len(details), offset+available), len(details)))
	} else {
		lines = append(lines, strings.Split(model.table.View(model.theme, &model.rows), "\n")...)
		if model.rows.Len() == 0 && model.inventory.received {
			add("No matching loaded entries; coverage above determines whether inventory is complete.")
		}
		if model.searching {
			add("/" + ui.Safe(model.query) + "▏ · loaded facts · Enter apply · Esc cancel")
		} else {
			add("↑↓ select · / loaded-fact search · r reread database · Enter details · Esc clear")
		}
	}
	if len(lines) > model.height {
		lines = lines[:model.height]
	}
	return tea.NewView(strings.Join(lines, "\n"))
}
