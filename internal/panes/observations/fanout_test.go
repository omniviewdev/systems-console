package observations_test

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"
	"google.golang.org/protobuf/proto"

	"github.com/omniviewdev/systems-console/internal/pane"
	"github.com/omniviewdev/systems-console/internal/panes/observations"
	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	fanoutTestTimeout     = 10 * time.Second
	fanoutPrefixBytes     = 4
	fanoutHeaderBytes     = 6
	fanoutMaxFrame        = 1 << 20
	fanoutSnapshotBatches = 3
	fanoutStreamCount     = 2
	fanoutProbe           = "host.metrics"
	fanoutActiveID        = "active"
	fanoutAbandonedID     = "abandoned"
	fanoutInitialHost     = "fanout-active"
	fanoutUpdatedHost     = "still-active"
)

const (
	fanoutHello    byte = 1
	fanoutWelcome  byte = 2
	fanoutRequest  byte = 3
	fanoutResponse byte = 4
	fanoutData     byte = 5
	fanoutEnd      byte = 6
	fanoutCancel   byte = 7
	fanoutWindow   byte = 8
	fanoutPing     byte = 9
	fanoutPong     byte = 10
	fanoutGoAway   byte = 12
)

// This bounded wire peer exercises the real public SDK's negotiation, stream
// inboxes, cancellation frames, and multiplexing; no Subscription is replaced.
type fanoutTransport struct {
	ctx       context.Context
	conn      net.Conn
	sdk       *client.Client
	cancel    context.CancelFunc
	active    chan uint32
	abandoned chan uint32
	cancelled chan uint32
	done      chan error
	writer    sync.Mutex
}

type fanoutFrame struct {
	payload []byte
	stream  uint32
	kind    byte
}

func TestRootFanoutPreservesActiveOwnerAndClosesOnlyOwnAbandonedStream(t *testing.T) {
	t.Parallel()
	transport := newFanoutTransport(t)
	models := fanoutModels(t)
	active := models[0]
	stream, err := transport.sdk.Watch(transport.ctx, &v1.Request{
		Probe: fanoutProbe, Operation: v1.Operation_WATCH, Id: fanoutActiveID,
	})
	if err != nil {
		t.Fatalf("active Watch: %v", err)
	}
	activeID := awaitFanoutID(transport.ctx, t, transport.active)
	opened := observations.OpenResultForTest(transport.ctx, active, stream)
	commands := broadcastObservations(models, opened)
	for range fanoutSnapshotBatches {
		commands = advanceFanoutOwner(t, models, commands)
	}
	if !strings.Contains(active.View().Content, fanoutInitialHost) {
		t.Fatalf("root-style fanout cancelled the owner's committed snapshot: %s", active.View().Content)
	}
	if commands[0] == nil {
		t.Fatal("active watch stopped after committing its baseline")
	}

	abandoned, openErr := transport.sdk.Watch(transport.ctx, &v1.Request{
		Probe: fanoutProbe, Operation: v1.Operation_WATCH, Id: fanoutAbandonedID,
	})
	if openErr != nil {
		t.Fatalf("abandoned Watch: %v", openErr)
	}
	abandonedID := awaitFanoutID(transport.ctx, t, transport.abandoned)
	closedOwner := models[1]
	lateOpen := observations.OpenResultForTest(transport.ctx, closedOwner, abandoned)
	if cleanup := closedOwner.Close(); cleanup != nil {
		cleanup()
	}
	disposeAbandonedFanout(t, models, closedOwner, lateOpen)
	if cancelled := awaitFanoutID(transport.ctx, t, transport.cancelled); cancelled != abandonedID {
		t.Fatalf(
			"cancelled wire stream %d; want only abandoned stream %d, not active %d",
			cancelled,
			abandonedID,
			activeID,
		)
	}
	delta := envelope(v1.EventKind_UPDATE, "source", 2)
	delta.Records = []*v1.Record{hostRecord("host", fanoutUpdatedHost)}
	if sendErr := transport.writeProto(fanoutData, activeID, delta); sendErr != nil {
		t.Fatalf("publish after abandoned stream cancellation: %v", sendErr)
	}
	advanceFanoutOwner(t, models, commands)
	if !strings.Contains(active.View().Content, fanoutUpdatedHost) {
		t.Fatalf("abandoned stream cleanup interrupted the unrelated active stream: %s", active.View().Content)
	}
}

