package observations

import (
	"context"
	"errors"
	"math"
	"strconv"
	"time"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

const (
	maxRetainedRecords = 8192
	maxRetainedBytes   = 8 << 20
	maxRecordBytes     = 64 << 10
	maxFieldBytes      = 4096
	policyPayloadField = "broker.v1.Record.payload"
	maxMetadataBytes   = 32 << 10
	maxHistoryBytes    = 1 << 20
	maxMessageDepth    = 8
	historyTimeout     = 15 * time.Second
)

type recordBudget struct {
	sizes map[string]int
	bytes int
}

type boundedView struct {
	ctx       context.Context
	committed recordBudget
	pending   recordBudget
	state     client.View
}

// apply bounds the SDK's internal committed and staging maps before Apply can
// clone a record. A rejected replacement never becomes a displayed snapshot.
func (view *boundedView) apply(batch *v1.Batch) error {
	if batch == nil {
		return client.ErrResync
	}
	if proto.Size(batch.GetMetadata()) > maxMetadataBytes || !boundedFields(batch.ProtoReflect(), 0) {
		return errors.New("metadata or field exceeds console byte bound (4 KiB per field)")
	}
	switch batch.GetKind() {
	case v1.EventKind_SNAPSHOT_START:
		view.pending = recordBudget{sizes: make(map[string]int)}
	case v1.EventKind_SNAPSHOT:
		if err := view.pending.put(batch.GetRecords(), false); err != nil {
			return err
		}
	case v1.EventKind_CREATE, v1.EventKind_UPDATE:
		if err := view.committed.put(batch.GetRecords(), false); err != nil {
			return err
		}
	case v1.EventKind_DELETE:
		if err := view.committed.put(batch.GetRecords(), true); err != nil {
			return err
		}
	case v1.EventKind_SNAPSHOT_END, v1.EventKind_PROGRESS, v1.EventKind_GAP, v1.EventKind_RESET:
		// The SDK enforces snapshot boundaries, source identity, and continuity.
	}
	if err := view.state.Apply(batch); err != nil {
		return err
	}
	if batch.GetKind() == v1.EventKind_SNAPSHOT_END {
		view.committed = view.pending
		view.pending = recordBudget{}
	}
	return nil
}

func (budget *recordBudget) put(records []*v1.Record, deleting bool) error {
	if budget.sizes == nil {
		return client.ErrResync
	}
	for _, record := range records {
		if record == nil {
			return client.ErrResync
		}
		id := record.GetId()
		if deleting {
			budget.bytes -= budget.sizes[id]
			delete(budget.sizes, id)
			continue
		}
		size := proto.Size(record)
		if size > maxRecordBytes {
			return errors.New("record exceeds console 64 KiB bound")
		}
		oldSize, exists := budget.sizes[id]
		nextBytes := budget.bytes + size - oldSize
		if (!exists && len(budget.sizes) >= maxRetainedRecords) || nextBytes > maxRetainedBytes {
			return errors.New("view exceeds console 8192-record / 8 MiB bound; no incomplete snapshot installed")
		}
		budget.bytes = nextBytes
		budget.sizes[id] = size
	}
	return nil
}

// Protobuf string/bytes presence is checked before retention. Unknown fields are
// bounded too; no protobuf JSON or full-row display strings are materialized.
func boundedFields(message protoreflect.Message, depth int) bool {
	if depth > maxMessageDepth || len(message.GetUnknown()) > maxFieldBytes {
		return false
	}
	bounded := true
	message.Range(func(field protoreflect.FieldDescriptor, value protoreflect.Value) bool {
		if field.IsList() {
			list := value.List()
			for index := range list.Len() {
				if !boundedValue(field, list.Get(index), depth) {
					bounded = false
					return false
				}
			}
			return true
		}
		if field.IsMap() {
			bounded = false
			return false
		}
		bounded = boundedValue(field, value, depth)
		return bounded
	})
	return bounded
}

func boundedValue(field protoreflect.FieldDescriptor, value protoreflect.Value, depth int) bool {
	if field.Kind() == protoreflect.StringKind {
		return len(value.String()) <= maxFieldBytes
	}
	if field.Kind() == protoreflect.BytesKind {
		// A policy record is one encoded message; the whole record is already within maxRecordBytes.
		return len(value.Bytes()) <= maxFieldBytes || field.FullName() == policyPayloadField
	}
	if field.Kind() == protoreflect.MessageKind {
		return boundedFields(value.Message(), depth+1)
	}
	return true
}

func (model *Model) start(preserve bool) tea.Cmd {
	dispose := model.stop()
	if !model.bound || model.session == nil {
		return dispose
	}
	view := model.current()
	if command, started := model.startPolicyView(view.mode, dispose); started {
		return command
	}
	if view.probe == "" {
		model.status = "Unsupported observation destination"
		return dispose
	}
	if view.mode == logRows {
		return tea.Batch(dispose, model.startLogs())
	}
	model.groups.reset()
	model.health = healthState{}
	if view.mode == driveRows {
		return model.startDrives(dispose, preserve)
	}
	if view.mode == groupRows && !model.groupsGranted() {
		model.rows, model.metadata, model.loading = observationRows{model: model}, nil, false
		model.table.Sync(&model.rows)
		model.status = groupNotGranted
		return dispose
	}
	ctx, cancel := context.WithCancel(model.session.Context())
	model.cancel = cancel
	model.view = &boundedView{ctx: ctx}
	model.resetUtilization()
	if !preserve {
		model.resyncing = false
		model.limited = false
		model.rows = observationRows{}
		model.metadata = nil
		model.cpuRates = nil
		model.resetLoss()
		model.table.Sync(&model.rows)
	}
	model.stale = model.rows.Len() > 0
	model.loading = true
	model.status = "Waiting for native " + view.probe
	request := &v1.Request{
		Probe: view.probe, Operation: v1.Operation_WATCH,
		Limit: historyLimit, IntervalMs: defaultIntervalMS,
	}
	if view.probe == probeCapabilities {
		request.IntervalMs = capabilityIntervalMS
	}
	if view.mode == groupRows {
		request.Filter = &v1.Filter{ResourceGroups: model.groupSelection()}
		request.Fields = groupFields()
	}
	if view.mode == historyRows {
		if !model.prepareHistory(request, cancel) {
			return dispose
		}
		ctx = model.view.ctx
	}
	broker, stamp := model.session.Client(), model.stamp()
	open := func() tea.Msg {
		stream, err := broker.Watch(ctx, request)
		return openedMsg{stamp: stamp, stream: stream, err: err}
	}
	return tea.Batch(dispose, open, model.startDevices())
}

func (model *Model) startLogs() tea.Cmd {
	model.rows, model.metadata, model.loading = observationRows{}, nil, false
	model.table.Sync(&model.rows)
	model.status = "Native logs"
	return model.logs.Bind(model.session)
}

// prepareHistory turns the request into a bounded read of retained diagnostics history and
// replaces the view context with a timed one. It reports false when no Health token exists.
func (model *Model) prepareHistory(request *v1.Request, cancel context.CancelFunc) bool {
	model.history = nil
	model.historyBytes = 0
	cancel()
	if model.historyToken.SourceGeneration == "" {
		model.loading = false
		model.status = "History unavailable · Health sample required"
		return false
	}
	ctx, timeout := context.WithTimeout(model.session.Context(), historyTimeout)
	model.cancel, model.view.ctx = timeout, ctx
	request.Operation = v1.Operation_HISTORY
	request.InstanceId = model.historyToken.InstanceID
	request.SourceGeneration = model.historyToken.SourceGeneration
	// Zero means the start of this source, not a request to skip evicted
	// history. A real RESYNC_REQUIRED is shown without hiding the gap.
	request.AfterSequence = 0
	request.IntervalMs = 0
	model.status = "Reading retained diagnostics history; not starting collection"
	return true
}

func receive(ctx context.Context, stream *client.Subscription, stamp messageStamp) tea.Cmd {
	return func() tea.Msg {
		batch, err := stream.Recv(ctx)
		return receivedMsg{stamp: stamp, batch: batch, err: err}
	}
}

func (model *Model) install(batch *v1.Batch) {
	model.observeLoss(batch)
	if !sameCPUContext(model.metadata, batch) {
		model.resetUtilization()
	}
	model.metadata = batchContext(batch)
	model.rows.context = model.metadata
	model.loading = false
	model.stale, model.limited = false, false
	if batch.GetKind() == v1.EventKind_SNAPSHOT_END {
		model.resyncing = false
	}
	model.status = "Committed " + batch.GetSyncState().String()
	if batch.GetMetadata().GetPartial() {
		model.status += " · partial native visibility"
	}
	if batch.GetKind() == v1.EventKind_PROGRESS {
		return
	}
	records, _, _, _ := model.view.state.Snapshot()
	if model.current().probe == probeHostMetrics {
		model.updateCPU(records)
	}
	if model.current().mode == groupRows {
		model.updateGroupCPU(records, batch)
	}
	if model.current().mode == policyRecordRows {
		model.notePolicyLimitations(batch)
	}
	model.updateHealth(records, batch)
	if model.current().probe == probeDiagnostics {
		if token, err := model.view.state.ResumeToken(); err == nil {
			model.historyToken = token
		}
	}
	model.rebuild(records)
}

// batchContext retains bounded collection context, never a second batch of data.
func batchContext(batch *v1.Batch) *v1.Batch {
	return &v1.Batch{
		Metadata: proto.CloneOf(batch.GetMetadata()),
		Kind:     batch.GetKind(), Sequence: batch.GetSequence(),
		InstanceId: batch.GetInstanceId(), SourceGeneration: batch.GetSourceGeneration(),
		SyncState: batch.GetSyncState(), Lost: batch.GetLost(),
		CollectionStartUnixNano: batch.GetCollectionStartUnixNano(),
		CollectionEndUnixNano:   batch.GetCollectionEndUnixNano(),
		IntervalMs:              batch.GetIntervalMs(), SourceType: batch.GetSourceType(),
		IoPressure: proto.CloneOf(batch.GetIoPressure()),
	}
}

func (model *Model) acceptHistory(batch *v1.Batch) tea.Cmd {
	if batch == nil {
		model.loading = false
		model.stale = model.rows.Len() > 0
		model.status = "History returned an absent batch"
		return model.stop()
	}
	size := proto.Size(batch)
	if len(model.history) >= historyLimit || size > maxHistoryBytes-model.historyBytes ||
		!boundedFields(batch.ProtoReflect(), 0) {
		model.status = "Retained history clipped at console 128-batch / 1 MiB bound; later batches not loaded"
		model.loading = false
		model.limited = true
		return model.stop()
	}
	if batch.GetInstanceId() != model.historyToken.InstanceID ||
		batch.GetSourceGeneration() != model.historyToken.SourceGeneration {
		model.loading = false
		model.stale = model.rows.Len() > 0
		model.gap = true
		model.status = "History source changed; obtain a new Health snapshot"
		return model.stop()
	}
	if len(model.history) == 0 {
		// The first accepted batch replaces the previous bounded history read.
		model.rows.items = nil
	}
	model.history = append(model.history, batch)
	model.historyBytes += size
	model.observeLoss(batch)
	model.metadata = batchContext(batch)
	model.loading = false
	model.stale = false
	model.rows.items = append(model.rows.items, observationRow{
		key: rowKey{
			probe: probeDiagnostics, resource: batch.GetSourceGeneration(),
			child: strconv.FormatUint(batch.GetSequence(), 10),
		},
		mode: historyRows, batch: batch,
	})
	model.filter()
	model.status = "Retained history; source-local sequences, not fabricated events"
	return receive(model.cancelContext(), model.stream, model.stamp())
}

func sameCPUContext(before, after *v1.Batch) bool {
	return before.GetSourceGeneration() == after.GetSourceGeneration() &&
		before.GetInstanceId() == after.GetInstanceId() &&
		before.GetMetadata().GetHostId() == after.GetMetadata().GetHostId() &&
		before.GetMetadata().GetBootId() == after.GetMetadata().GetBootId()
}

func (model *Model) observeLoss(batch *v1.Batch) {
	if batch == nil {
		return
	}
	discontinuity := batch.GetLost() > 0 || batch.GetKind() == v1.EventKind_GAP ||
		batch.GetKind() == v1.EventKind_RESET || batch.GetSyncState() == v1.SyncState_GAP_DETECTED ||
		batch.GetSyncState() == v1.SyncState_SYNC_RESYNC_REQUIRED
	if discontinuity {
		model.resetUtilization()
	}
	model.gap = model.gap || discontinuity
	if batch.GetInstanceId() == model.lossInstance && batch.GetSourceGeneration() == model.lossGeneration &&
		batch.GetSequence() <= model.lossSequence {
		return
	}
	model.lossInstance, model.lossGeneration = batch.GetInstanceId(), batch.GetSourceGeneration()
	model.lossSequence = batch.GetSequence()
	model.lost = addLoss(model.lost, batch.GetLost())
}

func (model *Model) resetLoss() {
	model.lost, model.lossSequence = 0, 0
	model.lossInstance, model.lossGeneration = "", ""
	model.gap = false
}

func addLoss(current, next uint64) uint64 {
	if math.MaxUint64-current < next {
		return math.MaxUint64
	}
	return current + next
}
