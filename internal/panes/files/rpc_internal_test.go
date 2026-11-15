package files

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/ui"
)

type rangeScript struct {
	read func(context.Context, *v1.FilesystemReadRequest) (*v1.FilesystemReadResult, error)
}

func (script *rangeScript) FilesystemRead(
	ctx context.Context, request *v1.FilesystemReadRequest,
) (*v1.FilesystemReadResult, error) {
	return script.read(ctx, request)
}

func TestAbandonDecodedPreviewDrainsBeforeWipingAndReleasingAdmission(t *testing.T) {
	t.Parallel()
	sessionCtx, sessionCancel := context.WithCancel(t.Context())
	defer sessionCancel()
	selectionCtx, selectionCancel := context.WithCancel(sessionCtx)
	defer selectionCancel()
	work := newRPCGate()
	decoded, terminal := make(chan struct{}), make(chan struct{})
	var terminalOnce sync.Once
	finish := func() { terminalOnce.Do(func() { close(terminal) }) }
	t.Cleanup(finish)
	rpcContext := make(chan context.Context, 1)
	payload := []byte{0, 0xff, '\x1b', 'p', 'r', 'i', 'v', 'a', 't', 'e'}
	backend := &rangeScript{
		read: func(ctx context.Context, request *v1.FilesystemReadRequest) (*v1.FilesystemReadResult, error) {
			result := &v1.FilesystemReadResult{Data: payload, RequestedLength: request.GetLength()}
			rpcContext <- ctx
			close(decoded)
			// Match protocol.Call's dangerous result-before-terminal window: it
			// drops an already-decoded binary result if its RPC ctx is canceled.
			select {
			case <-terminal:
				return result, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		},
	}
	owner := newPreviewOwner(sessionCtx, backend, work)
	finished := make(chan error, 1)
	go func() {
		finished <- owner.fetch(selectionCtx, &v1.FilesystemReadRequest{Length: uint32(len(payload))})
	}()
	receive(t, decoded)
	model := New(ui.NewTheme(true, true))
	model.work, model.readOwner, model.readCancel = work, owner, selectionCancel
	model.Close()
	if rpcCtx := receive(t, rpcContext); rpcCtx.Err() != nil || rpcCtx != sessionCtx {
		t.Errorf("selection abandonment canceled or replaced the admitted session RPC context: %v", rpcCtx.Err())
	}
	select {
	case work.permit <- struct{}{}:
		work.release()
		t.Error("abandoned SDK work released admission before its terminal response")
	default:
	}
	finish()
	if err := receive(t, finished); !errors.Is(err, context.Canceled) {
		t.Fatalf("abandoned read returned %v; want cancellation after draining", err)
	}
	if !bytes.Equal(payload, make([]byte, len(payload))) || owner.result() != nil {
		t.Fatal("decoded file bytes escaped wiping after inactive result drainage")
	}
	nextBackend := &rangeScript{
		read: func(context.Context, *v1.FilesystemReadRequest) (*v1.FilesystemReadResult, error) {
			if !bytes.Equal(payload, make([]byte, len(payload))) {
				t.Error("next admitted read began before abandoned file bytes were wiped")
			}
			return &v1.FilesystemReadResult{Data: []byte("current")}, nil
		},
	}
	next := newPreviewOwner(sessionCtx, nextBackend, work)
	defer next.close()
	if err := next.fetch(sessionCtx, &v1.FilesystemReadRequest{Length: 7}); err != nil {
		t.Fatalf("drained request did not release shared admission: %v", err)
	}
}

func TestRapidAbandonedWaitersCannotReleaseOrAccumulateAdmittedRPCs(t *testing.T) {
	t.Parallel()
	work := newRPCGate()
	sessionCtx := t.Context()
	if err := work.acquire(sessionCtx, sessionCtx); err != nil {
		t.Fatal(err)
	}
	const requests = 64
	started := make(chan struct{}, requests)
	finished := make(chan error, requests)
	cancels := make([]context.CancelFunc, 0, requests)
	for range requests {
		ctx, cancel := context.WithCancel(sessionCtx)
		cancels = append(cancels, cancel)
		go func() {
			started <- struct{}{}
			err := work.acquire(ctx, sessionCtx)
			if err == nil {
				work.release()
			}
			finished <- err
		}()
	}
	for range requests {
		receive(t, started)
	}
	for _, cancel := range cancels {
		cancel()
	}
	for range requests {
		if err := receive(t, finished); !errors.Is(err, context.Canceled) {
			t.Fatalf("abandoned queued view entered the RPC gate: %v", err)
		}
	}
	select {
	case work.permit <- struct{}{}:
		work.release()
		t.Fatal("queued view cancellation released another request's admitted ownership")
	default:
	}
	work.release()
	if err := work.acquire(sessionCtx, sessionCtx); err != nil {
		t.Fatalf("latest active view could not enter after old terminal disposal: %v", err)
	}
	work.release()
}

func TestQueuedResourceOwnersSharePaneAdmissionAndCancelBeforeRPC(t *testing.T) {
	t.Parallel()
	work := newRPCGate()
	sessionCtx := t.Context()
	if err := work.acquire(sessionCtx, sessionCtx); err != nil {
		t.Fatal(err)
	}
	defer func() {
		select {
		case <-work.permit:
		default:
		}
	}()
	ctx, cancel := context.WithCancel(sessionCtx)
	defer cancel()
	list := &directoryScript{
		list: func(context.Context, *v1.FilesystemListRequest) (*v1.FilesystemListResult, error) {
			t.Error("abandoned queued directory issued an SDK RPC")
			return &v1.FilesystemListResult{EndOfDirectory: true}, nil
		},
		close: func(context.Context, *v1.FilesystemCloseRequest) error {
			t.Error("unadmitted directory created a native cursor to close")
			return nil
		},
	}
	read := &rangeScript{
		read: func(context.Context, *v1.FilesystemReadRequest) (*v1.FilesystemReadResult, error) {
			t.Error("abandoned queued preview issued an SDK RPC")
			return &v1.FilesystemReadResult{Data: []byte("unexpected content")}, nil
		},
	}
	cursor := testCursorOwner(sessionCtx, t, list, testRoot(), work)
	preview := newPreviewOwner(sessionCtx, read, work)
	finished := make(chan error, 2)
	go func() {
		_, err := cursor.fetch(ctx)
		finished <- err
	}()
	go func() { finished <- preview.fetch(ctx, &v1.FilesystemReadRequest{Length: 8}) }()
	cancel()
	preview.close()
	cleanup := cursor.shutdown(1)
	for range 2 {
		if err := receive(t, finished); !errors.Is(err, context.Canceled) {
			t.Fatalf("queued resource request = %v; want cancellation without admission", err)
		}
	}
	work.release()
	if message, ok := cleanup().(cleanupMsg); !ok || message.err != nil {
		t.Fatalf("unadmitted directory cleanup = %#v", message)
	}
}

func TestDirectoryDisposalDrainsBeforePreviewAdmission(t *testing.T) {
	t.Parallel()
	sessionCtx := t.Context()
	viewCtx, cancel := context.WithCancel(sessionCtx)
	defer cancel()
	work := newRPCGate()
	closing, terminal, disposed := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var terminalOnce sync.Once
	finish := func() { terminalOnce.Do(func() { close(terminal) }) }
	t.Cleanup(finish)
	backend := &directoryScript{
		list: func(context.Context, *v1.FilesystemListRequest) (*v1.FilesystemListResult, error) {
			cancel()
			return &v1.FilesystemListResult{NextCursor: "late-directory-token"}, nil
		},
		close: func(ctx context.Context, request *v1.FilesystemCloseRequest) error {
			if ctx != sessionCtx || request.GetCursor() != "late-directory-token" {
				t.Error("directory disposal lost the live session or returned token")
			}
			close(closing)
			<-terminal
			close(disposed)
			return nil
		},
	}
	directory := testCursorOwner(sessionCtx, t, backend, testRoot(), work)
	listDone := make(chan error, 1)
	go func() {
		_, err := directory.fetch(viewCtx)
		listDone <- err
	}()
	receive(t, closing)
	preview := newPreviewOwner(sessionCtx, &rangeScript{
		read: func(ctx context.Context, _ *v1.FilesystemReadRequest) (*v1.FilesystemReadResult, error) {
			select {
			case <-disposed:
			default:
				t.Error("preview entered before admitted directory disposal drained")
			}
			if ctx != sessionCtx {
				t.Error("preview did not use the live session context")
			}
			return &v1.FilesystemReadResult{Data: []byte("next")}, nil
		},
	}, work)
	defer preview.close()
	readDone := make(chan error, 1)
	go func() { readDone <- preview.fetch(sessionCtx, &v1.FilesystemReadRequest{Length: 4}) }()
	cleanup := directory.shutdown(17)
	closeDone := make(chan tea.Msg, 1)
	go func() { closeDone <- cleanup() }()
	finish()
	if err := receive(t, listDone); !errors.Is(err, context.Canceled) {
		t.Fatalf("abandoned list = %v; want cancellation after cleanup", err)
	}
	if message, ok := receive(t, closeDone).(cleanupMsg); !ok || message.err != nil {
		t.Fatalf("joined directory cleanup = %#v", message)
	}
	if err := receive(t, readDone); err != nil {
		t.Fatalf("preview did not enter after directory cleanup drained: %v", err)
	}
}
