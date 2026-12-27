package processes

import (
	"context"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"

	"github.com/omniviewdev/systems-console/internal/pane"
	"github.com/omniviewdev/systems-console/internal/session"
	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	processProbeID      = "processes"
	capabilitiesProbeID = "capabilities"
	processControlID    = "process.control"
	noActiveSession     = "no active session"
	noSelectionText     = "No selection"
	noBaselineText      = "No current baseline"
	keyEnter            = "enter"
	keyEscape           = "esc"
)

const (
	maxPaneWidth   = 512
	maxPaneHeight  = 200
	maxSearchRunes = 256
	requestTimeout = 5 * time.Second
)

const (
	pidColumnWidth   = 7
	cpuColumnWidth   = 8
	rssColumnWidth   = 10
	stateColumnWidth = 5
	inputPromptWidth = 2
	widePaneWidth    = 80
	minInspector     = 30
	inspectorPercent = 40
	tableHeaderLines = 2
)

const (
	panelBorderCells = 2
	paneStatusLines  = 2
	statusColumnGap  = 2
	percentDivisor   = 100
	fullSummaryWidth = 56
)

type messageStamp struct {
	session uint64
	view    uint64
	request uint64
	pane    pane.ID
}

// Model owns one active process watch and bounded, explicitly requested detail.
// Root must forward this package's asynchronous messages even after focus changes.
type Model struct {
	theme            *ui.Theme
	table            *ui.Table
	forest           *Forest
	broker           *client.Client
	subscription     *client.Subscription
	sdkView          *client.View
	metadata         *v1.Metadata
	confirmation     *signalConfirmation
	sessionContext   context.Context
	viewContext      context.Context
	cancelView       context.CancelFunc
	cancelDetail     context.CancelFunc
	cancelAction     context.CancelFunc
	cancelInventory  context.CancelFunc
	rowIndex         map[string]int
	lastReceived     time.Time
	watchStatus      string
	controlReason    string
	actionStatus     string
	detailStatus     string
	detailKey        string
	filterAnchor     string
	notice           string
	sourceGeneration string
	detailLines      []string
	inventoryLines   []string
	inventoryKey     string
	inventoryStatus  string
	inventoryName    string
	cgroup           cgroupFilter
	search           textinput.Model
	confirmInput     textinput.Model
	rows             processRows
	history          resourceHistory
	watchStamp       messageStamp
	capsStamp        messageStamp
	detailStamp      messageStamp
	actionStamp      messageStamp
	inputStamp       messageStamp
	inventoryStamp   messageStamp
	sessionEpoch     uint64
	viewEpoch        uint64
	requestID        uint64
	sequence         uint64
	lost             uint64
	intervalMS       uint32
	syncState        v1.SyncState
	width            int
	height           int
	tableHeight      int
	tableWidth       int
	detailHeight     int
	detailWidth      int
	detailOffset     int
	cpuMissing       int
	order            SortOrder
	active           bool
	loading          bool
	committed        bool
	continuous       bool
	profileControl   bool
	profileDetail    bool
	profileInventory bool
	nativeControl    bool
	searching        bool
	detailsOpen      bool
	actionPending    bool
	diagnostics      bool
}

// New creates a pane without opening a subscription or collecting process detail.
func New(theme *ui.Theme) *Model {
	search := textinput.New()
	search.Prompt, search.Placeholder, search.CharLimit = "/ ", "name, PID, user ID, or state", maxSearchRunes
	search.SetStyles(textinput.Styles{})
	confirmation := textinput.New()
	confirmation.Prompt, confirmation.CharLimit = "> ", maxSearchRunes
	confirmation.SetStyles(textinput.Styles{})
	model := &Model{
		theme: theme, forest: BuildForest(nil), rowIndex: make(map[string]int),
		search: search, confirmInput: confirmation,
		table:       newProcessTable(processColumns),
		watchStatus: "Not connected", controlReason: noActiveSession,
	}
	model.rows.collapsed = make(map[string]bool)
	model.rows.columns = processColumns
	return model
}

// Init does no work; Bind owns activation and session cancellation.
func (model *Model) Init() tea.Cmd { return nil }

