package session

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"

	"github.com/omniviewdev/systems-broker/pkg/bootstrap"
	"github.com/omniviewdev/systems-broker/pkg/client"
	"github.com/omniviewdev/systems-broker/pkg/servicecontrol"
	"golang.org/x/crypto/ssh"

	"github.com/omniviewdev/systems-console/internal/config"
	"github.com/omniviewdev/systems-console/internal/sshauth"
)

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
	if len(s.server.ProxyJump) > maxProxyHops {
		return fmt.Errorf("session: ProxyJump supports at most %d hops", maxProxyHops)
	}
	artifacts, err := resolveArtifacts(s.ctx, settings)
	if err != nil {
		return err
	}
	hops, err := resolveJumps(s.ctx, settings.sshConfig, s.server.ProxyJump)
	if err != nil {
		return err
	}
	s.auth = make([]io.Closer, 0, len(hops)+1)
	s.route = &sshRoute{
		hops: make([]sshHop, 0, len(hops)), clients: make([]*ssh.Client, 0, len(hops)),
		channels: make([]net.Conn, 0, len(hops)),
	}
	for _, hop := range hops {
		sshConfig, buildErr := s.buildAuthentication(hop, prompter)
		if buildErr != nil {
			return fmt.Errorf("session: ProxyJump %q authentication: %w", hop.Name, buildErr)
		}
		s.route.hops = append(s.route.hops, sshHop{server: hop, config: sshConfig})
	}
	sshConfig, err := s.buildAuthentication(s.server, prompter)
	if err != nil {
		return fmt.Errorf("session: target SSH authentication: %w", err)
	}
	options := bootstrap.Options{
		Address: serverAddress(s.server), SSHConfig: sshConfig,
		Manifest: artifacts.manifest, ArtifactDir: artifacts.directory,
		FilesystemRoots: s.server.FilesystemRoots, ServiceGrants: grants,
		PackageManagement:     s.server.PackageManagement,
		AllowProcessControl:   s.server.ProcessControl,
		AllowProcessDetail:    s.server.ProcessDetail,
		AllowProcessInventory: s.server.ProcessInventory,
		AllowServiceProcesses: s.server.ServiceProcesses,
		AllowLogs:             s.server.Logs,
		AllowDeviceDetails:    s.server.DeviceDetails,
		BootstrapTimeout:      bootstrapTimeout, CleanupTimeout: cleanupTimeout,
		DialContext: s.route.dialContext,
	}
	s.broker, err = client.Remote(s.ctx, &options)
	if errors.Is(err, os.ErrNotExist) {
		return artifactError(artifacts.directory, err)
	}
	return err
}

func (s *Session) buildAuthentication(server *config.Server, prompter sshauth.Prompter) (*ssh.ClientConfig, error) {
	sshConfig, closer, err := sshauth.Build(s.ctx, server, prompter)
	if err != nil {
		return nil, err
	}
	if closer != nil {
		s.auth = append(s.auth, closer)
	}
	return sshConfig, nil
}
