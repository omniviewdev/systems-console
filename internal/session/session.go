// Package session owns one broker connection, its explicit authority, and its SSH route.
// Packaged broker checksums provide integrity, not publisher authentication.
package session

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"

	policyv1alpha1 "github.com/omniviewdev/systems-broker/api/policy/v1alpha1"
	"github.com/omniviewdev/systems-broker/pkg/client"
	"github.com/omniviewdev/systems-broker/pkg/filesystem"
	"github.com/omniviewdev/systems-broker/pkg/packagecontrol"
	"github.com/omniviewdev/systems-broker/pkg/servicecontrol"
	"github.com/omniviewdev/systems-broker/pkg/sshroute"

	"github.com/omniviewdev/systems-broker/pkg/sshauth"

	"github.com/omniviewdev/systems-console/internal/config"
)

const (
	bootstrapTimeout = 30 * time.Second
	cleanupTimeout   = 5 * time.Second
	cleanupSlack     = time.Second
	epochBytes       = 8
)

// Session owns a broker, authentication resources, and all ProxyJump transports.
// Its server snapshot is immutable after Open; callers must only read Server's result.
type Session struct {
	ctx       context.Context
	closeErr  error
	cancel    context.CancelFunc
	broker    *client.Client
	server    *config.Server
	route     *sshroute.Conn
	grants    *policyv1alpha1.CollectionGrants
	localDir  string
	epoch     uint64
	closeOnce sync.Once
}

// Open snapshots launch settings before authentication or asynchronous transport work.
// It never downloads artifacts, builds a broker, or accepts an unknown SSH host key.
func Open(
	ctx context.Context,
	settings *config.Settings,
	server *config.Server,
	prompter sshauth.Prompter,
) (*Session, error) {
	if ctx == nil || settings == nil || server == nil {
		return nil, fmt.Errorf("session: context, settings, and server are required: %w", os.ErrInvalid)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	launch := snapshotSettings(settings)
	snapshot := snapshotServer(server)
	if err := filesystem.ValidateGrants(snapshot.FilesystemRoots); err != nil {
		return nil, fmt.Errorf("session: invalid filesystem authority: %w", err)
	}
	if err := packagecontrol.ValidatePolicy(snapshot.PackageManagement); err != nil {
		return nil, fmt.Errorf("session: invalid package management authority: %w", err)
	}
	if snapshot.EnclosureQueries && !snapshot.DriveTopology {
		return nil, errors.New("session: enclosure_queries requires drive_topology")
	}
	grants, err := serviceGrants(snapshot.ServiceGrants)
	if err != nil {
		return nil, err
	}
	epoch, err := newEpoch()
	if err != nil {
		return nil, err
	}
	owned, cancel := context.WithCancel(ctx)
	s := &Session{ctx: owned, cancel: cancel, server: snapshot, epoch: epoch}
	if snapshot.CollectionGrants != "" {
		if s.grants, err = config.LoadCollectionGrants(snapshot.CollectionGrants); err != nil {
			cancel()
			return nil, fmt.Errorf("session: %w", err)
		}
	}
	if snapshot.Local {
		err = s.openLocal(&launch, grants)
	} else {
		err = s.openRemote(&launch, grants, prompter)
	}
	if err == nil {
		err = owned.Err()
	}
	if err != nil {
		return nil, errors.Join(err, s.Close())
	}
	go s.watch()
	return s, nil
}

// Client returns the negotiated broker SDK client owned by this session.
func (s *Session) Client() *client.Client { return s.broker }

// Context is canceled when the session closes or its parent context ends.
func (s *Session) Context() context.Context { return s.ctx }

// Epoch is a nonzero cryptographically random token for rejecting stale results.
func (s *Session) Epoch() uint64 { return s.epoch }

// Server returns the owned immutable launch snapshot; callers must not mutate it.
func (s *Session) Server() *config.Server { return s.server }

// CollectionGrants returns the launch grant of collection policies, or nil when the profile grants none.
// Callers must not mutate it.
func (s *Session) CollectionGrants() *policyv1alpha1.CollectionGrants { return s.grants }

// Close cancels work and releases the broker, authentication handles, and SSH route.
// Repeated or concurrent calls return the same cleanup result.
func (s *Session) Close() error {
	s.closeOnce.Do(func() {
		s.cancel()
		// SDK cleanup gets its normal grace period. A raw socket close also
		// unblocks SSH channels, whose deadline methods are unsupported.
		var force *time.Timer
		if s.route != nil {
			force = time.AfterFunc(cleanupTimeout+cleanupSlack, func() { _ = s.route.Close() })
		}
		if s.broker != nil {
			s.closeErr = errors.Join(s.closeErr, s.broker.Close())
		}
		if force != nil {
			force.Stop()
		}
		if s.route != nil {
			s.closeErr = errors.Join(s.closeErr, s.route.Close())
		}
		if s.localDir != "" {
			s.closeErr = errors.Join(s.closeErr, os.RemoveAll(s.localDir))
		}
	})
	return s.closeErr
}

func (s *Session) watch() {
	<-s.ctx.Done()
	_ = s.Close()
}

func (s *Session) openLocal(settings *launchSettings, grants []servicecontrol.Grant) error {
	executable, err := localBroker(s.ctx, settings, s.server)
	if err != nil {
		return err
	}
	s.localDir = executable.cleanupDir
	s.broker, err = client.Local(s.ctx, executable.path, &client.LocalOptions{
		FilesystemRoots:       s.server.FilesystemRoots,
		ServiceGrants:         grants,
		PackageManagement:     s.server.PackageManagement,
		AllowProcessControl:   s.server.ProcessControl,
		AllowProcessDetail:    s.server.ProcessDetail,
		AllowProcessInventory: s.server.ProcessInventory,
		AllowServiceProcesses: s.server.ServiceProcesses,
		AllowLogs:             s.server.Logs,
		AllowDeviceDetails:    s.server.DeviceDetails,
		AllowDriveTopology:    s.server.DriveTopology,
		AllowEnclosureQueries: s.server.EnclosureQueries,
		CollectionGrants:      s.grants,
	})
	if s.ctx.Err() == nil && endedBeforeHandshake(err) {
		options := "its launch options"
		if flags := s.server.LaunchFlags(); len(flags) != 0 {
			options = strings.Join(flags, " ")
		}
		return fmt.Errorf("session: local broker %q exited before the handshake; it may be older than this "+
			"console and not know %s (the broker SDK discards its error output, so its own reason is not shown): %w",
			executable.path, options, err)
	}
	if err != nil {
		return fmt.Errorf("session: starting local broker %q: %w", executable.path, err)
	}
	return nil
}

// endedBeforeHandshake reports a broker whose output ended, or whose input closed, before it answered the
// handshake: the process exited, for example on a command-line flag it does not know.
func endedBeforeHandshake(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.ErrClosedPipe) ||
		errors.Is(err, os.ErrClosed) ||
		errors.Is(err, syscall.EPIPE)
}

func newEpoch() (uint64, error) {
	var token [epochBytes]byte
	for {
		if _, err := rand.Read(token[:]); err != nil {
			return 0, fmt.Errorf("session: generating connection epoch: %w", err)
		}
		if epoch := binary.LittleEndian.Uint64(token[:]); epoch != 0 {
			return epoch, nil
		}
	}
}
