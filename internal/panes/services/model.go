// Package services presents native service observations and separately granted control.
// Search covers received rows. Each action requires a fresh exact-unit inspection,
// a pinned manager generation, and a separate confirmation.
// Selected observations and Enter inspections keep list focus; Tab focuses detail scrolling.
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
	stateColumnWidth  = 9
	subColumnWidth    = 10
	scopeColumnWidth  = 15
	pidColumnWidth    = 7
	wheelScrollRows   = 3
	keyEscape         = "esc"
	labelUnknown      = "unknown"
	managerLaunchd    = "launchd"
)

const (
	helpGroupNavigation  = "Navigation"
	helpGroupObservation = "Observation"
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
	Call(context.Context, *v1.Request) (*v1.Batch, error)
	ServiceProcesses(context.Context, *v1.ServiceProcessesRequest) (*v1.ServiceProcessesSnapshot, error)
	ServiceInspect(context.Context, *v1.ServiceControlInspectRequest) (*v1.ServiceControlInspectResult, error)
	ServiceExecute(context.Context, *v1.ServiceControlExecuteRequest) (*v1.ServiceControlExecuteResult, error)
}

// Model owns one active services subscription and all confirmation authority.
// Observation PIDs never become process-control references.
type Model struct {
	ctx              context.Context
	sdk              serviceSDK
	theme            *ui.Theme
	table            *ui.Table
	cancel           context.CancelFunc
	subscription     *client.Subscription
	watchCancel      context.CancelFunc
	committed        *client.View
	pendingMetadata  *v1.Metadata
	metadata         *v1.Metadata
	inspectCancel    context.CancelFunc
	inspection       *v1.ServiceControlInspectResult
	confirm          *confirmation
	execution        *executionReport
	echoAt           time.Time
	echoOK           time.Time
	host             string
	status           string
	notice           string
	observationErr   string
	inspectionKey    string
	search           textinput.Model
	aux              auxState
	rows             serviceRows
	width            int
	height           int
	session          sessionEpoch
	view             viewEpoch
	watch            watchEpoch
	observed         int64
	sequence         uint64
	lost             uint64
	detailOffset     int
	inspectID        requestID
	auxID            requestID
	executeID        requestID
	syncState        v1.SyncState
	inspectAction    v1.ServiceControlAction
	observationCode  v1.Code
	active           bool
	live             bool
	gap              bool
	details          bool
	diagnostics      bool
	inspectPending   bool
	executing        bool
	launchdTable     bool
	unitTable        bool
	unitMode         bool
	echoPending      bool
	serviceProcesses bool // the profile's independent grant for one selected service's membership
}

var _ pane.Pane = (*Model)(nil)

// New creates a disconnected services pane without starting collection.
func New(theme *ui.Theme) *Model {
	if theme == nil {
		theme = ui.NewTheme(true, true)
	}
	search := textinput.New()
	search.Prompt = "/"
	search.Placeholder = "filter received services"
	search.CharLimit = maxSearchRunes
	search.SetStyles(textinput.Styles{})
	model := &Model{
		theme:  theme,
		search: search,
		table:  newServiceTable(false, false),
		status: "No connected host",
	}
	model.Resize(defaultPaneWidth, defaultPaneHeight)
	return model
}

func newServiceTable(launchd, units bool) *ui.Table {
	identity, detail, detailWidth, last := "Service", "Substate", subColumnWidth, "PID"
	if launchd {
		identity, detail, detailWidth = "Label", "Scope", scopeColumnWidth
	}
	if units {
		identity, last = "Unit", "Kind"
	}
	return ui.NewTable(
		ui.Column{Title: identity},
		ui.Column{Title: "State", Width: stateColumnWidth},
		ui.Column{Title: detail, Width: detailWidth},
		ui.Column{Title: last, Width: pidColumnWidth},
	)
}

func (m *Model) syncNativeTable() {
	launchd := m.metadata.GetSource() == sourceDarwinLaunchd
	if launchd == m.launchdTable && m.unitMode == m.unitTable {
		return
	}
	m.launchdTable, m.unitTable = launchd, m.unitMode
	m.table = newServiceTable(launchd, m.unitMode)
	m.resizeTable()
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
	m.syncNativeTable()
	// Keep the last exact-host outcome, especially uncertainty caused by leaving this pane.
	m.observed, m.sequence, m.lost = 0, 0, 0
	m.unitMode = false
	m.invalidateAux()
	m.gap, m.details, m.diagnostics = false, false, false
	m.notice, m.observationErr = "", ""
	m.observationCode = v1.Code_OK
	m.detailOffset = 0
	if connection == nil {
		m.status = "No connected host"
		return dispose
	}
	m.session = sessionEpoch(connection.Epoch())
	m.ctx, m.cancel = context.WithCancel(connection.Context())
	m.sdk = connection.Client()
	m.serviceProcesses = connection.Server() != nil && connection.Server().ServiceProcesses
	m.host = hostLabel(connection.Server())
	m.active = true
	return tea.Batch(dispose, m.startWatch("Loading services…"), ageCmd(m.ctx, m.stamp()))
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
	m.status = "Disconnected"
	if m.executing && m.execution != nil {
		m.execution.err = context.Canceled
		m.executing = false
	}
	return m.releaseWatch()
}

