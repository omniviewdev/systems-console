// Package observations presents the broker's native read-only host, network,
// identity, capability, and diagnostic domains. It never runs remote commands.
package observations

import (
	"context"
	"errors"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"

	"github.com/omniviewdev/systems-console/internal/pane"
	"github.com/omniviewdev/systems-console/internal/session"
	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	maxWidth             = 512
	maxHeight            = 200
	minWidth             = 44
	minHeight            = 12
	maxQueryBytes        = 256
	frameLines           = 7
	detailLines          = 7
	detailHeightDivisor  = 2
	defaultIntervalMS    = 2000
	capabilityIntervalMS = 10000
	historyLimit         = 128
)

const (
	probeHostMetrics       = "host.metrics"
	probeHostFilesystems   = "host.filesystems"
	probeHostDisks         = "host.disks"
	probeNetworkInterfaces = "network.interfaces"
	probeNetworkRoutes     = "network.routes"
	probeNetworkNeighbors  = "network.neighbors"
	probeNetworkSockets    = "network.sockets"
	probeIdentityUsers     = "identity.users"
	probeIdentityGroups    = "identity.groups"
	probeIdentityCurrent   = "identity.current"
	probeCapabilities      = "capabilities"
	probeDiagnostics       = "diagnostics"
)

type subview struct {
	name  string
	probe string
	mode  rowMode
}

// Model owns exactly one destination and, while bound, one active subview.
// New's destination argument is deliberate: these five panes share lifecycle,
// bounded typed tables, and read-only navigation, not a generic plugin registry.
type Model struct {
	theme          *ui.Theme
	session        *session.Session
	cancel         context.CancelFunc
	stream         *client.Subscription
	view           *boundedView
	table          *ui.Table
	owner          *messageOwner
	metadata       *v1.Batch
	previousHost   *v1.Host
	cpuRates       map[uint32]float64
	status         string
	query          string
	schemaProbe    string
	lossInstance   string
	lossGeneration string
	historyToken   client.ResumeToken
	rows           observationRows
	history        []*v1.Batch
	views          []subview
	epoch          uint64
	sessionEpoch   uint64
	lost           uint64
	lossSequence   uint64
	resyncs        uint64
	width          int
	height         int
	active         int
	detailOffset   int
	historyBytes   int
	destination    pane.ID
	bound          bool
	searching      bool
	details        bool
	loading        bool
	resyncing      bool
}

// A nonzero-size, per-model token also distinguishes concurrent models of the
// same destination. Destination and both epochs remain explicit on every result.
type messageOwner struct{ destination pane.ID }

type messageStamp struct {
	owner       *messageOwner
	destination pane.ID
	session     uint64
	view        uint64
}

type openedMsg struct {
	err    error
	stream *client.Subscription
	stamp  messageStamp
}

type receivedMsg struct {
	err   error
	batch *v1.Batch
	stamp messageStamp
}

type disposedMsg struct {
	err   error
	stamp messageStamp
}

// New creates one of Overview, Network, Identity, Capabilities, or Diagnostics.
// Other destination IDs produce an explicit unsupported state without a probe.
func New(theme *ui.Theme, destination pane.ID) *Model {
	if theme == nil {
		theme = ui.NewTheme(true, true)
	}
	model := &Model{
		theme:       theme,
		destination: destination,
		owner:       &messageOwner{destination: destination},
		views:       destinationViews(destination),
		schemaProbe: probeHostMetrics,
		status:      "Not connected",
	}
	model.resetTable()
	return model
}

func destinationViews(destination pane.ID) []subview {
	switch destination {
	case pane.Overview:
		return []subview{
			{name: "Metrics", probe: probeHostMetrics, mode: hostRows},
			{name: "CPUs", probe: probeHostMetrics, mode: cpuRows},
			{name: "Mounts", probe: probeHostFilesystems, mode: mountRows},
			{name: "Disks", probe: probeHostDisks, mode: diskRows},
		}
	case pane.Network:
		return []subview{
			{name: "Interfaces", probe: probeNetworkInterfaces, mode: interfaceRows},
			{name: "Routes", probe: probeNetworkRoutes, mode: routeRows},
			{name: "Neighbors", probe: probeNetworkNeighbors, mode: neighborRows},
			{name: "Sockets", probe: probeNetworkSockets, mode: socketRows},
		}
	case pane.Identity:
		return []subview{
			{name: "Users", probe: probeIdentityUsers, mode: identityRows},
			{name: "Groups", probe: probeIdentityGroups, mode: identityRows},
			{name: "Effective context", probe: probeIdentityCurrent, mode: identityRows},
		}
	case pane.Capabilities:
		return []subview{
			{name: "Probes", probe: probeCapabilities, mode: capabilityRows},
			{name: "Fields", probe: probeCapabilities, mode: schemaRows},
			{name: "Runtime", probe: probeCapabilities, mode: metadataRows},
		}
	case pane.Diagnostics:
		return []subview{
			{name: "Health", probe: probeDiagnostics, mode: diagnosticRows},
			{name: "History", probe: probeDiagnostics, mode: historyRows},
			{name: "Trace access", probe: probeCapabilities, mode: traceAccessRows},
		}
	case pane.Processes, pane.Files, pane.Services, pane.Packages, pane.Count:
		return nil
	}
	return nil
}

