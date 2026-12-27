package session

import (
	"fmt"
	"slices"

	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/servicecontrol"

	"github.com/omniviewdev/systems-console/internal/config"
)

type launchSettings struct {
	sshConfig   string
	artifactDir string
	manifest    string
	localBroker string
}

func snapshotSettings(settings *config.Settings) launchSettings {
	return launchSettings{
		sshConfig: settings.SSHConfig, artifactDir: settings.ArtifactDir,
		manifest: settings.Manifest, localBroker: settings.LocalBroker,
	}
}

func snapshotServer(server *config.Server) *config.Server {
	snapshot := *server
	snapshot.FilesystemRoots = slices.Clone(server.FilesystemRoots)
	snapshot.ServiceGrants = slices.Clone(server.ServiceGrants)
	for index := range snapshot.ServiceGrants {
		snapshot.ServiceGrants[index].Units = slices.Clone(server.ServiceGrants[index].Units)
		snapshot.ServiceGrants[index].Actions = slices.Clone(server.ServiceGrants[index].Actions)
	}
	snapshot.IdentityFiles = slices.Clone(server.IdentityFiles)
	snapshot.CertificateFiles = slices.Clone(server.CertificateFiles)
	snapshot.KnownHostsFiles = slices.Clone(server.KnownHostsFiles)
	snapshot.ProxyJump = slices.Clone(server.ProxyJump)
	if server.Tuning != nil {
		tuning := *server.Tuning
		tuning.Ciphers, tuning.MACs = slices.Clone(tuning.Ciphers), slices.Clone(tuning.MACs)
		tuning.KeyExchanges = slices.Clone(tuning.KeyExchanges)
		tuning.HostKeyAlgorithms = slices.Clone(tuning.HostKeyAlgorithms)
		tuning.PublicKeyAlgorithms = slices.Clone(tuning.PublicKeyAlgorithms)
		tuning.CASignatureAlgorithms = slices.Clone(tuning.CASignatureAlgorithms)
		snapshot.Tuning = &tuning
	}
	return &snapshot
}

func serviceGrants(source []config.ServiceGrant) ([]servicecontrol.Grant, error) {
	grants := make([]servicecontrol.Grant, len(source))
	for index := range source {
		grant := &source[index]
		actions := make([]v1.ServiceControlAction, len(grant.Actions))
		for actionIndex, action := range grant.Actions {
			mapped, err := serviceAction(action)
			if err != nil {
				return nil, fmt.Errorf("session: service grant %d: %w", index+1, err)
			}
			actions[actionIndex] = mapped
		}
		grants[index] = servicecontrol.Grant{
			Manager: grant.Manager, Scope: grant.Scope, Units: grant.Units, Actions: actions,
		}
	}
	if err := servicecontrol.ValidateGrants(grants); err != nil {
		return nil, fmt.Errorf("session: invalid service authority: %w", err)
	}
	return grants, nil
}

func serviceAction(action string) (v1.ServiceControlAction, error) {
	switch action {
	case "start":
		return v1.ServiceControlAction_SERVICE_CONTROL_ACTION_START, nil
	case "stop":
		return v1.ServiceControlAction_SERVICE_CONTROL_ACTION_STOP, nil
	case "restart":
		return v1.ServiceControlAction_SERVICE_CONTROL_ACTION_RESTART, nil
	case "reload":
		return v1.ServiceControlAction_SERVICE_CONTROL_ACTION_RELOAD, nil
	default:
		return v1.ServiceControlAction_SERVICE_CONTROL_ACTION_UNSPECIFIED,
			fmt.Errorf("unknown service action %q; use exact start, stop, restart, or reload", action)
	}
}
