package files

import (
	"context"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"

	"github.com/omniviewdev/systems-console/internal/pane"
	"github.com/omniviewdev/systems-console/internal/session"
	"github.com/omniviewdev/systems-console/internal/ui"
)

// Model owns one active directory view and one selected-file preview.
// SDK commands capture immutable inputs; Update alone changes presentation state.
type Model struct {
	api                  filesystemAPI
	observationSource    observationSource
	observation          *observationOwner
	observationTarget    *location
	refresh              observationRefresh
	reconciliationSource reconciliationSource
	reconciliation       *reconciliationOwner
	sessionCtx           context.Context
	viewCtx              context.Context
	selectCtx            context.Context
	cleanupErr           error
	metadataErr          error
	previewErr           error
	theme                *ui.Theme
	work                 *rpcGate
	viewCancel           context.CancelFunc
	selectCancel         context.CancelFunc
	readCancel           context.CancelFunc
	table                *ui.Table
	owner                *cursorOwner
	target               *location
	metadata             *v1.FilesystemEntry
	preview              *client.FilesystemPreviewContent
	readOwner            *client.FilesystemPreview
	status               string
	filter               string
	filterBefore         string
	metadataKey          string
	history              []historyEntry
	roots                rootRows
	restore              anchor
	rows                 directoryRows
	reconciliationEpoch  uint64
	liveEpoch            uint64
	liveEntryLimit       uint32
	liveStateLimit       uint32
	liveAdded            int
	liveUpdated          int
	liveRemoved          int
	sessionEpoch         uint64
	viewEpoch            uint64
	observationEpoch     uint64
	request              uint64
	rootsID              uint64
	listID               uint64
	metadataID           uint64
	readID               uint64
	width                int
	height               int
	historyIndex         int
	pageNumber           uint64
	observed             uint64
	indexTotal           int
	indexBytes           int
	previewLine          int
	pageLimit            uint32
	readBound            uint32
	observationLimit     uint32
	observationPathLimit uint32
	active               bool
	picker               bool
	loading              bool
	eof                  bool
	restart              bool
	editingFilter        bool
	metadataBusy         bool
	openAfterStat        bool
	previewBusy          bool
	previewHex           bool
	previewMode          bool
	showDetails          bool
	nativeOrder          bool
	observationReady     bool
	observationStopped   bool
	knownChanged         bool
	selectionStale       bool
	live                 bool
	liveReady            bool
	liveStopped          bool
	liveLimited          bool
	cachedDirectory      bool
}

// New creates an unbound pane. Root owns the theme pointer and terminal frame.
func New(theme *ui.Theme) *Model {
	return &Model{
		theme: theme, picker: true, historyIndex: -1,
		pageLimit: pageEntries, readBound: previewBytes,
		work:  newRPCGate(),
		table: rootTable(), status: "Connect to browse files",
	}
}

// Init waits for an explicit session binding; it creates no implicit root grant.
func (model *Model) Init() tea.Cmd { return nil }

// Resize bounds terminal-derived allocations before the table renders anything.
func (model *Model) Resize(width, height int) {
	width, height = min(max(0, width), maxPaneWidth), min(max(0, height), maxPaneHeight)
	if width != model.width {
		model.previewLine = 0
	}
	model.width, model.height = width, height
	model.layout()
}

// Bind starts only active-pane work. A same-session return restarts at page one;
// history retains only native targets and selection anchors, never live cursors.
func (model *Model) Bind(bound *session.Session) tea.Cmd {
	previousEpoch := model.sessionEpoch
	cleanup := model.Close()
	if bound == nil {
		model.api, model.sessionCtx = nil, nil
		model.observationSource = nil
		model.reconciliationSource = nil
		model.liveEntryLimit, model.liveStateLimit = 0, 0
		model.observationLimit, model.observationPathLimit = 0, 0
		model.sessionEpoch = 0
		model.roots = rootRows{}
		model.history, model.target = nil, nil
		model.historyIndex = -1
		model.status = "Connect to browse files"
		return cleanup
	}
	model.api, model.sessionCtx = bound.Client(), bound.Context()
	model.observationSource = sdkObservationSource{client: bound.Client()}
	model.reconciliationSource = sdkReconciliationSource{client: bound.Client()}
	model.sessionEpoch, model.active = bound.Epoch(), true
	model.cleanupErr = nil
	if previousEpoch == model.sessionEpoch && model.target != nil && !model.picker {
		start := model.startDirectory("Resuming directory")
		return sequence(cleanup, start)
	}
	if previousEpoch != model.sessionEpoch {
		model.history, model.target = nil, nil
		model.historyIndex = -1
		model.roots = rootRows{}
	}
	return sequence(cleanup, model.showRoots(len(model.roots.roots) == 0))
}