// Init leaves connection and active-subview ownership to Bind.
func (model *Model) Init() tea.Cmd { return nil }

// Resize constrains every allocation, including terminals reporting huge sizes.
func (model *Model) Resize(width, height int) {
	model.width = min(max(0, width), maxWidth)
	model.height = min(max(0, height), maxHeight)
	tableHeight := model.height - frameLines
	if model.details {
		tableHeight -= min(detailLines, max(0, tableHeight/detailHeightDivisor))
	}
	model.table.Resize(model.width, max(0, tableHeight))
}

// Bind starts only the active subview using the session's immutable context.
func (model *Model) Bind(connection *session.Session) tea.Cmd {
	dispose := model.stop()
	model.session = connection
	model.bound = connection != nil
	if connection == nil {
		model.clearView()
		model.status = "Not connected"
		return dispose
	}
	if model.sessionEpoch != connection.Epoch() {
		model.resyncs = 0
	}
	model.query, model.searching = "", false
	model.sessionEpoch = connection.Epoch()
	if model.historyToken.InstanceID != connection.Client().InstanceID() {
		model.historyToken = client.ResumeToken{}
	}
	return tea.Batch(dispose, model.start(false))
}

// Close cancels immediately; the returned command releases the transport stream.
// No remote account, socket, or trace records remain retained while inactive.
func (model *Model) Close() tea.Cmd {
	dispose := model.stop()
	model.bound = false
	model.session = nil
	model.clearView()
	model.status = "Inactive; subscription closed"
	return dispose
}

func (model *Model) clearView() {
	model.metadata = nil
	model.previousHost = nil
	model.cpuRates = nil
	model.view = nil
	model.history = nil
	model.historyBytes = 0
	model.rows = observationRows{}
	model.table.Sync(&model.rows)
	model.query = ""
	model.searching = false
	model.loading = false
	model.resyncing = false
	model.resetLoss()
}

// CapturesInput prevents global shortcuts from stealing loaded-row search input.
func (model *Model) CapturesInput() bool { return model.searching }

// Update handles private epoch-qualified results before active keyboard input.
func (model *Model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	switch event := message.(type) {
	case openedMsg:
		if !model.owns(event.stamp) {
			return model, nil
		}
		command := model.acceptOpen(event)
		return model, command
	case receivedMsg:
		if !model.owns(event.stamp) {
			return model, nil
		}
		command := model.acceptBatch(event)
		return model, command
	case disposedMsg:
		if !model.owns(event.stamp) {
			return model, nil
		}
		if model.accepts(event.stamp) && event.err != nil {
			model.status = "Subscription close: " + operationError(event.err)
		}
		return model, nil
	case tea.KeyPressMsg:
		command := model.key(event)
		return model, command
	case tea.PasteMsg:
		if model.searching && len(model.query)+len(event.Content) <= maxQueryBytes {
			model.query += event.Content
			model.filter()
		}
	case tea.MouseWheelMsg:
		if model.bound {
			model.table.Update(event, &model.rows)
		}
	}
	return model, nil
}

func (model *Model) key(event tea.KeyPressMsg) tea.Cmd {
	if model.searching {
		model.searchKey(event)
		return nil
	}
	switch event.String() {
	case "/":
		model.searching = true
	case "tab":
		return model.changeSubview(1)
	case "shift+tab":
		return model.changeSubview(-1)
	case "r", "ctrl+r":
		if model.bound {
			model.resyncing = false
			return model.start(true)
		}
	case "enter":
		model.details = !model.details
		model.detailOffset = 0
		model.Resize(model.width, model.height)
	case "esc":
		model.query = ""
		model.filter()
	case "[":
		model.detailOffset = max(0, model.detailOffset-1)
	case "]":
		model.detailOffset = min(maxSelectedDetailLines, model.detailOffset+1)
	default:
		model.table.Update(event, &model.rows)
		model.detailOffset = 0
	}
	return nil
}

