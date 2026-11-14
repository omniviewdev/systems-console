package files

import (
	"context"
	"errors"
	"sync"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
)

// cursorOwner is a synchronized native resource, not presentation state. It keeps
// the sole current token even between command completion and message delivery.
// An abandoned in-flight rotation disposes its returned token before it finishes.
type cursorOwner struct {
	api        directoryAPI
	sessionCtx context.Context
	closeErr   error
	work       *rpcGate
	root       *v1.FilesystemRootRef
	closeDone  chan struct{}
	cursor     string
	mu         sync.Mutex
	busy       bool
	closed     bool
}

func newCursorOwner(
	sessionCtx context.Context, api directoryAPI, root *v1.FilesystemRootRef, work *rpcGate,
) *cursorOwner {
	return &cursorOwner{api: api, sessionCtx: sessionCtx, root: copyRoot(root), work: work}
}

func (owner *cursorOwner) fetch(ctx context.Context, request *v1.FilesystemListRequest) (pageData, error) {
	if err := owner.work.acquire(ctx, owner.sessionCtx); err != nil {
		return pageData{}, err
	}
	defer owner.work.release()
	owner.mu.Lock()
	if owner.closed || owner.busy || ctx.Err() != nil {
		owner.mu.Unlock()
		return pageData{}, context.Canceled
	}
	owner.busy = true
	request.Cursor = owner.cursor
	previous := owner.cursor
	owner.mu.Unlock()

	result, err := owner.api.FilesystemList(owner.sessionCtx, request)
	owner.mu.Lock()
	if result != nil {
		owner.cursor = result.GetNextCursor()
	} else {
		owner.cursor = previous
	}
	if err == nil && result == nil {
		err = errors.New("filesystem list returned no page")
	}
	abandoned := owner.closed || ctx.Err() != nil || err != nil
	if !abandoned {
		owner.busy = false
		owner.mu.Unlock()
		return pageData{entries: result.GetEntries(), eof: result.GetEndOfDirectory()}, nil
	}
	if !owner.closed {
		owner.closed = true
		owner.closeDone = make(chan struct{})
	}
	cursor := owner.cursor
	owner.cursor = ""
	owner.mu.Unlock()

	closeErr := owner.closeCursor(cursor)
	owner.finishClose(closeErr)
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		err = context.Canceled
	}
	return pageData{}, err
}

// shutdown marks the owner abandoned immediately. Its command waits for any
// rotation and disposal, allowing navigation to start only after old ownership
// ends. Disposal uses the still-live session context, never the canceled view.
func (owner *cursorOwner) shutdown(sessionEpoch uint64) tea.Cmd {
	owner.mu.Lock()
	if owner.closed {
		done := owner.closeDone
		owner.mu.Unlock()
		return owner.waitClosed(done, sessionEpoch)
	}
	owner.closed = true
	owner.closeDone = make(chan struct{})
	done := owner.closeDone
	if owner.busy {
		owner.mu.Unlock()
		return owner.waitClosed(done, sessionEpoch)
	}
	cursor := owner.cursor
	owner.cursor = ""
	if cursor == "" {
		close(owner.closeDone)
		owner.mu.Unlock()
		return nil
	}
	owner.mu.Unlock()
	return func() tea.Msg {
		err := owner.dispose(cursor)
		owner.finishClose(err)
		return cleanupMsg{session: sessionEpoch, err: err}
	}
}

func (owner *cursorOwner) waitClosed(done <-chan struct{}, sessionEpoch uint64) tea.Cmd {
	return func() tea.Msg {
		<-done
		owner.mu.Lock()
		err := owner.closeErr
		owner.mu.Unlock()
		return cleanupMsg{session: sessionEpoch, err: err}
	}
}

func (owner *cursorOwner) finishClose(err error) {
	owner.mu.Lock()
	owner.closeErr = err
	owner.busy = false
	close(owner.closeDone)
	owner.mu.Unlock()
}

func (owner *cursorOwner) dispose(cursor string) error {
	if cursor == "" {
		return nil
	}
	if err := owner.work.acquire(owner.sessionCtx, owner.sessionCtx); err != nil {
		return err
	}
	defer owner.work.release()
	return owner.closeCursor(cursor)
}

func (owner *cursorOwner) closeCursor(cursor string) error {
	if cursor == "" {
		return nil
	}
	return owner.api.FilesystemClose(owner.sessionCtx, &v1.FilesystemCloseRequest{Root: owner.root, Cursor: cursor})
}