// CapturesInput reserves text entry and confirmation; inspection never traps global navigation or help.
func (m *Model) CapturesInput() bool {
	return m.search.Focused() || m.confirm != nil
}

// Help returns local bindings for the root's on-demand help overlay.
func (m *Model) Help() []pane.HelpBinding {
	bindings := []pane.HelpBinding{
		{Keys: "↑/↓ · j/k", Action: "Select service; scroll focused details", Group: helpGroupNavigation},
		{Keys: "PgUp/PgDn", Action: "Page list or focused details", Group: helpGroupNavigation},
		{Keys: "Tab", Action: "Focus details; return from details or diagnostics", Group: helpGroupNavigation},
		{Keys: "Esc", Action: "Return to list; cancel search or confirmation", Group: helpGroupNavigation},
		{Keys: "/", Action: "Filter received services", Group: helpGroupObservation},
		{Keys: "R", Action: "Refresh observations", Group: helpGroupObservation},
		{Keys: "d", Action: "Toggle diagnostics; Esc/Tab returns to list", Group: helpGroupObservation},
		{Keys: "u", Action: "Switch between services and systemd units/timers (Linux)", Group: helpGroupObservation},
		{
			Keys:   "p",
			Action: "Process membership of the selected service; needs service_processes",
			Group:  helpGroupObservation,
		},
	}
	if row := m.selected(); m.metadata.GetSource() == sourceDarwinLaunchd ||
		(row != nil && row.native.GetManager() == managerLaunchd) {
		return append(bindings, pane.HelpBinding{
			Keys: "Enter", Action: "Observe selected label and scope (read-only)", Group: helpGroupObservation,
		})
	}
	return append(bindings,
		pane.HelpBinding{Keys: "Enter", Action: "Inspect exact service; keep list focus", Group: helpGroupObservation},
		pane.HelpBinding{Keys: "s/x/r/l", Action: "Start/stop/restart/reload; granted actions only", Group: "Control"},
		pane.HelpBinding{Keys: "y / n", Action: "Submit once / cancel confirmation", Group: "Control"},
	)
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
		command := m.inspected(&event)
		return m, command
	case unitDetailMsg:
		m.unitDetailArrived(&event)
		return m, nil
	case processesMsg:
		m.processesArrived(&event)
		return m, nil
	case executeMsg:
		command := m.executed(&event)
		return m, command
	case ageMsg:
		if m.accepts(event.stamp) {
			return m, tea.Batch(ageCmd(m.ctx, event.stamp), m.echoCommand())
		}
		return m, nil
	case echoMsg:
		m.echoed(&event)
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
	if m.details || m.diagnostics {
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
		m.diagnostics = false
		return true, m.search.Focus()
	case "tab":
		m.details, m.diagnostics = !m.details && !m.diagnostics, false
		m.detailOffset = 0
		return true, nil
	case "d":
		m.diagnostics = !m.diagnostics
		m.details = false
		m.detailOffset = 0
		return true, nil
	case "enter":
		m.details, m.diagnostics = false, false
		m.detailOffset = 0
		return true, m.beginInspect(v1.ServiceControlAction_SERVICE_CONTROL_ACTION_UNSPECIFIED)
	case "s", "x", "r", "l":
		m.diagnostics = false
		return true, m.requestAction(actionForKey(key))
	case "u":
		return true, m.toggleUnits()
	case "p":
		return true, m.requestProcesses()
	case "R", "ctrl+r", "f5":
		if m.active {
			return true, m.startWatch("Refreshing services…")
		}
		return true, nil
	case keyEscape:
		m.invalidateInspection()
		m.details = false
		m.diagnostics = false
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
	layout := m.layout()
	m.table.Resize(max(0, layout.listWidth-frameBorderSize), max(0, layout.listHeight-frameBorderSize))
	m.table.SetIndex(m.table.Index(), &m.rows)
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
