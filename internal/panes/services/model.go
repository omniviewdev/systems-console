// Package services presents sampled native service observations and separately granted systemd control.
// Search covers loaded rows only. Enter inspects; s/x/r/l request start/stop/restart/reload;
// every operation requires a fresh inspection and a separate exact-target confirmation.
package services

import (
	"context"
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
	watchIntervalMS   = 2000
	inspectionTimeout = 10 * time.Second
	executionTimeout  = 30 * time.Second
	maxPaneWidth      = 512
	maxPaneHeight     = 200
	minPaneWidth      = 48
	minPaneHeight     = 12
	defaultPaneWidth  = 80
	defaultPaneHeight = 20
	maxSearchRunes    = 256
	searchExtraWidth  = 2
	loadColumnWidth   = 8
	stateColumnWidth  = 9
	subColumnWidth    = 10
	managerScopeWidth = 14
	pidColumnWidth    = 7
	listFrameLines    = 8
	minTableHeight    = 3
	wheelScrollRows   = 3
	keyEscape         = "esc"
	labelUnknown      = "unknown"
)

type (
	sessionEpoch uint64
	viewEpoch    uint64
	watchEpoch   uint64
	requestID    uint64
)

type stamp struct {
	pane    pane.ID
	session sessionEpoch
	view    viewEpoch
}

type serviceSDK interface {
	InstanceID() string
	Watch(context.Context, *v1.Request) (*client.Subscription, error)
	ServiceInspect(context.Context, *v1.ServiceControlInspectRequest) (*v1.ServiceControlInspectResult, error)
	ServiceExecute(context.Context, *v1.ServiceControlExecuteRequest) (*v1.ServiceControlExecuteResult, error)
}

// Model owns one active services subscription and all confirmation authority.
// Observation PIDs never become process-control references.
type Model struct {
	ctx             context.Context
	sdk             serviceSDK
	theme           *ui.Theme
	table           *ui.Table
	cancel          context.CancelFunc
	subscription    *client.Subscription
	watchCancel     context.CancelFunc
	committed       *client.View
	pendingMetadata *v1.Metadata
	metadata        *v1.Metadata
	inspectCancel   context.CancelFunc
	inspection      *v1.ServiceControlInspectResult
	confirm         *confirmation
	execution       *executionReport
	host            string
	status          string
	notice          string
	inspectionKey   string
	search          textinput.Model
	rows            serviceRows
	width           int
	height          int
	session         sessionEpoch
	view            viewEpoch
	watch           watchEpoch
	observed        int64
	sequence        uint64
	lost            uint64
	detailOffset    int
	inspectID       requestID
	executeID       requestID
	syncState       v1.SyncState
	inspectAction   v1.ServiceControlAction
	active          bool
	live            bool
	gap             bool
	details         bool
	inspectPending  bool
	executing       bool
}

var _ pane.Pane = (*Model)(nil)

// New creates a disconnected services pane without starting collection.
func New(theme *ui.Theme) *Model {
	if theme == nil {
		theme = ui.NewTheme(true, true)
	}
	search := textinput.New()
	search.Prompt = "/"
	search.Placeholder = "filter loaded units"
	search.CharLimit = maxSearchRunes
	search.SetStyles(textinput.Styles{})
	model := &Model{
		theme:  theme,
		search: search,
		table: ui.NewTable(
			ui.Column{Title: "Unit", Width: 0},
			ui.Column{Title: "Load", Width: loadColumnWidth},
			ui.Column{Title: "State", Width: stateColumnWidth},
			ui.Column{Title: "Sub", Width: subColumnWidth},
			ui.Column{Title: "Manager/scope", Width: managerScopeWidth},
			ui.Column{Title: "PID", Width: pidColumnWidth},
		),
		status: "No connected host. Choose a host to observe native services.",
	}
	model.Resize(defaultPaneWidth, defaultPaneHeight)
	return model
}

// Init leaves connection ownership with the root model.
func (m *Model) Init() tea.Cmd { return nil }

// Resize bounds every terminal allocation before rendering.
func (m *Model) Resize(width, height int) {
	m.width = min(max(0, width), maxPaneWidth)
	m.height = min(max(0, height), maxPaneHeight)
	m.search.SetWidth(max(1, m.width-searchExtraWidth))
	m.resizeTable()
}