func fanoutModels(t *testing.T) []*observations.Model {
	t.Helper()
	// The duplicate destination proves that the nonzero-size owner token, not
	// destination alone, owns cleanup when a result is broadcast.
	destinations := []pane.ID{
		pane.Overview,
		pane.Network,
		pane.Identity,
		pane.Capabilities,
		pane.Diagnostics,
		pane.Overview,
	}
	models := make([]*observations.Model, 0, len(destinations))
	theme := ui.NewTheme(true, true)
	for _, destination := range destinations {
		model := observations.New(theme, destination)
		model.Resize(120, 24)
		models = append(models, model)
	}
	t.Cleanup(func() {
		for _, model := range models {
			if cleanup := model.Close(); cleanup != nil {
				cleanup()
			}
		}
	})
	return models
}

func broadcastObservations(models []*observations.Model, message tea.Msg) []tea.Cmd {
	commands := make([]tea.Cmd, len(models))
	for index, model := range models {
		_, commands[index] = model.Update(message)
	}
	return commands
}

func advanceFanoutOwner(t *testing.T, models []*observations.Model, commands []tea.Cmd) []tea.Cmd {
	t.Helper()
	// Execute foreign commands first, as Tea is allowed to do. Before the fix
	// these close the real owner's stream and discard its received batches.
	for _, command := range commands[1:] {
		if command != nil {
			command()
		}
	}
	if commands[0] == nil {
		t.Fatal("active owner lost its receive command during fanout")
	}
	return broadcastObservations(models, commands[0]())
}

func disposeAbandonedFanout(t *testing.T, models []*observations.Model, owner *observations.Model, message tea.Msg) {
	t.Helper()
	commands := broadcastObservations(models, message)
	for index, command := range commands {
		if models[index] == owner {
			if command == nil {
				t.Fatal("own abandoned open did not return stream disposal")
			}
		} else if command != nil {
			t.Error("foreign observation model scheduled abandoned-stream cleanup")
		}
		if command != nil {
			broadcastObservations(models, command())
		}
	}
}

func awaitFanoutID(ctx context.Context, t *testing.T, events <-chan uint32) uint32 {
	t.Helper()
	select {
	case id := <-events:
		return id
	case <-ctx.Done():
		t.Fatalf("wire stream event was not observed: %v", ctx.Err())
	}
	return 0
}

func newFanoutTransport(t *testing.T) *fanoutTransport {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), fanoutTestTimeout)
	local, remote := net.Pipe()
	transport := &fanoutTransport{
		ctx: ctx, conn: remote, cancel: cancel,
		active: make(chan uint32, 1), abandoned: make(chan uint32, 1),
		cancelled: make(chan uint32, fanoutStreamCount), done: make(chan error, 1),
	}
	go func() { transport.done <- transport.serve() }()
	t.Cleanup(func() { transport.shutdown(t) })
	if err := remote.SetDeadline(time.Now().Add(fanoutTestTimeout)); err != nil {
		t.Fatalf("wire peer deadline: %v", err)
	}
	sdk, err := client.Dial(ctx, local, client.Options{})
	if err != nil {
		t.Fatalf("real SDK Dial: %v", err)
	}
	transport.sdk = sdk
	return transport
}

func (transport *fanoutTransport) shutdown(t *testing.T) {
	t.Helper()
	if transport.sdk != nil {
		if err := transport.sdk.Close(); err != nil {
			t.Errorf("SDK Close: %v", err)
		}
	}
	transport.cancel()
	if err := transport.conn.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
		t.Errorf("wire Close: %v", err)
	}
	select {
	case err := <-transport.done:
		// The peer can still write a frame after the SDK closed its end of the pipe.
		if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, net.ErrClosed) &&
			!errors.Is(err, io.ErrClosedPipe) {
			t.Errorf("wire peer: %v", err)
		}
	case <-time.After(fanoutTestTimeout):
		t.Error("wire peer did not terminate after close")
	}
}

func (transport *fanoutTransport) serve() error {
	if err := transport.negotiate(); err != nil {
		return err
	}
	for {
		frame, err := transport.readFrame()
		if err != nil {
			return err
		}
		switch frame.kind {
		case fanoutRequest:
			if requestErr := transport.serveRequest(&frame); requestErr != nil {
				return requestErr
			}
		case fanoutCancel:
			if closeErr := transport.writeFrame(&fanoutFrame{kind: fanoutEnd, stream: frame.stream}); closeErr != nil {
				return closeErr
			}
			transport.cancelled <- frame.stream
		case fanoutWindow:
			// The bounded test publications fit the initial credit window.
		case fanoutPing:
			if pongErr := transport.writeFrame(&fanoutFrame{kind: fanoutPong, payload: frame.payload}); pongErr != nil {
				return pongErr
			}
		case fanoutGoAway:
			return nil
		default:
			return fmt.Errorf("unexpected client wire frame %d", frame.kind)
		}
	}
}

