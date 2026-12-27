// Package logs presents the broker's native log sources, bounded history, and live follow.
// Log text is untrusted and can contain secrets: it is escaped, bounded, never persisted,
// and collected only when the profile grants logs.
package logs

import (
	"context"
	"errors"
	"time"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"

	"github.com/omniviewdev/systems-console/internal/pane"
	"github.com/omniviewdev/systems-console/internal/session"
	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	maxWidth         = 512
	maxHeight        = 200
	maxEntries       = 500
	maxEntryBytes    = 1024
	historyWindow    = 15 * time.Minute
	historyEntries   = 200
	requestTimeout   = 10 * time.Second
	sourceKindWidth  = 22
	sourceStateWidth = 18
	sourceTailWidth  = 8
	keyEscape        = "esc"
	keyEnter         = "enter"
	logProbeID       = "native.logs"
)

type phase uint8

const (
	phaseIdle phase = iota
	phaseDiscovering
	phaseSources
	phaseFollowing
	phaseHistory
)

// Broker is the SDK surface this view needs.
type Broker interface {
	Call(context.Context, *v1.Request) (*v1.Batch, error)
	LogSources(context.Context) (*v1.LogSourcesResult, error)
	LogHistory(context.Context, *v1.LogHistoryRequest) (*v1.LogHistoryResult, error)
	LogSubscribe(context.Context, *v1.LogSubscribeRequest) (*client.LogSubscription, error)
}

// Msg is the only message this view produces. Root broadcasts it to every pane;
// the owner pointer and epoch reject results that belong to another model or request.
type Msg struct {
	owner   *Model
	payload any
	epoch   uint64
}

type sourcesResult struct {
	result *v1.LogSourcesResult
	// capability carries the history limits; only the capability record has them.
	capability *v1.LogLimits
	err        error
}

type historyResult struct {
	result *v1.LogHistoryResult
	source *v1.LogSource
	err    error
}

type subscribed struct {
	subscription *client.LogSubscription
	source       *v1.LogSource
	err          error
}

type batchResult struct {
	batch *v1.LogBatch
	err   error
}

type entry struct {
	line     *v1.LogEntry
	received time.Time
}

// Model owns discovery, at most one live subscription, and one bounded history sample.
type Model struct {
	theme        *ui.Theme
	table        *ui.Table
	broker       Broker
	ctx          context.Context
	cancel       context.CancelFunc
	subscription *client.LogSubscription
	source       *v1.LogSource
	limits       *v1.LogLimits
	status       string
	failure      string
	rows         sourceRows
	entries      []entry
	width        int
	height       int
	offset       int
	epoch        uint64
	phase        phase
	granted      bool
	incomplete   bool
	started      bool
	truncated    bool
}

var _ pane.Pane = (*Model)(nil)

// New creates a disconnected logs view. It starts no discovery.
func New(theme *ui.Theme) *Model {
	model := &Model{theme: theme, status: "Not connected"}
	model.table = ui.NewTable(sourceColumns()...)
	return model
}

func sourceColumns() []ui.Column {
	return []ui.Column{
		{Title: "Source", Width: 0},
		{Title: "Kind", Width: sourceKindWidth},
		{Title: "Availability", Width: sourceStateWidth},
		{Title: "Tail", Width: sourceTailWidth},
	}
}

// Init does no work.
func (model *Model) Init() tea.Cmd { return nil }

// Resize bounds terminal-derived allocations.
func (model *Model) Resize(width, height int) {
	model.width, model.height = min(max(0, width), maxWidth), min(max(0, height), maxHeight)
	model.table.Resize(max(0, model.width-frameCells), max(0, model.height-frameCells))
	model.table.SetIndex(model.table.Index(), &model.rows)
}

// Bind starts discovery only when the profile granted logs. Without the grant it
// shows how to enable it and sends no request.
func (model *Model) Bind(connection *session.Session) tea.Cmd {
	dispose := model.Close()
	model.rows, model.entries, model.limits, model.source = sourceRows{}, nil, nil, nil
	model.table.Sync(&model.rows)
	model.failure, model.incomplete, model.offset = "", false, 0
	model.phase, model.granted = phaseIdle, false
	if connection == nil {
		model.status = "Not connected"
		return dispose
	}
	model.broker = connection.Client()
	model.ctx, model.cancel = context.WithCancel(connection.Context())
	server := connection.Server()
	if server == nil || !server.Logs {
		model.status = "Native logs are not granted"
		return dispose
	}
	model.granted = true
	return tea.Batch(dispose, model.discover())
}