// Bind takes an immutable session snapshot and starts only this active pane's work.
func (model *Model) Bind(selected *session.Session) tea.Cmd {
	previousEpoch := model.sessionEpoch
	dispose := model.Close()
	if selected == nil {
		model.watchStatus = "Not connected"
		model.controlReason = noActiveSession
		model.broker, model.sessionContext, model.sessionEpoch = nil, nil, 0
		model.resetData()
		return dispose
	}
	model.broker, model.sessionContext, model.sessionEpoch = selected.Client(), selected.Context(), selected.Epoch()
	model.profileControl = selected.Server() != nil && selected.Server().ProcessControl
	model.profileDetail = selected.Server() != nil && selected.Server().ProcessDetail
	model.profileInventory = selected.Server() != nil && selected.Server().ProcessInventory
	if previousEpoch != model.sessionEpoch {
		model.resetData()
	}
	return tea.Batch(dispose, model.startView())
}

// Close cancels immediately. Its returned command disposes only captured resources.
func (model *Model) Close() tea.Cmd {
	stamp, subscription := model.watchStamp, model.subscription
	model.active = false
	model.viewEpoch++
	if model.cancelView != nil {
		model.cancelView()
	}
	model.cancelView, model.viewContext, model.subscription = nil, nil, nil
	model.clearDetail()
	model.cancelSignal()
	model.searching = false
	model.search.Blur()
	model.clearConfirmation()
	model.continuous = false
	if model.committed {
		model.watchStatus = "Inactive"
	}
	return disposeSubscription(subscription, stamp)
}

// Resize bounds all terminal-derived allocations before rendering.
func (model *Model) Resize(width, height int) {
	model.width, model.height = min(max(0, width), maxPaneWidth), min(max(0, height), maxPaneHeight)
	model.search.SetWidth(max(1, model.width-inputPromptWidth))
	model.confirmInput.SetWidth(max(1, model.width-inputPromptWidth-panelBorderCells))
	model.layout()
}

// CapturesInput prevents global navigation from consuming search or confirmation text.
func (model *Model) CapturesInput() bool {
	return model.active && (model.searching || model.confirmation != nil || model.cgroup.editing)
}

// Update handles only private asynchronous messages or active-pane input.
func (model *Model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	switch event := message.(type) {
	case watchOpenedMsg:
		command := model.watchOpened(&event)
		return model, command
	case watchBatchMsg:
		command := model.watchBatch(&event)
		return model, command
	case capabilitiesMsg:
		model.applyCapabilities(&event)
		return model, nil
	case detailMsg:
		model.applyDetail(&event)
		return model, nil
	case inventoryMsg:
		model.applyInventory(&event)
		return model, nil
	case signalMsg:
		model.applySignal(&event)
		return model, nil
	case clockMsg:
		if model.valid(event.stamp) {
			return model, clockCommand(model.viewContext, event.stamp)
		}
		return model, nil
	case inputMsg:
		if model.valid(event.stamp) && event.stamp == model.inputStamp {
			command := model.updateInput(event.message)
			return model, command
		}
		return model, nil
	case disposedMsg:
		if event.err != nil && model.valid(event.stamp) {
			model.notice = "Watch disposal failed: " + errorText(event.err)
		}
		return model, nil
	default:
		if !model.active {
			return model, nil
		}
		command := model.input(message)
		return model, command
	}
}

func (model *Model) startView() tea.Cmd {
	if model.broker == nil || model.sessionContext == nil {
		model.watchStatus = "No broker connection"
		return nil
	}
	model.viewContext, model.cancelView = context.WithCancel(model.sessionContext)
	model.active, model.loading, model.continuous, model.nativeControl = true, true, false, false
	model.controlReason = "checking broker process-control capability"
	model.watchStatus = "Connecting…"
	model.notice = ""
	model.sdkView = &client.View{}
	model.watchStamp, model.capsStamp = model.nextStamp(), model.nextStamp()
	model.layout()
	var capabilityWork tea.Cmd
	if model.profileControl {
		capabilityWork = capabilitiesCommand(model.viewContext, model.broker, model.capsStamp)
	}
	return tea.Batch(
		openWatchCommand(model.viewContext, model.broker, model.watchStamp, model.cgroup.subtree),
		capabilityWork,
		clockCommand(model.viewContext, model.watchStamp),
	)
}

