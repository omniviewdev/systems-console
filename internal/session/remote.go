package session

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"

	"github.com/omniviewdev/systems-broker/pkg/bootstrap"
	"github.com/omniviewdev/systems-broker/pkg/client"
	"github.com/omniviewdev/systems-broker/pkg/servicecontrol"
	"github.com/omniviewdev/systems-broker/pkg/sshauth"
	"github.com/omniviewdev/systems-broker/pkg/sshroute"
	"github.com/omniviewdev/systems-broker/pkg/sshtarget"
)

const ownerDigestBytes = 16

func (s *Session) openRemote(
	settings *launchSettings,
	grants []servicecontrol.Grant,
	prompter sshauth.Prompter,
) error {
	if s.server.Host == "" || s.server.Port == 0 {
		return fmt.Errorf("session: SSH host and nonzero port are required: %w", os.ErrInvalid)
	}
	if s.server.Broker != "" {
		return errors.New(
			"session: server.broker overrides only local profiles; configure artifact_dir/manifest for SSH",
		)
	}
	if len(s.server.ProxyJump) > sshroute.MaxHops {
		return fmt.Errorf("session: ProxyJump supports at most %d hops", sshroute.MaxHops)
	}
	artifacts, err := resolveArtifacts(s.ctx, settings)
	if err != nil {
		return err
	}
	route, credentials, err := s.dialRoute(settings, prompter)
	// Credentials own an agent connection and prompt budget only until the handshake ends.
	defer closeCredentials(credentials)
	if err != nil {
		return err
	}
	s.route = route
	options := bootstrap.ExecOptions{
		Open: func(context.Context) (bootstrap.ExecTransport, error) {
			return bootstrap.NewSSHTransport(route.Client()), nil
		},
		OwnerID:  ownerID(s.server.Target()),
		Manifest: artifacts.manifest, ArtifactDir: artifacts.directory,
		FilesystemRoots: s.server.FilesystemRoots, ServiceGrants: grants,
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
		BootstrapTimeout:      bootstrapTimeout, CleanupTimeout: cleanupTimeout,
	}
	stream, err := bootstrap.ConnectExec(s.ctx, &options)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return artifactError(artifacts.directory, err)
		}
		return err
	}
	s.broker, err = client.Dial(s.ctx, stream, client.Options{})
	if err != nil {
		return errors.Join(err, stream.Close())
	}
	return nil
}

// ownerID is the broker's default: a stable digest of the address and user, which isolates stale
// session reconciliation per target.
func ownerID(target *sshtarget.Target) string {
	digest := sha256.Sum256([]byte(target.Address() + "\x00" + target.User))
	return hex.EncodeToString(digest[:ownerDigestBytes])
}

func closeCredentials(credentials []*sshauth.Credentials) {
	for _, held := range credentials {
		_ = held.Close()
	}
}

// dialRoute authenticates every hop of the route with its own host verification and returns the
// connection to the target. The caller closes the returned credentials after the dial.
func (s *Session) dialRoute(
	settings *launchSettings, prompter sshauth.Prompter,
) (*sshroute.Conn, []*sshauth.Credentials, error) {
	jumps, err := sshroute.ResolveJumps(s.ctx, settings.sshConfig, s.server.ProxyJump)
	if err != nil {
		return nil, nil, err
	}
	var credentials []*sshauth.Credentials
	route := sshroute.Route{Jumps: make([]sshroute.Hop, 0, len(jumps))}
	for _, jump := range jumps {
		hop, built, buildErr := s.hop(jump, prompter)
		if built != nil {
			credentials = append(credentials, built)
		}
		if buildErr != nil {
			return nil, credentials, fmt.Errorf("session: ProxyJump %q authentication: %w", jump.Label(), buildErr)
		}
		route.Jumps = append(route.Jumps, hop)
	}
	target := s.server.Target()
	target.ProxyJump = nil // resolved into route.Jumps above
	hop, built, err := s.hop(target, prompter)
	if built != nil {
		credentials = append(credentials, built)
	}
	if err != nil {
		return nil, credentials, fmt.Errorf("session: target SSH authentication: %w", err)
	}
	route.Target = hop
	conn, err := sshroute.Dial(s.ctx, &route)
	return conn, credentials, err
}

func (s *Session) hop(
	target *sshtarget.Target, prompter sshauth.Prompter,
) (sshroute.Hop, *sshauth.Credentials, error) {
	sshConfig, credentials, err := sshauth.Build(s.ctx, target, prompter)
	if err != nil {
		return sshroute.Hop{}, nil, err
	}
	return sshroute.Hop{Target: target, Config: sshConfig, Credentials: credentials}, credentials, nil
}