func (model *Model) searchKey(event tea.KeyPressMsg) {
	switch event.String() {
	case "enter":
		model.searching = false
	case "esc":
		model.searching = false
		model.query = ""
	case "backspace", "ctrl+h":
		if model.query != "" {
			_, size := utf8.DecodeLastRuneInString(model.query)
			model.query = model.query[:len(model.query)-size]
		}
	case "ctrl+u":
		model.query = ""
	default:
		text := event.Key().Text
		if text != "" && len(model.query)+len(text) <= maxQueryBytes {
			model.query += text
		}
	}
	model.filter()
}

func (model *Model) changeSubview(direction int) tea.Cmd {
	if len(model.views) == 0 {
		return nil
	}
	if model.current().mode == capabilityRows {
		if row := model.selected(); row != nil && row.record.GetCapability() != nil {
			model.schemaProbe = row.record.GetCapability().GetDescriptor_().GetId()
		}
	}
	model.active = (model.active + direction + len(model.views)) % len(model.views)
	model.query = ""
	model.detailOffset = 0
	model.resetTable()
	return model.start(false)
}

func (model *Model) current() subview {
	if len(model.views) == 0 {
		return subview{name: "Unsupported destination"}
	}
	return model.views[model.active]
}

func (model *Model) resetTable() {
	model.table = ui.NewTable(columns(model.current().mode)...)
	model.Resize(model.width, model.height)
}

func (model *Model) stamp() messageStamp {
	return messageStamp{
		owner: model.owner, destination: model.owner.destination,
		session: model.sessionEpoch, view: model.epoch,
	}
}

// Ownership is routed before freshness: only the originating model may dispose
// an abandoned open. Root broadcasts this package's results to all five panes.
func (model *Model) owns(stamp messageStamp) bool {
	return stamp.owner == model.owner && stamp.destination == model.destination
}

func (model *Model) accepts(stamp messageStamp) bool {
	return model.bound && model.owns(stamp) &&
		stamp.session == model.sessionEpoch && stamp.view == model.epoch
}

func (model *Model) stop() tea.Cmd {
	stamp := model.stamp()
	model.epoch++
	if model.cancel != nil {
		model.cancel()
		model.cancel = nil
	}
	stream := model.stream
	model.stream = nil
	model.view = nil
	if stream == nil {
		return nil
	}
	return closeStream(stream, stamp)
}

func closeStream(stream *client.Subscription, stamp messageStamp) tea.Cmd {
	return func() tea.Msg { return disposedMsg{stamp: stamp, err: stream.Close()} }
}

func operationError(err error) string {
	if status, ok := errors.AsType[*client.Error](err); ok {
		return status.Code.String() + ": " + ui.Safe(status.Message)
	}
	return ui.Safe(err.Error())
}

func (model *Model) acceptOpen(message openedMsg) tea.Cmd {
	if !model.accepts(message.stamp) {
		if message.stream != nil {
			return closeStream(message.stream, message.stamp)
		}
		return nil
	}
	if message.err != nil {
		model.loading = false
		model.status = "Unavailable: " + operationError(message.err)
		return model.stop()
	}
	model.stream = message.stream
	return receive(model.cancelContext(), model.stream, model.stamp())
}

// The session context is not enough: switching tabs must also interrupt Recv.
// start stores the exact derived context inside view for subsequent receive calls.
func (model *Model) cancelContext() context.Context { return model.view.ctx }