// Close abandons view and selection work immediately. Admitted SDK work drains
// before releasing its latest cursor or bytes, using the original session context.
func (model *Model) Close() tea.Cmd {
	model.saveSelection()
	model.active = false
	cleanup := sequence(model.resetReconciliation(), sequence(model.resetObservation(), model.stopView()))
	model.rows = directoryRows{}
	model.cachedDirectory = false
	model.loading = false
	model.editingFilter = false
	model.status = "Inactive"
	model.table.Sync(model.currentRows())
	return cleanup
}

// CapturesInput reserves global navigation keys only while entering a local filter.
func (model *Model) CapturesInput() bool { return model.editingFilter }

// Update handles only this pane's private asynchronous message types.
func (model *Model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	var command tea.Cmd
	switch event := message.(type) {
	case rootsMsg:
		model.acceptRoots(&event)
	case pageMsg:
		command = model.acceptPage(&event)
	case metadataMsg:
		command = model.acceptMetadata(&event)
	case previewMsg:
		model.acceptPreview(&event)
	case observationMsg:
		command = model.acceptObservation(&event)
	case reconciliationMsg:
		command = model.acceptReconciliation(&event)
	case cleanupMsg:
		if model.active && event.session == model.sessionEpoch && event.err != nil {
			model.cleanupErr = event.err
		}
	case tea.KeyPressMsg:
		if model.active {
			command = model.key(event)
		}
	case tea.MouseWheelMsg:
		if model.active && !model.editingFilter {
			command = model.move(event)
		}
	}
	return model, command
}

func (model *Model) nextEpoch() epoch {
	model.request++
	stamp := epoch{session: model.sessionEpoch, view: model.viewEpoch, request: model.request}
	if model.live {
		stamp.source, stamp.directory = model.reconciliationEpoch, model.liveEpoch
	}
	return stamp
}

func (model *Model) valid(stamp epoch, request uint64) bool {
	return model.active && stamp.session == model.sessionEpoch && stamp.view == model.viewEpoch &&
		stamp.request == request
}

func (model *Model) beginView() {
	model.viewEpoch++
	model.viewCtx, model.viewCancel = context.WithCancel(model.sessionCtx)
}

func (model *Model) stopView() tea.Cmd {
	model.viewEpoch++
	model.refresh = observationRefresh{}
	if model.viewCancel != nil {
		model.viewCancel()
		model.viewCancel = nil
	}
	model.clearSelection()
	if model.owner == nil {
		return nil
	}
	owner := model.owner
	model.owner = nil
	return owner.shutdown(model.sessionEpoch)
}

func (model *Model) currentRows() ui.Rows {
	if model.picker {
		return &model.roots
	}
	return &model.rows
}

func rootTable() *ui.Table {
	return ui.NewTable(ui.Column{Title: "Root"},
		ui.Column{Title: "Access", Width: rootAccessColumnWidth},
		ui.Column{Title: "Read", Width: rootReadColumnWidth})
}

func fileTable() *ui.Table {
	return ui.NewTable(ui.Column{Title: "Name"},
		ui.Column{Title: "Type", Width: entryTypeColumnWidth},
		ui.Column{Title: "Size", Width: entrySizeColumnWidth})
}

func sequence(first, second tea.Cmd) tea.Cmd {
	if first == nil {
		return second
	}
	if second == nil {
		return first
	}
	return tea.Sequence(first, second)
}

var _ pane.Pane = (*Model)(nil)
