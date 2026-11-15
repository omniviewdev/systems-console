package files

import (
	"context"

	"github.com/omniviewdev/systems-broker/pkg/client"
)

// rpcGate belongs to the pane, not a view. One admitted filesystem resource RPC
// may run across navigation; abandoned queued requests leave without admission.
// The permit stays charged until the SDK terminal response and owned cleanup.
// Only session termination cancels an admitted list/read, since canceling an SDK
// unary call can discard a decoded rotating token or file payload before return.
type rpcGate struct {
	permit chan struct{}
}

func newRPCGate() *rpcGate {
	return &rpcGate{permit: make(chan struct{}, 1)}
}

func (gate *rpcGate) acquire(abandoned, session context.Context) error {
	if err := abandoned.Err(); err != nil {
		return err
	}
	if err := session.Err(); err != nil {
		return err
	}
	select {
	case gate.permit <- struct{}{}:
	case <-abandoned.Done():
		return abandoned.Err()
	case <-session.Done():
		return session.Err()
	}
	if err := abandoned.Err(); err != nil {
		gate.release()
		return err
	}
	if err := session.Err(); err != nil {
		gate.release()
		return err
	}
	return nil
}

func (gate *rpcGate) release() {
	<-gate.permit
}

func fetchPreview(
	ctx, sessionCtx context.Context, work *rpcGate, preview *client.FilesystemPreview,
) error {
	if err := work.acquire(ctx, sessionCtx); err != nil {
		preview.Abandon()
		return err
	}
	defer work.release()
	if err := preview.Fetch(ctx); err != nil {
		preview.Abandon()
		return err
	}
	return nil
}
