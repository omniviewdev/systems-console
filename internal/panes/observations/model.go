// Package observations presents the broker's native read-only host, network,
// identity, capability, and diagnostic domains. It never runs remote commands.
// Panels use only the active dataset and never start auxiliary probes.
package observations

import (
	"context"
	"errors"
	"io"
	"strconv"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"

	"github.com/omniviewdev/systems-console/internal/pane"
	"github.com/omniviewdev/systems-console/internal/panes/logs"
	"github.com/omniviewdev/systems-console/internal/session"
	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	maxWidth             = 512
	maxHeight            = 200
	defaultIntervalMS    = 2000
	capabilityIntervalMS = 10000
	historyLimit         = 128
	maxQueryBytes        = 256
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
	probeLogs              = "logs"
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
	theme             *ui.Theme
	session           *session.Session
	cancel            context.CancelFunc
	stream            *client.Subscription
	view              *boundedView
	table             *ui.Table
	owner             *messageOwner
	logs              *logs.Model
	metadata          *v1.Batch
	drives            driveState
	policies          policyState
	policyView        *policyView
	health            healthState
	previousHost      *v1.Host
	cpuRates          map[uint32]float64
	utilization       *utilizationSamples
	status            string
	query             string
	schemaProbe       string
	lossInstance      string
	lossGeneration    string
	historyToken      client.ResumeToken
	rows              observationRows
	devices           deviceDetails
	history           []*v1.Batch
	views             []subview
	groups            groupState
	epoch             uint64
	sessionEpoch      uint64
	lost              uint64
	lossSequence      uint64
	resyncs           uint64
	width             int
	height            int
	active            int
	detailOffset      int
	historyBytes      int
	destination       pane.ID
	bound             bool
	searching         bool
	details           bool
	detailDiagnostics bool
	loading           bool
	resyncing         bool
	stale             bool
	limited           bool
	gap               bool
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
		logs:        logs.New(theme),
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
			{name: "Summary", probe: probeHostMetrics, mode: hostRows},
			{name: "CPUs", probe: probeHostMetrics, mode: cpuRows},
			{name: "Memory", probe: probeHostMetrics, mode: memoryRows},
			{name: "Pressure", probe: probeHostMetrics, mode: pressureRows},
			{name: "Mounts", probe: probeHostFilesystems, mode: mountRows},
			{name: "Disks", probe: probeHostDisks, mode: diskRows},
			{name: "Drives", probe: probeDriveTopology, mode: driveRows},
			{name: "ZFS", probe: probeHostZFS, mode: zfsRows},
			{name: "Sensors", probe: probeHostSensors, mode: sensorRows},
			{name: "Groups", probe: probeResourceGroups, mode: groupRows},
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
			{name: "Context", probe: probeIdentityCurrent, mode: identityRows},
		}
	case pane.Capabilities:
		return []subview{
			{name: "Probes", probe: probeCapabilities, mode: capabilityRows},
			{name: "Fields", probe: probeCapabilities, mode: schemaRows},
			{name: "Runtime", probe: probeCapabilities, mode: metadataRows},
			{name: "Policies", probe: probeCollectionPolicy, mode: policyRows},
			{name: "Policy records", mode: policyRecordRows},
		}
	case pane.Diagnostics:
		return []subview{
			{name: "Health", probe: probeDiagnostics, mode: diagnosticRows},
			{name: "History", probe: probeDiagnostics, mode: historyRows},
			{name: "Trace", probe: probeCapabilities, mode: traceAccessRows},
			{name: "Logs", probe: probeLogs, mode: logRows},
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
	layout := model.layout()
	model.table.Resize(max(0, layout.width-panelBorderSize), max(0, layout.height-panelBorderSize-layout.summary))
	model.table.SetIndex(model.table.Index(), &model.rows)
	model.logs.Resize(model.width, max(0, model.height-1))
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
		// Policies live only in the session that loaded them.
		model.policies = policyState{}
	}
	model.query, model.searching = "", false
	model.sessionEpoch = connection.Epoch()
	if model.historyToken.InstanceID != connection.Client().InstanceID() {
		model.historyToken = client.ResumeToken{}
	}
	model.drives = driveState{}
	return tea.Batch(dispose, model.start(false))
}

