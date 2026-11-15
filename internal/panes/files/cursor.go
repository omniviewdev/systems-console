package files

import (
	"context"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"
)

type directoryLifetime interface {
	Abandon()
	Close(context.Context) error
}

// cursorOwner adapts SDK directory ownership to Tea commands and the pane gate.
// Only the SDK retains tokens or coordinates abandonment and cleanup.
type cursorOwner struct {
	sessionCtx context.Context
	directory  directoryLifetime
	native     *client.FilesystemDirectory
	sorted     *client.FilesystemSortedDirectory
	work       *rpcGate
}

func newCursorOwner(
	sessionCtx context.Context, api client.FilesystemDirectoryClient, request *v1.FilesystemListRequest, work *rpcGate,
) (*cursorOwner, error) {
	directory, err := client.NewFilesystemDirectory(sessionCtx, api, request)
	if err != nil {
		return nil, err
	}
	return &cursorOwner{sessionCtx: sessionCtx, directory: directory, native: directory, work: work}, nil
}

func newNameCursorOwner(
	sessionCtx context.Context, api client.FilesystemDirectoryClient, request *v1.FilesystemListRequest, work *rpcGate,
) (*cursorOwner, error) {
	directory, err := client.NewFilesystemSortedDirectory(sessionCtx, api, request, client.FilesystemSortBounds{})
	if err != nil {
		return nil, err
	}
	return &cursorOwner{sessionCtx: sessionCtx, directory: directory, sorted: directory, work: work}, nil
}

func (owner *cursorOwner) fetch(ctx context.Context) (pageData, error) {
	if err := owner.work.acquire(ctx, owner.sessionCtx); err != nil {
		return pageData{}, err
	}
	defer owner.work.release()
	// Next owns any disposal caused by abandonment while this permit is held.
	// The SDK calls the API directly, so cleanup never reacquires the pane gate.
	if owner.sorted != nil {
		result, err := owner.sorted.Next(ctx)
		if err != nil {
			return pageData{}, err
		}
		return pageData{
			entries: result.Entries, total: result.Total, indexBytes: result.IndexBytes, eof: result.EndOfIndex,
		}, nil
	}
	result, err := owner.native.Next(ctx)
	if err != nil {
		return pageData{}, err
	}
	return pageData{entries: result.GetEntries(), eof: result.GetEndOfDirectory()}, nil
}

// shutdown prevents admission synchronously, then joins SDK cleanup under the
// pane gate with the live session context rather than the abandoned view context.
func (owner *cursorOwner) shutdown(sessionEpoch uint64) tea.Cmd {
	owner.directory.Abandon()
	return func() tea.Msg {
		if err := owner.work.acquire(owner.sessionCtx, owner.sessionCtx); err != nil {
			return cleanupMsg{session: sessionEpoch, err: err}
		}
		defer owner.work.release()
		return cleanupMsg{session: sessionEpoch, err: owner.directory.Close(owner.sessionCtx)}
	}
}
