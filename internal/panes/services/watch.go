package services

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"
)

const (
	sourceSystemdSystemBus = "linux:systemd-system-bus"
	sourceWindowsSCM       = "windows:local-service-control-manager"
	sourceDarwinLaunchd    = "darwin:launchd-servicemanagement"
	maxStatusBytes         = 1024
)

type watchOpenedMsg struct {
	err          error
	subscription *client.Subscription
	stamp        stamp
	watch        watchEpoch
}

type watchBatchMsg struct {
	err   error
	batch *v1.Batch
	stamp stamp
	watch watchEpoch
}

func (m *Model) releaseWatch() tea.Cmd {
	if m.watchCancel != nil {
		m.watchCancel()
		m.watchCancel = nil
	}
	subscription := m.subscription
	m.subscription = nil
	return closeSubscription(subscription)
}

func closeSubscription(subscription *client.Subscription) tea.Cmd {
	if subscription == nil {
		return nil
	}
	return func() tea.Msg {
		_ = subscription.Close()
		return nil
	}
}

func (m *Model) startWatch(status string) tea.Cmd {
	dispose := m.releaseWatch()
	m.invalidateInspection()
	m.live = false
	m.status = status
	m.observationErr, m.observationCode = "", v1.Code_OK
	m.watch++
	m.echoPending, m.echoAt, m.echoOK = false, time.Time{}, time.Time{}
	m.committed = &client.View{}
	m.pendingMetadata = nil
	if !m.active || m.sdk == nil || m.ctx == nil || m.ctx.Err() != nil {
		return dispose
	}
	ctx, cancel := context.WithCancel(m.ctx)
	m.watchCancel = cancel
	current, generation, sdk, probe := m.stamp(), m.watch, m.sdk, m.probe()
	interval := uint32(watchIntervalMS)
	if m.unitMode {
		// The unit inventory is event-driven; the broker rejects a polling interval for it.
		interval = 0
	}
	open := func() tea.Msg {
		subscription, err := sdk.Watch(ctx, &v1.Request{
			Probe: probe, Operation: v1.Operation_WATCH, IntervalMs: interval,
		})
		return watchOpenedMsg{stamp: current, watch: generation, subscription: subscription, err: err}
	}
	return tea.Batch(dispose, open)
}

func (m *Model) watchOpened(message *watchOpenedMsg) tea.Cmd {
	if !m.accepts(message.stamp) || message.watch != m.watch {
		return closeSubscription(message.subscription)
	}
	if message.err != nil || message.subscription == nil {
		err := message.err
		if err == nil {
			err = errors.New("broker returned no subscription")
		}
		m.failObservation("Service observation unavailable", err)
		return closeSubscription(message.subscription)
	}
	m.subscription = message.subscription
	return m.receive()
}

func (m *Model) receive() tea.Cmd {
	subscription, ctx := m.subscription, m.ctx
	current, generation := m.stamp(), m.watch
	if subscription == nil {
		return nil
	}
	return func() tea.Msg {
		batch, err := subscription.Recv(ctx)
		return watchBatchMsg{stamp: current, watch: generation, batch: batch, err: err}
	}
}

func (m *Model) watchBatch(message *watchBatchMsg) tea.Cmd {
	if !m.accepts(message.stamp) || message.watch != m.watch {
		return nil
	}
	if message.err != nil {
		m.invalidateInspection()
		m.failObservation("Service observation stopped", message.err)
		return m.releaseWatch()
	}
	batch := message.batch
	if batch == nil {
		m.invalidateInspection()
		m.failObservation("Service observation unavailable", errors.New("missing broker batch"))
		return m.releaseWatch()
	}
	m.addLoss(batch.GetLost())
	if err := m.committed.Apply(batch); err != nil {
		m.gap = true
		return m.startWatch("Resyncing after gap…")
	}
	m.applyCommitted(batch)
	return m.receive()
}

func (m *Model) applyCommitted(batch *v1.Batch) {
	switch batch.GetKind() {
	case v1.EventKind_SNAPSHOT_START:
		m.pendingMetadata = batch.GetMetadata()
		m.live = false
		m.invalidateInspection()
		m.status = "Receiving baseline…"
	case v1.EventKind_SNAPSHOT:
		if batch.GetMetadata() != nil {
			m.pendingMetadata = batch.GetMetadata()
		}
	case v1.EventKind_SNAPSHOT_END:
		m.metadata = m.pendingMetadata
		m.updateMetadata(batch)
		m.commitRows()
		m.live = true
		m.echoOK, m.echoAt = time.Now(), time.Now()
		m.status = "Sampled native services"
		m.observationErr, m.observationCode = "", v1.Code_OK
	case v1.EventKind_CREATE, v1.EventKind_UPDATE, v1.EventKind_DELETE:
		m.updateMetadata(batch)
		m.commitRows()
	case v1.EventKind_PROGRESS:
		m.updateMetadata(batch)
	case v1.EventKind_GAP, v1.EventKind_RESET:
		// client.View rejects these before this committed-only path.
	}
	m.syncState = batch.GetSyncState()
}