// Close cancels all log work and releases the live subscription.
func (model *Model) Close() tea.Cmd {
	model.epoch++
	if model.cancel != nil {
		model.cancel()
		model.cancel = nil
	}
	subscription := model.subscription
	model.subscription = nil
	model.entries, model.offset = nil, 0
	model.phase = phaseIdle
	model.status = "Inactive"
	if subscription == nil {
		return nil
	}
	return func() tea.Msg {
		_ = subscription.Close()
		return nil
	}
}

// CapturesInput reports false; this view has no text entry.
func (model *Model) CapturesInput() bool { return false }

// stamp returns an empty message bound to this model and epoch; callers set the payload.
func (model *Model) stamp() Msg { return Msg{owner: model, epoch: model.epoch} }

func (model *Model) request() (context.Context, context.CancelFunc) {
	return context.WithTimeout(model.ctx, requestTimeout)
}

func (model *Model) discover() tea.Cmd {
	model.phase, model.failure = phaseDiscovering, ""
	model.status = "Discovering native log sources…"
	broker, stamp, parent := model.broker, model.stamp(), model.ctx
	ctx, cancel := model.request()
	return func() tea.Msg {
		defer cancel()
		result, err := broker.LogSources(ctx)
		stamp.payload = sourcesResult{result: result, err: err}
		if err == nil {
			// The capability read gets its own bound so a slow discovery cannot starve it.
			capabilityCtx, cancelCapability := context.WithTimeout(parent, requestTimeout)
			defer cancelCapability()
			stamp.payload = sourcesResult{result: result, capability: capabilityLimits(capabilityCtx, broker)}
		}
		return stamp
	}
}

// Update accepts only this model's current-epoch results and, while sources are
// listed, key presses.
func (model *Model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	switch event := message.(type) {
	case Msg:
		if event.owner != model {
			return model, nil
		}
		if event.epoch != model.epoch {
			return model, discardSubscription(&event)
		}
		command := model.accept(&event)
		return model, command
	case tea.KeyPressMsg:
		command := model.key(event)
		return model, command
	case tea.MouseWheelMsg:
		if model.phase == phaseSources {
			model.table.Update(event, &model.rows)
		}
	}
	return model, nil
}

func discardSubscription(event *Msg) tea.Cmd {
	opened, ok := event.payload.(subscribed)
	if !ok || opened.subscription == nil {
		return nil
	}
	return func() tea.Msg {
		_ = opened.subscription.Close()
		return nil
	}
}

func (model *Model) accept(event *Msg) tea.Cmd {
	switch payload := event.payload.(type) {
	case sourcesResult:
		model.sourcesArrived(payload)
	case historyResult:
		model.historyArrived(payload)
	case subscribed:
		return model.subscribedArrived(payload)
	case batchResult:
		return model.batchArrived(payload)
	}
	return nil
}

func (model *Model) fail(prefix string, err error) {
	model.failure = prefix + ": " + errorText(err)
	model.status = model.failure
}

// capabilityLimits reads the log capability record, which alone carries the history limits.
// Nil means the limits are unknown; the caller must not read that as "history unsupported".
func capabilityLimits(ctx context.Context, broker Broker) *v1.LogLimits {
	batch, err := broker.Call(ctx, &v1.Request{Probe: "capabilities", Operation: v1.Operation_GET, Id: logProbeID})
	if err != nil {
		return nil
	}
	for _, record := range batch.GetRecords() {
		if capability := record.GetCapability(); record.GetId() == logProbeID && capability.GetLogLimits() != nil {
			return capability.GetLogLimits()
		}
	}
	return nil
}

func errorText(err error) string {
	if remote, ok := errors.AsType[*client.Error](err); ok {
		return remote.Code.String() + ": " + ui.Safe(remote.Message)
	}
	return ui.Safe(err.Error())
}
