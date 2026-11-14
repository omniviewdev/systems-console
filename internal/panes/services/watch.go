package services

import (
	"context"
	"errors"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"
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
	m.watch++
	m.committed = &client.View{}
	m.pendingMetadata = nil
	if !m.active || m.sdk == nil || m.ctx == nil || m.ctx.Err() != nil {
		return dispose
	}
	ctx, cancel := context.WithCancel(m.ctx)
	m.watchCancel = cancel
	current, generation, sdk := m.stamp(), m.watch, m.sdk
	open := func() tea.Msg {
		subscription, err := sdk.Watch(ctx, &v1.Request{
			Probe: "services", Operation: v1.Operation_WATCH, IntervalMs: watchIntervalMS,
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
		m.live = false
		m.status = "Service observation unavailable: " + statusText(message.err)
		if message.err == nil {
			m.status = "Service observation unavailable: broker returned no subscription."
		}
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
		m.live = false
		m.invalidateInspection()
		m.status = "Service observation stopped: " + statusText(
			message.err,
		) + ". R refreshes; cached rows are not current."
		return m.releaseWatch()
	}
	batch := message.batch
	if batch == nil {
		m.live = false
		m.invalidateInspection()
		m.status = "Service observation failed: missing broker batch. R refreshes."
		return m.releaseWatch()
	}
	m.addLoss(batch.GetLost())
	if err := m.committed.Apply(batch); err != nil {
		m.gap = true
		return m.startWatch("Gap/resync required; fetching a fresh baseline. Cached rows do not prove continuity.")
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
		m.status = "Receiving replacement baseline; previous rows remain cached…"
	case v1.EventKind_SNAPSHOT:
		if batch.GetMetadata() != nil {
			m.pendingMetadata = batch.GetMetadata()
		}
	case v1.EventKind_SNAPSHOT_END:
		m.metadata = m.pendingMetadata
		m.updateMetadata(batch)
		m.commitRows()
		m.live = true
		m.status = "Sampled native service observations"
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
	m.rows.reset(records, m.metadata)
	m.rows.filter(m.search.Value())
	m.table.Sync(&m.rows)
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
	key    string
	native *v1.Service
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
	cells[1] = knownLabel(native.GetLoadState())
	cells[2] = knownLabel(native.GetActiveState())
	cells[3] = knownLabel(native.GetSubState())
	cells[4] = knownLabel(native.GetManager()) + "/" + row.scope
	cells[5] = labelUnknown
	if native.GetMainPid() != 0 {
		cells[5] = strconv.FormatUint(uint64(native.GetMainPid()), 10)
	}
}

func (rows *serviceRows) reset(records []*v1.Record, metadata *v1.Metadata) {
	clear(rows.records)
	rows.records = rows.records[:0]
	rows.unrecognized = 0
	for _, record := range records {
		native := record.GetService()
		if native == nil || record.GetId() == "" || native.GetName() == "" {
			rows.unrecognized++
			continue
		}
		scope := observationScope(native.GetManager(), metadata.GetSource())
		rows.records = append(rows.records, serviceRow{
			key:    native.GetManager() + "\x00" + scope + "\x00" + record.GetId(),
			native: native, scope: scope,
		})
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

func observationScope(manager, source string) string {
	if manager == "systemd" && source == "linux:systemd-system-bus" {
		return "system"
	}
	if manager == "scm" && source == "windows:local-service-control-manager" {
		return "local"
	}
	return labelUnknown
}

func (m *Model) selected() *serviceRow {
	if m.rows.Len() == 0 {
		return nil
	}
	return &m.rows.records[m.rows.visible[m.table.Index()]]
}

func statusText(err error) string {
	if err == nil {
		return "unknown broker failure"
	}
	if status, ok := errors.AsType[*client.Error](err); ok {
		return status.Code.String() + ": " + status.Message
	}
	return err.Error()
}

func knownLabel(value string) string {
	if value == "" {
		return labelUnknown
	}
	return value
}
