package files

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/ui"
)

type directoryScript struct {
	list  func(context.Context, *v1.FilesystemListRequest) (*v1.FilesystemListResult, error)
	close func(context.Context, *v1.FilesystemCloseRequest) error
}

func (script *directoryScript) FilesystemList(
	ctx context.Context, request *v1.FilesystemListRequest,
) (*v1.FilesystemListResult, error) {
	return script.list(ctx, request)
}

func (script *directoryScript) FilesystemClose(ctx context.Context, request *v1.FilesystemCloseRequest) error {
	return script.close(ctx, request)
}

func testRoot() *v1.FilesystemRoot {
	return &v1.FilesystemRoot{
		Reference:          &v1.FilesystemRootRef{Id: "explicit", Generation: "broker-session"},
		NameEncoding:       v1.FilesystemNameEncoding_FILESYSTEM_NAME_ENCODING_POSIX_BYTES,
		ContentReadAllowed: true, ContentReadSupported: true, Source: "native",
	}
}

func receive[T any](t *testing.T, values <-chan T) T {
	t.Helper()
	select {
	case value := <-values:
		return value
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for native resource ownership to settle")
		var zero T
		return zero
	}
}

func rotatingDirectoryScript(
	sessionCtx context.Context,
	t *testing.T,
	started chan<- struct{},
	release <-chan struct{},
	closed chan<- *v1.FilesystemCloseRequest,
	rpcContext chan<- context.Context,
) *directoryScript {
	t.Helper()
	var calls int
	return &directoryScript{
		list: func(ctx context.Context, request *v1.FilesystemListRequest) (*v1.FilesystemListResult, error) {
			calls++
			if calls == 1 {
				if request.GetCursor() != "" {
					t.Error("first page did not start a fresh iterator")
				}
				return &v1.FilesystemListResult{NextCursor: "cursor-one"}, nil
			}
			if request.GetCursor() != "cursor-one" {
				t.Errorf("continuation = %q; want latest token", request.GetCursor())
			}
			// Model the SDK window after decoding a committed rotating token but
			// before receiving the terminal frame. Canceling ctx discards result.
			result := &v1.FilesystemListResult{NextCursor: "cursor-two"}
			rpcContext <- ctx
			close(started)
			select {
			case <-release:
				return result, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		},
		close: func(ctx context.Context, request *v1.FilesystemCloseRequest) error {
			if ctx.Err() != nil {
				t.Errorf("cleanup inherited canceled view context: %v", ctx.Err())
			}
			if ctx != sessionCtx {
				t.Error("cleanup did not retain the original session lifetime")
			}
			closed <- request
			return nil
		},
	}
}

func TestCloseDuringRotationDisposesLatestUsingSessionContext(t *testing.T) {
	t.Parallel()
	sessionCtx, sessionCancel := context.WithCancel(t.Context())
	defer sessionCancel()
	viewCtx, viewCancel := context.WithCancel(sessionCtx)
	defer viewCancel()
	started, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(unblock)
	closed := make(chan *v1.FilesystemCloseRequest, 2)
	rpcContext := make(chan context.Context, 1)
	backend := rotatingDirectoryScript(sessionCtx, t, started, release, closed, rpcContext)
	root := testRoot()
	owner := newCursorOwner(sessionCtx, backend, root.GetReference(), newRPCGate())
	root.Reference.Generation = "changed-after-owner-snapshot"
	if _, err := owner.fetch(viewCtx, &v1.FilesystemListRequest{Limit: pageEntries}); err != nil {
		t.Fatal(err)
	}
	rotation := make(chan error, 1)
	go func() {
		_, err := owner.fetch(viewCtx, &v1.FilesystemListRequest{Limit: pageEntries})
		rotation <- err
	}()
	receive(t, started)
	model := New(ui.NewTheme(true, true))
	model.active, model.picker = true, false
	model.sessionEpoch = 17
	model.viewCtx, model.viewCancel, model.owner = viewCtx, viewCancel, owner
	cleanup := model.Close()
	if viewCtx.Err() == nil || model.active {
		t.Fatal("Close did not cancel view work immediately")
	}
	if rpcCtx := receive(t, rpcContext); rpcCtx.Err() != nil {
		t.Errorf("view abandonment canceled the admitted SDK call: %v", rpcCtx.Err())
	}
	finished := make(chan tea.Msg, 1)
	go func() { finished <- cleanup() }()
	unblock()
	if err := receive(t, rotation); !errors.Is(err, context.Canceled) {
		t.Fatalf("abandoned rotation = %v; want cancellation", err)
	}
	if result, ok := receive(t, finished).(cleanupMsg); !ok || result.err != nil {
		t.Fatalf("cleanup = %#v", result)
	}
	request := receive(t, closed)
	if request.GetCursor() != "cursor-two" || request.GetRoot().GetGeneration() != "broker-session" {
		t.Fatalf("closed wrong token or mutable root: %v", request)
	}
	if len(closed) != 0 {
		t.Fatal("more than one rotating token was closed")
	}
}

func TestCanceledUndeliveredPageClosesWithoutUpdate(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	closed := make(chan string, 1)
	backend := &directoryScript{
		list: func(context.Context, *v1.FilesystemListRequest) (*v1.FilesystemListResult, error) {
			cancel()
			return &v1.FilesystemListResult{NextCursor: "late-native-result"}, nil
		},
		close: func(cleanupCtx context.Context, request *v1.FilesystemCloseRequest) error {
			if cleanupCtx.Err() != nil {
				t.Error("late result disposal used the canceled request context")
			}
			closed <- request.GetCursor()
			return nil
		},
	}
	owner := newCursorOwner(t.Context(), backend, testRoot().GetReference(), newRPCGate())
	page, err := owner.fetch(ctx, &v1.FilesystemListRequest{Limit: pageEntries})
	if !errors.Is(err, context.Canceled) || len(page.entries) != 0 {
		t.Fatalf("canceled result was exposed: %v, %v", page, err)
	}
	if token := receive(t, closed); token != "late-native-result" {
		t.Fatalf("closed %q; want late result token", token)
	}
}

func TestStaleReturnToSameTargetCannotAdoptOrCloseCurrentCursor(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var closed []string
	backend := &directoryScript{
		list: func(context.Context, *v1.FilesystemListRequest) (*v1.FilesystemListResult, error) {
			return &v1.FilesystemListResult{NextCursor: "old-A-token"}, nil
		},
		close: func(_ context.Context, request *v1.FilesystemCloseRequest) error {
			mu.Lock()
			closed = append(closed, request.GetCursor())
			mu.Unlock()
			return nil
		},
	}
	root := testRoot()
	work := newRPCGate()
	oldOwner := newCursorOwner(t.Context(), backend, root.GetReference(), work)
	page, err := oldOwner.fetch(t.Context(), &v1.FilesystemListRequest{Limit: pageEntries})
	if err != nil {
		t.Fatal(err)
	}
	currentOwner := newCursorOwner(t.Context(), backend, root.GetReference(), work)
	model := New(ui.NewTheme(true, true))
	model.active, model.picker = true, false
	model.sessionEpoch, model.viewEpoch, model.listID = 71, 3, 9
	model.owner = currentOwner
	model.target = &location{root: root}
	cleanup := model.acceptPage(&pageMsg{
		epoch: epoch{session: 71, view: 1, request: 9}, owner: oldOwner, page: page,
	})
	if cleanup == nil {
		t.Fatal("stale page did not return its resource disposal command")
	}
	cleanup()
	if model.owner != currentOwner || model.rows.loaded != 0 || model.pageNumber != 0 {
		t.Fatal("late A result changed the current A view")
	}
	oldOwner.shutdown(71)()
	mu.Lock()
	defer mu.Unlock()
	if len(closed) != 1 || closed[0] != "old-A-token" {
		t.Fatalf("stale disposal closed wrong owner: %v", closed)
	}
}