// Close cancels immediately; the returned command releases the transport stream.
// No remote account, socket, or trace records remain retained while inactive.
func (model *Model) Close() tea.Cmd {
	dispose := model.stop()
	model.bound = false
	model.session = nil
	model.drives = driveState{}
	model.clearView()
	model.status = "Inactive; subscription closed"
	return dispose
}

func (model *Model) clearView() {
	model.metadata = nil
	model.resetUtilization()
	model.utilization = nil
	model.cpuRates = nil
	model.view = nil
	model.history = nil
	model.historyBytes = 0
	model.rows = observationRows{}
	model.table.Sync(&model.rows)
	model.query = ""
	model.searching = false
	model.detailDiagnostics = false
	model.detailOffset = 0
	model.loading = false
	model.resyncing = false
	model.stale, model.limited = false, false
	model.resetLoss()
}

// CapturesInput prevents global shortcuts from stealing loaded-row search input.
func (model *Model) CapturesInput() bool {
	return model.searching || model.groups.editing || model.policies.editing || model.policies.confirm != ""
}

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
	case detailsMsg:
		model.acceptDevices(&event)
		return model, nil
	case drivesMsg:
		model.acceptDrives(&event)
		return model, nil
	case policiesMsg:
		model.acceptPolicies(&event)
		return model, nil
	case policyActionMsg:
		command := model.acceptPolicyAction(&event)
		return model, command
	case logs.Msg:
		_, command := model.logs.Update(event)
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
		if model.bound && model.current().mode == logRows {
			_, command := model.logs.Update(event)
			return model, command
		}
		if model.bound {
			model.table.Update(event, &model.rows)
		}
	}
	return model, nil
}

func (model *Model) key(event tea.KeyPressMsg) tea.Cmd {
	if model.searching || model.groups.editing {
		return model.inputKey(event)
	}
	if command, used := model.policyKey(event); used {
		return command
	}
	if model.current().mode == logRows && event.String() != "tab" && event.String() != "shift+tab" {
		_, command := model.logs.Update(event)
		return command
	}
	switch event.String() {
	case "/":
		model.searching = true
		model.Resize(model.width, model.height)
	case "o":
		model.startRootEdit()
	case "tab":
		return model.changeSubview(1)
	case "shift+tab":
		return model.changeSubview(-1)
	case "r", "ctrl+r":
		if model.bound {
			model.resyncing = false
			return model.start(true)
		}
	case keyEnter:
		model.details = !model.details
		model.detailDiagnostics = false
		model.detailOffset = 0
		model.Resize(model.width, model.height)
	case "d":
		model.details = true
		model.detailDiagnostics = !model.detailDiagnostics
		model.detailOffset = 0
		model.Resize(model.width, model.height)
	case keyEscape:
		switch {
		case model.detailDiagnostics:
			model.detailDiagnostics = false
		case model.details:
			model.details = false
		default:
			model.query = ""
			model.filter()
		}
		model.detailOffset = 0
		model.Resize(model.width, model.height)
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
	case keyEnter:
		model.searching = false
	case keyEscape:
		model.searching = false
		model.query = ""
	default:
		model.query = editText(model.query, event, maxQueryBytes)
	}
	model.filter()
	model.Resize(model.width, model.height)
}