// Bind starts collection only while this pane owns active focus.
func (m *Model) Bind(connection *session.Session) tea.Cmd {
	dispose := m.Close()
	m.rows = serviceRows{}
	m.table.Sync(&m.rows)
	m.search.Reset()
	m.metadata, m.pendingMetadata = nil, nil
	// Keep the last exact-host outcome, especially uncertainty caused by leaving this pane.
	m.observed, m.sequence, m.lost = 0, 0, 0
	m.gap, m.details = false, false
	m.notice = ""
	m.detailOffset = 0
	if connection == nil {
		m.status = "No connected host. Choose a host to observe native services."
		return dispose
	}
	m.session = sessionEpoch(connection.Epoch())
	m.ctx, m.cancel = context.WithCancel(connection.Context())
	m.sdk = connection.Client()
	m.host = hostLabel(connection.Server())
	m.active = true
	return tea.Batch(dispose, m.startWatch("Loading native services…"), ageCmd(m.ctx, m.stamp()))
}

// Close cancels asynchronous work immediately; the returned command releases the stream.
func (m *Model) Close() tea.Cmd {
	m.active = false
	m.view++
	m.session = 0
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	m.invalidateInspection()
	m.search.Blur()
	m.live = false
	m.sdk = nil
	m.status = "Disconnected. Cached observations are not current."
	if m.executing && m.execution != nil {
		m.execution.err = context.Canceled
		m.executing = false
	}
	return m.releaseWatch()
}

// CapturesInput keeps focused details, search, and confirmation ahead of global navigation.
func (m *Model) CapturesInput() bool {
	return m.search.Focused() || m.confirm != nil || m.details
}

func (m *Model) stamp() stamp {
	return stamp{pane: pane.Services, session: m.session, view: m.view}
}

func (m *Model) accepts(value stamp) bool {
	return m.active && value == m.stamp() && m.ctx != nil && m.ctx.Err() == nil
}

// Update serializes all model mutation and rejects abandoned session/view results.
func (m *Model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	switch event := message.(type) {
	case watchOpenedMsg:
		command := m.watchOpened(&event)
		return m, command
	case watchBatchMsg:
		command := m.watchBatch(&event)
		return m, command
	case inspectMsg:
		m.inspected(&event)
		return m, nil
	case executeMsg:
		command := m.executed(&event)
		return m, command
	case ageMsg:
		if m.accepts(event.stamp) {
			return m, ageCmd(m.ctx, event.stamp)
		}
		return m, nil
	case tea.WindowSizeMsg:
		m.Resize(event.Width, event.Height)
		return m, nil
	}
	if m.search.Focused() {
		command := m.searchUpdate(message)
		return m, command
	}
	if m.confirm != nil {
		command := m.confirmUpdate(message)
		return m, command
	}
	if key, ok := message.(tea.KeyPressMsg); ok {
		if handled, command := m.keyUpdate(key.String()); handled {
			return m, command
		}
	}
	if m.details {
		m.detailUpdate(message)
		return m, nil
	}
	previous := m.table.Selected()
	if m.table.Update(message, &m.rows) && previous != m.table.Selected() {
		m.invalidateInspection()
		m.notice = ""
	}
	return m, nil
}

func (m *Model) keyUpdate(key string) (bool, tea.Cmd) {
	switch key {
	case "/":
		m.invalidateInspection()
		m.details = false
		return true, m.search.Focus()
	case "enter":
		m.details = true
		return true, m.beginInspect(v1.ServiceControlAction_SERVICE_CONTROL_ACTION_UNSPECIFIED)
	case "s", "x", "r", "l":
		return true, m.requestAction(actionForKey(key))
	case "R", "ctrl+r", "f5":
		if m.active {
			return true, m.startWatch("Refreshing native observations; previous rows remain cached…")
		}
		return true, nil
	case keyEscape:
		m.invalidateInspection()
		m.details = false
		m.detailOffset = 0
		m.notice = ""
		m.resizeTable()
		return true, nil
	default:
		return false, nil
	}
}

func (m *Model) searchUpdate(message tea.Msg) tea.Cmd {
	if key, ok := message.(tea.KeyPressMsg); ok && (key.String() == keyEscape || key.String() == "enter") {
		m.search.Blur()
		return nil
	}
	previous := m.search.Value()
	var command tea.Cmd
	m.search, command = m.search.Update(message)
	if previous != m.search.Value() {
		m.rows.filter(m.search.Value())
		m.table.Sync(&m.rows)
		m.invalidateInspection()
	}
	return command
}

func (m *Model) resizeTable() {
	m.table.Resize(m.width, max(minTableHeight, m.height-listFrameLines))
}

type ageMsg struct{ stamp stamp }

func ageCmd(ctx context.Context, current stamp) tea.Cmd {
	return func() tea.Msg {
		timer := time.NewTimer(time.Second)
		defer timer.Stop()
		select {
		case <-ctx.Done():
		case <-timer.C:
		}
		return ageMsg{stamp: current}
	}
}