func (model *Model) resetData() {
	model.forest = BuildForest(nil)
	model.rows.items = nil
	clear(model.rows.collapsed)
	clear(model.rowIndex)
	model.table.Sync(&model.rows)
	model.search.Reset()
	model.filterAnchor, model.notice, model.actionStatus = "", "", ""
	model.metadata, model.sequence, model.lost = nil, 0, 0
	model.syncState, model.intervalMS = 0, 0
	model.lastReceived = time.Time{}
	model.committed, model.detailsOpen = false, false
	model.diagnostics = false
	model.history = resourceHistory{}
	model.sourceGeneration = ""
	model.cpuMissing = 0
}

func (model *Model) nextStamp() messageStamp {
	model.requestID++
	return messageStamp{
		pane: pane.Processes, session: model.sessionEpoch, view: model.viewEpoch, request: model.requestID,
	}
}

func (model *Model) valid(stamp messageStamp) bool {
	return model.active && stamp.pane == pane.Processes && stamp.session == model.sessionEpoch &&
		stamp.view == model.viewEpoch
}

func (model *Model) refresh() tea.Cmd {
	dispose := model.Close()
	return tea.Batch(dispose, model.startView())
}

func (model *Model) layout() {
	contentHeight := max(0, model.height-paneStatusLines)
	model.tableWidth, model.tableHeight = model.width, max(0, contentHeight-panelBorderCells)
	model.detailWidth, model.detailHeight = 0, 0
	switch {
	case model.confirmation != nil || model.diagnostics || model.detailsOpen && !model.wideLayout():
		model.tableWidth, model.tableHeight = 0, 0
		model.detailWidth, model.detailHeight = model.width, max(0, contentHeight-panelBorderCells)
	case model.wideLayout():
		model.detailWidth = max(minInspector, model.width*inspectorPercent/percentDivisor)
		model.tableWidth = model.width - model.detailWidth
		model.detailHeight = max(0, contentHeight-panelBorderCells)
	}
	width := max(0, model.tableWidth-panelBorderCells)
	columns := processColumns
	if width < compactTableWidth {
		columns = compactColumns
	}
	if width < narrowTableWidth {
		columns = narrowColumns
	}
	index := model.table.Index()
	if model.rows.columns != columns {
		model.rows.columns = columns
		model.table = newProcessTable(columns)
	}
	model.table.Resize(width, model.tableHeight)
	model.table.SetIndex(index, &model.rows)
}

func (model *Model) wideLayout() bool {
	return model.width >= widePaneWidth && model.height >= 12
}

func (model *Model) installForest(records []*v1.Record) {
	old, selected := model.forest, model.table.Selected()
	model.forest = BuildForest(records)
	model.cpuMissing = missingCPU(records)
	preferred := selected
	if _, exists := model.forest.byKey[selected]; selected != "" && !exists {
		for preferred != "" {
			preferred = old.parentKey(preferred)
			if _, alive := model.forest.byKey[preferred]; alive {
				break
			}
		}
		model.notice = "Selected lifetime expired"
	}
	for key := range model.rows.collapsed {
		if _, exists := model.forest.byKey[key]; !exists {
			delete(model.rows.collapsed, key)
		}
	}
	model.projectRows(preferred)
	model.selectionChanged(selected)
	if model.confirmation != nil {
		if _, exists := model.forest.byKey[model.confirmation.key]; !exists {
			model.clearConfirmation()
			model.actionStatus = "Signal cancelled: target lifetime left the committed view"
		}
	}
}

func (model *Model) projectRows(preferred string) {
	query := strings.TrimSpace(model.search.Value())
	model.rows.items = model.forest.Rows(query, model.rows.collapsed, model.order)
	model.rows.filtered = query != ""
	clear(model.rowIndex)
	for index := range model.rows.items {
		model.rowIndex[model.rows.items[index].Key] = index
	}
	model.table.Sync(&model.rows)
	for key := preferred; key != ""; key = model.forest.parentKey(key) {
		if index, exists := model.rowIndex[key]; exists {
			model.table.SetIndex(index, &model.rows)
			return
		}
	}
	if preferred == "" {
		model.table.SetIndex(0, &model.rows)
	}
}

func (model *Model) selectedRow() *TreeRow {
	if model.rows.Len() == 0 {
		return nil
	}
	return &model.rows.items[model.table.Index()]
}

func (model *Model) selectionChanged(previous string) {
	if previous != model.table.Selected() {
		model.clearDetail()
		model.detailStatus = "Not loaded"
		model.observeSelectedResources()
	}
}