func (transport *fanoutTransport) negotiate() error {
	frame, err := transport.readFrame()
	if err != nil {
		return err
	}
	if frame.kind != fanoutHello || frame.stream != 0 {
		return errors.New("SDK did not send a control HELLO")
	}
	var hello v1.Hello
	if decodeErr := proto.Unmarshal(frame.payload, &hello); decodeErr != nil {
		return fmt.Errorf("HELLO: %w", decodeErr)
	}
	return transport.writeProto(fanoutWelcome, 0, &v1.Welcome{
		Version: 1, MaxFrame: min(fanoutMaxFrame, hello.GetMaxFrame()),
		InitialWindow: min(fanoutMaxFrame, hello.GetInitialWindow()), InstanceId: "test-instance",
	})
}

func (transport *fanoutTransport) serveRequest(frame *fanoutFrame) error {
	var request v1.Request
	if err := proto.Unmarshal(frame.payload, &request); err != nil {
		return fmt.Errorf("REQUEST: %w", err)
	}
	if request.GetOperation() != v1.Operation_WATCH || request.GetProbe() != fanoutProbe {
		return errors.New("unexpected non-watch observation request")
	}
	switch request.GetId() {
	case fanoutActiveID:
		batches := snapshot("host", "source")
		batches[1].Records = []*v1.Record{hostRecord("host", fanoutInitialHost)}
		for index, batch := range batches {
			kind := fanoutData
			if index == 0 {
				kind = fanoutResponse
			}
			if err := transport.writeProto(kind, frame.stream, batch); err != nil {
				return err
			}
		}
		transport.active <- frame.stream
	case fanoutAbandonedID:
		transport.abandoned <- frame.stream
	default:
		return fmt.Errorf("unexpected watch request ID %q", request.GetId())
	}
	return nil
}

func (transport *fanoutTransport) readFrame() (fanoutFrame, error) {
	var prefix [fanoutPrefixBytes]byte
	if _, err := io.ReadFull(transport.conn, prefix[:]); err != nil {
		return fanoutFrame{}, fmt.Errorf("wire prefix: %w", err)
	}
	remaining := binary.BigEndian.Uint32(prefix[:])
	if remaining < fanoutHeaderBytes || remaining > fanoutMaxFrame {
		return fanoutFrame{}, errors.New("wire frame outside test bound")
	}
	body := make([]byte, int(remaining))
	if _, err := io.ReadFull(transport.conn, body); err != nil {
		return fanoutFrame{}, fmt.Errorf("wire body: %w", err)
	}
	if body[fanoutPrefixBytes+1] != 0 {
		return fanoutFrame{}, errors.New("unexpected wire flags")
	}
	return fanoutFrame{
		stream: binary.BigEndian.Uint32(body[:fanoutPrefixBytes]),
		kind:   body[fanoutPrefixBytes], payload: body[fanoutHeaderBytes:],
	}, nil
}

func (transport *fanoutTransport) writeProto(kind byte, stream uint32, message proto.Message) error {
	payload, err := proto.Marshal(message)
	if err != nil {
		return fmt.Errorf("wire protobuf: %w", err)
	}
	return transport.writeFrame(&fanoutFrame{kind: kind, stream: stream, payload: payload})
}

func (transport *fanoutTransport) writeFrame(frame *fanoutFrame) error {
	size := len(frame.payload) + fanoutHeaderBytes
	if size < fanoutHeaderBytes || size > fanoutMaxFrame {
		return errors.New("wire publication outside test bound")
	}
	var header [fanoutPrefixBytes + fanoutHeaderBytes]byte
	binary.BigEndian.PutUint32(header[:fanoutPrefixBytes], uint32(size))
	binary.BigEndian.PutUint32(header[fanoutPrefixBytes:fanoutPrefixBytes*2], frame.stream)
	header[fanoutPrefixBytes*2] = frame.kind
	transport.writer.Lock()
	defer transport.writer.Unlock()
	buffers := net.Buffers{header[:], frame.payload}
	if _, err := buffers.WriteTo(transport.conn); err != nil {
		return fmt.Errorf("write wire frame: %w", err)
	}
	return nil
}
