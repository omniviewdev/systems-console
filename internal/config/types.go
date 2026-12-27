// Package config stores non-secret connection profiles and explicit broker authority.
package config

import (
	"github.com/omniviewdev/systems-broker/pkg/filesystem"
	"github.com/omniviewdev/systems-broker/pkg/packagecontrol"
	"github.com/omniviewdev/systems-broker/pkg/sshtarget"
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
	// Tuning carries algorithm and known-hosts settings imported from an SSH configuration
	// alias. A saved profile has none; they are never written to the configuration file.
	Tuning       *SSHTuning `json:"-"`
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	Host         string     `json:"host"`
	User         string     `json:"user"`
	HostKeyAlias string     `json:"host_key_alias"`
	AgentSocket  string     `json:"agent_socket"`
	Broker       string     `json:"broker"`
	Source       string     `json:"-"`
	// CollectionGrants is the absolute path of a collection grants file in the broker's format. It lists the
	// local sources, owners and data classes that collection policies of a session may read. Empty grants
	// nothing; the console never writes or widens such a file.
	CollectionGrants  string                 `json:"collection_grants"`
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
	// DriveTopology lets the broker list block topology, physical drives with serial numbers and
	// WWNs, enclosures and slots from sysfs. It sends no command to any device.
	DriveTopology bool `json:"drive_topology"`
	// EnclosureQueries also lets the broker send read-only SES diagnostic commands to enclosure
	// processors. Some enclosure modules are reported to reset on them. It requires DriveTopology
	// and is never turned on by the console itself.
	EnclosureQueries bool `json:"enclosure_queries"`
	// ResourceGroups lets the console read Linux cgroup v2 groups below a root you choose.
	// The broker has no launch grant for it; the console reads nothing without this field.
	ResourceGroups bool `json:"resource_groups"`
}

// SSHTuning holds the negotiation settings of an imported SSH alias.
type SSHTuning struct {
	Ciphers               []string
	MACs                  []string
	KeyExchanges          []string
	HostKeyAlgorithms     []string
	PublicKeyAlgorithms   []string
	CASignatureAlgorithms []string
	RequiredRSASize       int
	HashKnownHosts        bool
}

// Target returns the shared SSH target for this profile. Nil lists select the standard
// OpenSSH defaults and non-nil empty lists select none, exactly as the profile stores them.
func (s *Server) Target() *sshtarget.Target {
	tuning := s.Tuning
	if tuning == nil {
		tuning = &SSHTuning{}
	}
	return &sshtarget.Target{
		ID: s.ID, Name: s.Name, Host: s.Host, User: s.User, HostKeyAlias: s.HostKeyAlias,
		AgentSocket: s.AgentSocket, Source: s.Source, IdentityFiles: s.IdentityFiles,
		CertificateFiles: s.CertificateFiles, KnownHostsFiles: s.KnownHostsFiles, ProxyJump: s.ProxyJump,
		SourceLine: s.SourceLine, Port: s.Port, IdentitiesOnly: s.IdentitiesOnly,
		Ciphers: tuning.Ciphers, MACs: tuning.MACs, KeyExchanges: tuning.KeyExchanges,
		HostKeyAlgorithms: tuning.HostKeyAlgorithms, PublicKeyAlgorithms: tuning.PublicKeyAlgorithms,
		CASignatureAlgorithms: tuning.CASignatureAlgorithms, RequiredRSASize: tuning.RequiredRSASize,
		HashKnownHosts: tuning.HashKnownHosts,
	}
}

// FromTarget converts a resolved SSH alias into a connectable profile with no authority grants.
func FromTarget(t *sshtarget.Target) Server {
	return Server{
		ID: t.ID, Name: t.Name, Host: t.Host, User: t.User, HostKeyAlias: t.HostKeyAlias,
		AgentSocket: t.AgentSocket, Source: t.Source, IdentityFiles: t.IdentityFiles,
		CertificateFiles: t.CertificateFiles, KnownHostsFiles: t.KnownHostsFiles, ProxyJump: t.ProxyJump,
		SourceLine: t.SourceLine, Port: t.Port, IdentitiesOnly: t.IdentitiesOnly,
		Tuning: &SSHTuning{
			Ciphers: t.Ciphers, MACs: t.MACs, KeyExchanges: t.KeyExchanges,
			HostKeyAlgorithms: t.HostKeyAlgorithms, PublicKeyAlgorithms: t.PublicKeyAlgorithms,
			CASignatureAlgorithms: t.CASignatureAlgorithms, RequiredRSASize: t.RequiredRSASize,
			HashKnownHosts: t.HashKnownHosts,
		},
	}
}

// ServiceGrant authorizes listed unit names and actions in one native manager scope.
// Empty grants authorize no service mutation. Process control does not imply this grant.
type ServiceGrant struct {
	Manager string   `json:"manager"`
	Scope   string   `json:"scope"`
	Units   []string `json:"units"`
	Actions []string `json:"actions"`
}