func (model *Model) changeSubview(direction int) tea.Cmd {
	if len(model.views) == 0 {
		return nil
	}
	switch model.current().mode {
	case capabilityRows:
		if row := model.selected(); row != nil && row.record.GetCapability() != nil {
			model.schemaProbe = row.record.GetCapability().GetDescriptor_().GetId()
		}
	case policyRows:
		model.choosePolicyProbe()
	case hostRows, cpuRows, mountRows, diskRows, interfaceRows, routeRows, neighborRows, socketRows, identityRows,
		schemaRows, metadataRows, diagnosticRows, historyRows, traceAccessRows, pressureRows, logRows, groupRows,
		memoryRows, zfsRows, sensorRows, driveRows, policyRecordRows:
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
	view := model.views[model.active]
	if view.mode == policyRecordRows {
		view.probe = model.policies.probe
	}
	return view
}

func (model *Model) resetTable() {
	// A policy record table takes its columns from the record type again.
	model.policyView = nil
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
	model.devices = deviceDetails{}
	closeLogs := model.logs.Close()
	if stream == nil {
		return closeLogs
	}
	return tea.Batch(closeLogs, closeStream(stream, stamp))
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
		model.stale = model.rows.Len() > 0
		model.status = model.failureStatus("Unavailable: ", message.err)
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
				model.limited = true
				model.status = "History capped at 128 native batches; later retained batches not loaded"
			}
		} else {
			model.status = model.failureStatus("Unavailable; retained data stale: ", message.err)
			model.stale = model.rows.Len() > 0
		}
		return model.stop()
	}
	if model.current().mode == historyRows {
		return model.acceptHistory(message.batch)
	}
	if err := model.view.apply(message.batch); err != nil {
		model.observeLoss(message.batch)
		model.loading = false
		model.stale = model.rows.Len() > 0
		if errors.Is(err, client.ErrResync) {
			model.gap = true
			if model.resyncing {
				model.status = "Fresh baseline also requires resync; stopped. Press r to refresh explicitly."
				return model.stop()
			}
			model.resyncing = true
			model.resyncs++
			model.status = "Continuity lost; obtaining fresh committed snapshot"
			return model.start(true)
		}
		model.limited = true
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

func (model *Model) emptyReason() string {
	if model.loading {
		return "Waiting for committed snapshot…"
	}
	if model.query != "" {
		return "No matching loaded rows"
	}
	if model.current().mode == schemaRows {
		return "No typed schema: " + ui.Safe(model.schemaProbe)
	}
	if model.current().mode == traceAccessRows {
		return "No tracing capabilities reported"
	}
	if model.current().mode == policyRows {
		return model.policyEmpty()
	}
	if model.metadata == nil {
		return ui.Safe(model.status)
	}
	switch model.current().mode {
	case groupRows:
		return "No groups below " + ui.Safe(model.groupRoot()) + " · o chooses another root"
	case zfsRows:
		return "No ZFS cache or imported pool reported"
	case sensorRows:
		return "No sensor channel reported"
	case driveRows:
		return "No physical drive, enclosure or slot reported"
	case policyRecordRows:
		return model.policyRecordsEmpty()
	case hostRows, cpuRows, mountRows, diskRows, interfaceRows, routeRows, neighborRows, socketRows,
		identityRows, capabilityRows, schemaRows, metadataRows, diagnosticRows, historyRows, traceAccessRows,
		pressureRows, logRows, memoryRows, policyRows:
	}
	return "No observed records"
}

const (
	notSupportedPrefix = "Not supported by this broker: "
	notOnHostPrefix    = "Not available on this host: "
)

// failureStatus separates a probe the connected broker does not know, and a facility the host lacks,
// from a failed read. Neither of the first two is an error: an older broker or a host without ZFS or
// hwmon is a normal state, and no empty table stands in for it.
func (model *Model) failureStatus(prefix string, err error) string {
	if model.current().mode == policyRecordRows && model.policies.loadedFor(model.policies.probe) == nil {
		return unloadedProbe
	}
	if client.IsUnknownProbe(err) {
		return notSupportedPrefix + ui.Safe(model.current().probe) + " needs a newer broker"
	}
	if status, ok := errors.AsType[*client.Error](err); ok &&
		(status.Code == v1.Code_NOT_FOUND || status.Code == v1.Code_UNSUPPORTED) {
		return notOnHostPrefix + ui.Safe(status.Message)
	}
	return prefix + operationError(err)
}
