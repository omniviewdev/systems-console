// Package config stores non-secret connection profiles and explicit broker authority.
package config

import (
	"github.com/omniviewdev/systems-broker/pkg/filesystem"
	"github.com/omniviewdev/systems-broker/pkg/packagecontrol"
)

// Version is the supported on-disk configuration schema.
const Version = 1

// Settings contains operator-owned profiles and local artifact locations.
// Passwords, passphrases, private-key contents, and file previews never belong here.
type Settings struct {
	SSHConfig   string   `json:"ssh_config"`
	ArtifactDir string   `json:"artifact_dir"`
	Manifest    string   `json:"manifest"`
	LocalBroker string   `json:"local_broker"`
	Theme       string   `json:"theme"`
	Servers     []Server `json:"servers"`
	Version     int      `json:"version"`
	Mouse       bool     `json:"mouse"`
}

// Server describes one explicit local or SSH target without storing authentication secrets.
// Source and SourceLine identify imported SSH configuration and are not persisted.
type Server struct {
	ID                string                 `json:"id"`
	Name              string                 `json:"name"`
	Host              string                 `json:"host"`
	User              string                 `json:"user"`
	HostKeyAlias      string                 `json:"host_key_alias"`
	AgentSocket       string                 `json:"agent_socket"`
	Broker            string                 `json:"broker"`
	Source            string                 `json:"-"`
	PackageManagement packagecontrol.Policy  `json:"package_management,omitzero"`
	FilesystemRoots   []filesystem.RootGrant `json:"filesystem_roots"`
	ServiceGrants     []ServiceGrant         `json:"service_grants"`
	IdentityFiles     []string               `json:"identity_files"`
	CertificateFiles  []string               `json:"certificate_files"`
	KnownHostsFiles   []string               `json:"known_hosts_files"`
	ProxyJump         []string               `json:"proxy_jump"`
	SourceLine        int                    `json:"-"`
	Port              uint16                 `json:"port"`
	IdentitiesOnly    bool                   `json:"identities_only"`
	Local             bool                   `json:"local"`
	ProcessControl    bool                   `json:"process_control"`
	// The following grants are independent and default off. None implies another,
	// and process_control never implies any of them.
	ProcessDetail    bool `json:"process_detail"`
	ProcessInventory bool `json:"process_inventory"`
	ServiceProcesses bool `json:"service_processes"`
	Logs             bool `json:"logs"`
	DeviceDetails    bool `json:"device_details"`
}

// ServiceGrant authorizes listed unit names and actions in one native manager scope.
// Empty grants authorize no service mutation. Process control does not imply this grant.
type ServiceGrant struct {
	Manager string   `json:"manager"`
	Scope   string   `json:"scope"`
	Units   []string `json:"units"`
	Actions []string `json:"actions"`
}