func (m *Model) updateMetadata(batch *v1.Batch) {
	if batch.GetMetadata() != nil {
		m.metadata = batch.GetMetadata()
	}
	if observed := m.metadata.GetObservedUnixNano(); observed != 0 {
		m.observed = observed
	} else if batch.GetCollectionEndUnixNano() != 0 {
		m.observed = batch.GetCollectionEndUnixNano()
	}
}

func (m *Model) commitRows() {
	records, _, sequence, state := m.committed.Snapshot()
	previous := m.table.Selected()
	m.rows.reset(records)
	m.rows.filter(m.search.Value())
	m.syncNativeTable()
	m.table.Sync(&m.rows)
	m.dropStaleMembership()
	m.sequence, m.syncState = sequence, state
	if previous != m.table.Selected() {
		m.invalidateInspection()
	}
}

func (m *Model) addLoss(lost uint64) {
	if lost != 0 {
		m.gap = true
	}
	if lost > ^uint64(0)-m.lost {
		m.lost = ^uint64(0)
		return
	}
	m.lost += lost
}

type serviceRow struct {
	native *v1.Service
	unit   *v1.ServiceUnit
	key    string
	scope  string
}

type serviceRows struct {
	records      []serviceRow
	visible      []int
	unrecognized int
}

func (rows *serviceRows) Len() int { return len(rows.visible) }

func (rows *serviceRows) Key(index int) string {
	return rows.records[rows.visible[index]].key
}

func (rows *serviceRows) Cells(index int, cells []string) {
	row := &rows.records[rows.visible[index]]
	native := row.native
	cells[0] = native.GetName()
	cells[1] = knownLabel(native.GetActiveState())
	cells[2] = knownLabel(native.GetSubState())
	if native.GetManager() == managerLaunchd {
		cells[2] = knownLabel(row.scope)
	}
	cells[3] = labelUnknown
	if native.GetMainPid() != 0 {
		cells[3] = strconv.FormatUint(uint64(native.GetMainPid()), 10)
	}
	if row.unit != nil {
		cells[3] = knownLabel(row.unit.GetKind())
	}
}

func (rows *serviceRows) reset(records []*v1.Record) {
	clear(rows.records)
	rows.records = rows.records[:0]
	rows.unrecognized = 0
	for _, record := range records {
		native, unit := record.GetService(), record.GetServiceUnit()
		if native == nil && unit != nil {
			native = unitAsService(unit)
		}
		if native == nil || record.GetId() == "" || native.GetName() == "" {
			rows.unrecognized++
			continue
		}
		rows.records = append(rows.records, serviceRow{
			key:    native.GetManager() + "\x00" + native.GetScope() + "\x00" + record.GetId(),
			native: native, unit: unit, scope: native.GetScope(),
		})
	}
}

// unitAsService projects the list fields a unit shares with a service. Properties
// that only a selected GET supplies (such as MainPID) stay absent.
func unitAsService(unit *v1.ServiceUnit) *v1.Service {
	return &v1.Service{
		Name: unit.GetName(), Manager: unit.GetManager(), Scope: unit.GetScope(),
		Description: unit.GetDescription(), LoadState: unit.GetLoadState(),
		ActiveState: unit.GetActiveState(), SubState: unit.GetSubState(),
	}
}

func (rows *serviceRows) filter(query string) {
	rows.visible = rows.visible[:0]
	query = strings.ToLower(strings.TrimSpace(query))
	for index := range rows.records {
		row := &rows.records[index]
		if query == "" || matchesRow(row, query) {
			rows.visible = append(rows.visible, index)
		}
	}
}

func matchesRow(row *serviceRow, query string) bool {
	native := row.native
	for _, value := range [...]string{
		native.GetName(), native.GetDescription(), native.GetLoadState(), native.GetActiveState(),
		native.GetSubState(), native.GetManager(), row.scope,
	} {
		if strings.Contains(strings.ToLower(value), query) {
			return true
		}
	}
	return false
}

func (m *Model) selected() *serviceRow {
	if m.rows.Len() == 0 {
		return nil
	}
	return &m.rows.records[m.rows.visible[m.table.Index()]]
}

func (m *Model) failObservation(status string, err error) {
	m.live = false
	m.status = status
	m.observationErr = statusText(err)
	m.observationCode = v1.Code_OK
	if native, ok := errors.AsType[*client.Error](err); ok {
		m.observationCode = native.Code
		m.status += " · " + native.Code.String()
	}
}

func statusText(err error) string {
	if err == nil {
		return "unknown broker failure"
	}
	if status, ok := errors.AsType[*client.Error](err); ok {
		return status.Code.String() + ": " + boundedStatus(status.Message)
	}
	return boundedStatus(err.Error())
}

func boundedStatus(value string) string {
	if len(value) > maxStatusBytes {
		return value[:maxStatusBytes] + "…"
	}
	return value
}

func knownLabel(value string) string {
	if value == "" {
		return labelUnknown
	}
	return value
}
