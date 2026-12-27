package logs

import (
	"time"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
)

const scrollPage = 10

func (model *Model) key(event tea.KeyPressMsg) tea.Cmd {
	switch model.phase {
	case phaseSources:
		return model.sourceKey(event)
	case phaseFollowing, phaseHistory:
		return model.entryKey(event.String())
	case phaseIdle, phaseDiscovering:
		if event.String() == "r" && model.granted {
			return model.discover()
		}
	}
	return nil
}

func (model *Model) sourceKey(event tea.KeyPressMsg) tea.Cmd {
	switch event.String() {
	case keyEnter:
		return model.follow()
	case "H":
		return model.history()
	case "r":
		return model.discover()
	default:
		model.table.Update(event, &model.rows)
	}
	return nil
}

func (model *Model) entryKey(key string) tea.Cmd {
	switch key {
	case keyEscape:
		return model.leave()
	case "up", "k":
		model.scroll(1)
	case "down", "j":
		model.scroll(-1)
	case "pgup":
		model.scroll(scrollPage)
	case "pgdown":
		model.scroll(-scrollPage)
	case "g", "home":
		model.offset = max(0, len(model.entries)-1)
	case "G", "end":
		model.offset = 0
	}
	return nil
}

// scroll moves away from (positive) or toward (negative) the newest entry.
func (model *Model) scroll(delta int) {
	model.offset = min(max(0, model.offset+delta), max(0, len(model.entries)-1))
}

// leave stops the subscription or discards the history sample, then returns to sources.
func (model *Model) leave() tea.Cmd {
	subscription := model.subscription
	model.subscription = nil
	model.epoch++
	model.entries, model.offset, model.source = nil, 0, nil
	model.phase, model.started, model.truncated = phaseSources, false, false
	model.status = sourcesTitle
	if subscription == nil {
		return nil
	}
	return func() tea.Msg {
		_ = subscription.Close()
		return nil
	}
}

func (model *Model) sourcesArrived(result sourcesResult) {
	if result.err != nil {
		model.phase = phaseIdle
		model.fail("Log discovery unavailable", result.err)
		return
	}
	model.rows.reset(result.result.GetSources())
	model.table.Sync(&model.rows)
	model.limits, model.incomplete = result.capability, result.result.GetIncomplete()
	model.phase = phaseSources
	model.failure = ""
	model.status = sourcesTitle
}

func (model *Model) selected() *v1.LogSource {
	if model.rows.Len() == 0 {
		return nil
	}
	return model.rows.sources[model.table.Index()]
}

func followable(source *v1.LogSource) bool {
	status := source.GetStatus()
	return status == v1.CapabilityStatus_AVAILABLE || status == v1.CapabilityStatus_DEGRADED
}

func (model *Model) follow() tea.Cmd {
	source := model.selected()
	if source == nil {
		return nil
	}
	if !followable(source) {
		model.status = "Source " + source.GetStatus().String() + " · " + safeReason(source)
		return nil
	}
	model.epoch++
	model.entries, model.offset, model.started = nil, 0, false
	model.phase, model.failure = phaseFollowing, ""
	model.status = "Starting native follow…"
	broker, stamp, ctx := model.broker, model.stamp(), model.ctx
	request := &v1.LogSubscribeRequest{SourceId: source.GetId()}
	return func() tea.Msg {
		subscription, err := broker.LogSubscribe(ctx, request)
		stamp.payload = subscribed{subscription: subscription, source: source, err: err}
		return stamp
	}
}

func (model *Model) subscribedArrived(opened subscribed) tea.Cmd {
	if opened.err != nil {
		model.phase = phaseSources
		model.fail("Follow unavailable", opened.err)
		return nil
	}
	model.subscription, model.source = opened.subscription, opened.source
	model.status = "Following · waiting for the broker start marker"
	return model.receive()
}

func (model *Model) receive() tea.Cmd {
	subscription, stamp, ctx := model.subscription, model.stamp(), model.ctx
	return func() tea.Msg {
		batch, err := subscription.Recv(ctx)
		stamp.payload = batchResult{batch: batch, err: err}
		return stamp
	}
}

func (model *Model) batchArrived(result batchResult) tea.Cmd {
	if result.err != nil {
		subscription := model.subscription
		model.subscription = nil
		model.fail("Follow ended; retained entries are stale", result.err)
		return func() tea.Msg {
			if subscription != nil {
				_ = subscription.Close()
			}
			return nil
		}
	}
	batch := result.batch
	if batch.GetStarted() {
		model.started = true
		model.status = "Following · started"
	}
	now := time.Now()
	for _, line := range batch.GetEntries() {
		model.entries = append(model.entries, entry{line: line, received: now})
	}
	if overflow := len(model.entries) - maxEntries; overflow > 0 {
		model.entries = append(model.entries[:0], model.entries[overflow:]...)
	}
	if model.offset > 0 {
		model.offset = min(model.offset+len(batch.GetEntries()), len(model.entries)-1)
	}
	return model.receive()
}

// history reads one finite native sample for the selected systemd unit or the
// whole journal. Other kinds do not support wall-clock history.
func (model *Model) history() tea.Cmd {
	source := model.selected()
	if source == nil {
		return nil
	}
	limits := model.limits
	switch {
	case limits == nil:
		model.status = "History limits unknown: the log capability record was unavailable"
		return nil
	case limits.GetMaxHistoryEntries() == 0:
		model.status = "This broker does not advertise log history"
		return nil
	}
	request := &v1.LogHistoryRequest{MaxEntries: min(historyEntries, limits.GetMaxHistoryEntries())}
	switch source.GetKind() {
	case v1.LogSourceKind_LOG_SOURCE_KIND_SYSTEMD_UNIT:
		request.SystemdUnit = source.GetNativeName()
	case v1.LogSourceKind_LOG_SOURCE_KIND_JOURNAL:
	case v1.LogSourceKind_LOG_SOURCE_KIND_UNSPECIFIED, v1.LogSourceKind_LOG_SOURCE_KIND_KERNEL,
		v1.LogSourceKind_LOG_SOURCE_KIND_UNIFIED, v1.LogSourceKind_LOG_SOURCE_KIND_UNIFIED_SUBSYSTEM:
		model.status = "History supports the journal or one systemd unit, not this source kind"
		return nil
	}
	window := historyWindow
	if maximum := time.Duration(limits.GetMaxHistoryWindowMs()) * time.Millisecond; maximum > 0 {
		window = min(window, maximum)
	}
	end := time.Now()
	request.StartUnixNano, request.EndUnixNano = end.Add(-window).UnixNano(), end.UnixNano()
	model.epoch++
	model.phase, model.entries, model.offset = phaseHistory, nil, 0
	model.status = "Reading bounded native history…"
	broker, stamp := model.broker, model.stamp()
	ctx, cancel := model.request()
	return func() tea.Msg {
		defer cancel()
		result, err := broker.LogHistory(ctx, request)
		stamp.payload = historyResult{result: result, source: source, err: err}
		return stamp
	}
}

func (model *Model) historyArrived(result historyResult) {
	if result.err != nil {
		model.phase = phaseSources
		model.fail("History unavailable", result.err)
		return
	}
	model.source, model.truncated = result.source, result.result.GetTruncated()
	now := time.Now()
	lines := result.result.GetEntries()
	if len(lines) > maxEntries {
		// The request bounds this already; a broker that returns more is clipped, not trusted.
		lines, model.truncated = lines[len(lines)-maxEntries:], true
	}
	for _, line := range lines {
		model.entries = append(model.entries, entry{line: line, received: now})
	}
	model.status = "History sample · not a replay checkpoint"
}