func (model *Model) acceptBatch(message receivedMsg) tea.Cmd {
	if !model.accepts(message.stamp) {
		return nil
	}
	if message.err != nil {
		model.loading = false
		if errors.Is(message.err, io.EOF) && model.current().mode == historyRows {
			model.status = "History response ended; " + strconv.Itoa(
				len(model.history),
			) + " point-in-time native batches"
			if len(model.history) == historyLimit {
				model.status = "History capped at 128 native batches; later retained batches not loaded"
			}
		} else {
			model.status = "Unavailable; retained data stale: " + operationError(message.err)
		}
		return model.stop()
	}
	if model.current().mode == historyRows {
		return model.acceptHistory(message.batch)
	}
	if err := model.view.apply(message.batch); err != nil {
		model.observeLoss(message.batch)
		model.loading = false
		if errors.Is(err, client.ErrResync) {
			if model.resyncing {
				model.status = "Fresh baseline also requires resync; stopped. Press r to refresh explicitly."
				return model.stop()
			}
			model.resyncing = true
			model.resyncs++
			model.status = "Continuity lost; obtaining fresh committed snapshot"
			return model.start(true)
		}
		model.status = "Console retention limit; data stale: " + err.Error()
		return model.stop()
	}
	if committedKind(message.batch.GetKind()) {
		model.install(message.batch)
	}
	return receive(model.cancelContext(), model.stream, model.stamp())
}

func committedKind(kind v1.EventKind) bool {
	return kind == v1.EventKind_SNAPSHOT_END || kind == v1.EventKind_CREATE ||
		kind == v1.EventKind_UPDATE || kind == v1.EventKind_DELETE || kind == v1.EventKind_PROGRESS
}

// View returns content only. Root owns the alternate screen, frame, and theme.
func (model *Model) View() tea.View {
	if model.width < minWidth || model.height < minHeight {
		return tea.NewView(model.theme.Warning.Render(ui.Clip(
			"Observations need at least 44 columns × 12 rows", model.width)))
	}
	lines := []string{
		model.theme.Heading.Render(ui.Clip(model.tabs(), model.width)),
		model.theme.Dim.Render(ui.Clip(model.statusLine(), model.width)),
		model.theme.Dim.Render(ui.Clip(model.coverageLine(), model.width)),
	}
	if model.current().mode == traceAccessRows {
		lines = append(lines, model.theme.Warning.Render(ui.Clip(
			"Not collecting: profiles have no explicit tracing grant. Capability alone is not consent.", model.width)))
	} else {
		lines = append(lines, model.theme.Dim.Render(ui.Clip(model.searchLine(), model.width)))
	}
	if model.rows.Len() == 0 {
		lines = append(lines, model.theme.Warning.Render(ui.Clip(model.emptyReason(), model.width)))
	} else {
		lines = append(lines, model.table.View(model.theme, &model.rows))
	}
	if model.details {
		lines = append(lines, model.detailView())
	}
	lines = append(lines, model.theme.Dim.Render(ui.Clip(
		"tab/shift+tab subview · / loaded search · r refresh · enter details · [/] scroll details", model.width)))
	return tea.NewView(strings.Join(lines, "\n"))
}

func (model *Model) tabs() string {
	var out strings.Builder
	out.WriteString(model.destination.String())
	out.WriteString("  ")
	for index, view := range model.views {
		if index != 0 {
			out.WriteString("  ")
		}
		if index == model.active {
			out.WriteByte('[')
		}
		out.WriteString(view.name)
		if index == model.active {
			out.WriteByte(']')
		}
	}
	return out.String()
}

func (model *Model) statusLine() string {
	state := model.status
	if model.loading {
		state = "Loading committed snapshot; previous rows stale"
	}
	return ui.Safe(state) + " · age " + observedAge(model.metadata.GetMetadata().GetObservedUnixNano(), time.Now()) +
		" · loss " + strconv.FormatUint(model.lost, 10) + " · resync " + strconv.FormatUint(model.resyncs, 10)
}

func (model *Model) searchLine() string {
	prefix := "Loaded search: "
	if model.searching {
		prefix = "Search loaded rows (enter done, esc clear): "
	}
	return prefix + ui.Safe(model.query) + " · " + strconv.Itoa(model.rows.Len()) + "/" +
		strconv.Itoa(len(model.rows.items)) + " loaded rows"
}

func (model *Model) emptyReason() string {
	if model.loading {
		return "Waiting for SNAPSHOT_END; partial snapshot is not displayed."
	}
	if model.query != "" {
		return "No loaded rows match; search does not query unseen or remote records."
	}
	if model.current().mode == schemaRows {
		return "No typed payload schema advertised for " + ui.Safe(
			model.schemaProbe,
		) + "; descriptor remains available in Probes."
	}
	if model.current().mode == traceAccessRows {
		return "Tracing capabilities missing from broker inventory; no events requested or fabricated."
	}
	if model.metadata == nil {
		return model.status
	}
	return "No observed records. This is not proof of availability or complete native coverage; inspect status and details."
}
