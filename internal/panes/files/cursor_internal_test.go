package files

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"

	"github.com/omniviewdev/systems-console/internal/ui"
)

type directoryScript struct {
	filesystemAPI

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

func testCursorOwner(
	sessionCtx context.Context, t *testing.T, api client.FilesystemDirectoryClient,
	root *v1.FilesystemRoot, work *rpcGate,
) *cursorOwner {
	t.Helper()
	target := location{root: root}
	owner, err := newCursorOwner(sessionCtx, api, &v1.FilesystemListRequest{
		Target: target.wire(), Limit: pageEntries,
	}, work)
	if err != nil {
		t.Fatal(err)
	}
	return owner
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
	owner := testCursorOwner(sessionCtx, t, backend, root, newRPCGate())
	root.Reference.Generation = "changed-after-owner-snapshot"
	if _, err := owner.fetch(viewCtx); err != nil {
		t.Fatal(err)
	}
	rotation := make(chan error, 1)
	go func() {
		_, err := owner.fetch(viewCtx)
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
	if rpcCtx := receive(t, rpcContext); rpcCtx.Err() != nil || rpcCtx != sessionCtx {
		t.Errorf("view abandonment canceled or replaced the admitted session RPC context: %v", rpcCtx.Err())
	}
	finished := make(chan tea.Msg, 1)
	go func() { finished <- cleanup() }()
	select {
	case result := <-finished:
		t.Fatalf("cleanup finished before the admitted rotation drained: %#v", result)
	default:
	}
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
	owner := testCursorOwner(t.Context(), t, backend, testRoot(), newRPCGate())
	page, err := owner.fetch(ctx)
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
	oldOwner := testCursorOwner(t.Context(), t, backend, root, work)
	page, err := oldOwner.fetch(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	currentOwner := testCursorOwner(t.Context(), t, backend, root, work)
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

func TestDirectoryOwnerSnapshotsNativeRequestWithoutEagerRPC(t *testing.T) {
	t.Parallel()
	size := uint64(37)
	calls := 0
	backend := &directoryScript{
		list: func(ctx context.Context, request *v1.FilesystemListRequest) (*v1.FilesystemListResult, error) {
			calls++
			if ctx != t.Context() || request.GetTarget().GetRoot().GetGeneration() != "broker-session" ||
				!bytes.Equal(request.GetTarget().GetPath().GetComponents()[0], []byte{0xfe, 'd'}) ||
				request.GetLimit() != 23 || !request.GetIncludeMetadata() || request.GetCursor() != "" {
				t.Errorf("directory request lost its immutable native inputs: %v", request)
			}
			return &v1.FilesystemListResult{
				EndOfDirectory: true,
				Entries: []*v1.FilesystemEntry{{
					Name: []byte{0xff, 'n'}, DisplayName: "native", AccessibleName: true,
					Type:     v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_REGULAR_FILE,
					Metadata: &v1.FilesystemMetadata{Size: &size},
				}},
			}, nil
		},
		close: func(context.Context, *v1.FilesystemCloseRequest) error {
			t.Error("EOF directory retained a cursor to close")
			return nil
		},
	}
	target := location{root: testRoot(), components: []component{{native: string([]byte{0xfe, 'd'})}}}
	request := &v1.FilesystemListRequest{Target: target.wire(), Limit: 23, IncludeMetadata: true}
	owner, err := newCursorOwner(t.Context(), backend, request, newRPCGate())
	if err != nil {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatal("creating a directory issued a list before the first page command")
	}
	request.Target.Root.Generation = "changed-after-construction"
	request.Target.Path.Components[0][0] = 0
	request.Limit, request.IncludeMetadata = 1, false
	page, err := owner.fetch(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || !page.eof || len(page.entries) != 1 ||
		!bytes.Equal(page.entries[0].GetName(), []byte{0xff, 'n'}) ||
		page.entries[0].GetMetadata().GetSize() != size {
		t.Fatalf("directory page lost native names, metadata or EOF: %#v", page)
	}
	owner.shutdown(1)()
}

func TestAbandonedDirectoryCleanupErrorReachesPane(t *testing.T) {
	t.Parallel()
	viewCtx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cleanupErr := errors.New("native directory cleanup failed")
	closes := 0
	backend := &directoryScript{
		list: func(context.Context, *v1.FilesystemListRequest) (*v1.FilesystemListResult, error) {
			cancel()
			return &v1.FilesystemListResult{NextCursor: "abandoned-token"}, nil
		},
		close: func(context.Context, *v1.FilesystemCloseRequest) error {
			closes++
			return cleanupErr
		},
	}
	owner := testCursorOwner(t.Context(), t, backend, testRoot(), newRPCGate())
	if _, err := owner.fetch(viewCtx); !errors.Is(err, context.Canceled) {
		t.Fatalf("abandoned page = %v; want cancellation", err)
	}
	model := New(ui.NewTheme(true, true))
	model.active, model.sessionEpoch = true, 17
	message := owner.shutdown(17)()
	model.Update(message)
	if !errors.Is(model.cleanupErr, cleanupErr) {
		t.Fatalf("pane cleanup error = %v; want native cleanup failure", model.cleanupErr)
	}
	repeated, ok := owner.shutdown(17)().(cleanupMsg)
	if !ok || !errors.Is(repeated.err, cleanupErr) || closes != 1 {
		t.Fatalf("repeat cleanup changed completion or retried disposal: %#v, closes=%d", repeated, closes)
	}
}
