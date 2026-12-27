package config

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/omniviewdev/systems-broker/pkg/filesystem"
	"github.com/omniviewdev/systems-broker/pkg/packagecontrol"
)

const (
	maxServers        = 256
	maxServerIDBytes  = 64
	maxNameBytes      = 256
	maxHostBytes      = 253
	maxUserBytes      = 256
	maxPathBytes      = 4096
	maxSSHFiles       = 64
	maxProxyJumps     = 16
	maxServiceGrants  = 64
	maxServiceUnits   = 64
	maxUnitBytes      = 255
	maxServiceActions = 4
)

// Validate checks portable profile bounds without resolving paths or contacting targets.
// Local broker availability and target-native root semantics are checked when connecting.
func Validate(settings *Settings) error {
	if settings == nil {
		return errors.New("config: settings are required")
	}
	if settings.Version != Version {
		return fmt.Errorf("config: unsupported version %d; expected %d", settings.Version, Version)
	}
	if len(settings.Servers) > maxServers {
		return fmt.Errorf("config: server count exceeds %d", maxServers)
	}
	if settings.Theme != "auto" && settings.Theme != "dark" && settings.Theme != "light" {
		return errors.New("config: theme must be auto, dark, or light")
	}
	if err := validateSettingsPaths(settings); err != nil {
		return err
	}

	seen := make(map[string]struct{}, len(settings.Servers))
	for index := range settings.Servers {
		server := &settings.Servers[index]
		if !validServerID(server.ID) {
			return fmt.Errorf("config: server %d needs a safe identifier of 1-%d bytes", index+1, maxServerIDBytes)
		}
		if _, exists := seen[server.ID]; exists {
			return fmt.Errorf("config: server %d duplicates an earlier identifier", index+1)
		}
		seen[server.ID] = struct{}{}
		if err := validateServer(server); err != nil {
			return fmt.Errorf("config: server %d: %w", index+1, err)
		}
	}

	return nil
}

func validateSettingsPaths(settings *Settings) error {
	paths := [...]struct {
		name  string
		value string
	}{
		{name: "ssh_config", value: settings.SSHConfig},
		{name: "artifact_dir", value: settings.ArtifactDir},
		{name: "manifest", value: settings.Manifest},
		{name: "local_broker", value: settings.LocalBroker},
	}
	for _, path := range paths {
		if !safeText(path.value, maxPathBytes) {
			return fmt.Errorf(
				"config: %s must be valid UTF-8 without controls and at most %d bytes",
				path.name,
				maxPathBytes,
			)
		}
	}

	return nil
}

func validateServer(server *Server) error {
	if server.Name == "" || !safeText(server.Name, maxNameBytes) {
		return fmt.Errorf("name must contain 1-%d safe UTF-8 bytes", maxNameBytes)
	}
	if !safeText(server.Host, maxHostBytes) || strings.ContainsAny(server.Host, " /\\\t") {
		return fmt.Errorf("host must contain at most %d safe host bytes", maxHostBytes)
	}
	if !server.Local && (server.Host == "" || strings.HasPrefix(server.Host, "-")) {
		return errors.New("SSH host is required and must not start with a dash")
	}
	if !safeText(server.User, maxUserBytes) || strings.ContainsAny(server.User, " /\\\t") {
		return fmt.Errorf("user must contain at most %d safe user bytes", maxUserBytes)
	}
	if !server.Local && server.Port == 0 {
		return errors.New("SSH port must be between 1 and 65535")
	}
	if err := validateServerPaths(server); err != nil {
		return err
	}
	if err := filesystem.ValidateGrants(server.FilesystemRoots); err != nil {
		return fmt.Errorf("filesystem_roots: %w", err)
	}
	if err := validateServiceGrants(server.ServiceGrants); err != nil {
		return err
	}
	if server.CollectionGrants != "" && !filepath.IsAbs(server.CollectionGrants) {
		return errors.New("collection_grants must be an absolute path to a grants file")
	}
	if server.EnclosureQueries && !server.DriveTopology {
		return errors.New("enclosure_queries requires drive_topology: SES reads add to the passive drive listing")
	}
	if err := packagecontrol.ValidatePolicy(server.PackageManagement); err != nil {
		return fmt.Errorf("package_management: %w", err)
	}

	return nil
}

func validateServerPaths(server *Server) error {
	paths := [...]struct {
		name  string
		value string
	}{
		{name: "host_key_alias", value: server.HostKeyAlias},
		{name: "agent_socket", value: server.AgentSocket},
		{name: "broker", value: server.Broker},
		{name: "collection_grants", value: server.CollectionGrants},
	}
	for _, path := range paths {
		if !safeText(path.value, maxPathBytes) {
			return fmt.Errorf("%s must be valid UTF-8 without controls and at most %d bytes", path.name, maxPathBytes)
		}
	}
	lists := [...]struct {
		name   string
		values []string
		limit  int
	}{
		{name: "identity_files", values: server.IdentityFiles, limit: maxSSHFiles},
		{name: "certificate_files", values: server.CertificateFiles, limit: maxSSHFiles},
		{name: "known_hosts_files", values: server.KnownHostsFiles, limit: maxSSHFiles},
		{name: "proxy_jump", values: server.ProxyJump, limit: maxProxyJumps},
	}
	for _, list := range lists {
		if len(list.values) > list.limit {
			return fmt.Errorf("%s count exceeds %d", list.name, list.limit)
		}
		for index, value := range list.values {
			if value == "" || !safeText(value, maxPathBytes) {
				return fmt.Errorf("%s entry %d needs 1-%d safe UTF-8 bytes", list.name, index+1, maxPathBytes)
			}
		}
	}

	return nil
}

func validateServiceGrants(grants []ServiceGrant) error {
	if len(grants) > maxServiceGrants {
		return fmt.Errorf("service_grants count exceeds %d", maxServiceGrants)
	}
	unitCount := 0
	for index := range grants {
		grant := &grants[index]
		if grant.Manager != "systemd" || grant.Scope != "system" {
			return fmt.Errorf("service_grants entry %d requires manager systemd and scope system", index+1)
		}
		unitCount += len(grant.Units)
		if unitCount > maxServiceUnits {
			return fmt.Errorf("service_grants unit count exceeds %d", maxServiceUnits)
		}
		for unitIndex, unit := range grant.Units {
			if !validUnit(unit) {
				return fmt.Errorf(
					"service_grants entry %d unit %d must be an exact systemd unit name",
					index+1,
					unitIndex+1,
				)
			}
		}
		if len(grant.Actions) > maxServiceActions {
			return fmt.Errorf("service_grants entry %d action count exceeds %d", index+1, maxServiceActions)
		}
		for _, action := range grant.Actions {
			switch action {
			case "start", "stop", "restart", "reload":
			default:
				return fmt.Errorf("service_grants entry %d allows only start, stop, restart, and reload", index+1)
			}
		}
	}

	return nil
}

func validServerID(value string) bool {
	if value == "" || len(value) > maxServerIDBytes {
		return false
	}
	for index := range len(value) {
		character := value[index]
		letterOrDigit := character >= 'a' && character <= 'z' || character >= 'A' && character <= 'Z' ||
			character >= '0' && character <= '9'
		if !letterOrDigit && (index == 0 || character != '.' && character != '_' && character != '-') {
			return false
		}
	}

	return true
}

func safeText(value string, limit int) bool {
	if len(value) > limit || !utf8.ValidString(value) {
		return false
	}
	for _, character := range value {
		if unicode.IsControl(character) || unicode.Is(unicode.Cf, character) {
			return false
		}
	}

	return true
}

func validUnit(value string) bool {
	if value == "" || !safeText(value, maxUnitBytes) || strings.ContainsAny(value, "/*?[]") {
		return false
	}
	separator := strings.LastIndexByte(value, '.')
	if separator <= 0 || separator == len(value)-1 {
		return false
	}
	for index := 0; index < len(value); index++ {
		character := value[index]
		if character == '\\' {
			if index+3 >= len(value) || value[index+1] != 'x' ||
				!hexadecimal(value[index+2]) || !hexadecimal(value[index+3]) {
				return false
			}
			index += 3
			continue
		}
		if (character < 'a' || character > 'z') && (character < 'A' || character > 'Z') &&
			(character < '0' || character > '9') && strings.IndexByte(":_.@-", character) < 0 {
			return false
		}
	}

	return true
}

func hexadecimal(character byte) bool {
	return character >= '0' && character <= '9' || character >= 'a' && character <= 'f' ||
		character >= 'A' && character <= 'F'
}
