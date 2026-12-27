package config

import (
	"strings"
	"unicode"
)

// Profile fields of the launch grants.
const (
	profileProcessControl   = "process_control"
	profileProcessDetail    = "process_detail"
	profileProcessInventory = "process_inventory"
	profileServiceProcesses = "service_processes"
	profileLogs             = "logs"
	profileDeviceDetails    = "device_details"
	profileDriveTopology    = "drive_topology"
	profileEnclosureQueries = "enclosure_queries"
)

// LaunchGrant maps one broker launch permission to the console's explicit, default-off
// profile field and command-line flag. Flag is empty when the broker's local launcher
// cannot grant the permission, so only the profile field (SSH targets) exists. Requires names
// the profile field of a grant that must be set too; the console never sets it implicitly.
type LaunchGrant struct {
	Broker   string
	Profile  string
	Flag     string
	Requires string
}

// ConsoleGrant is a default-off profile field and flag that gates a console read the broker has
// no launch permission for. Granting it changes no broker argument.
type ConsoleGrant struct {
	Profile string
	Flag    string
}

// ConsoleGrants lists every console-side grant.
func ConsoleGrants() []ConsoleGrant {
	return []ConsoleGrant{{Profile: "resource_groups", Flag: "resource-groups"}}
}

// BrokerFlag is the broker command-line flag of the permission, such as --allow-drive-topology.
func (g *LaunchGrant) BrokerFlag() string {
	var flag strings.Builder
	flag.WriteString("--allow")
	for _, character := range strings.TrimPrefix(g.Broker, "Allow") {
		if unicode.IsUpper(character) {
			flag.WriteByte('-')
		}
		flag.WriteRune(unicode.ToLower(character))
	}
	return flag.String()
}

// LaunchFlags lists the broker flags of the launch permissions this profile grants.
func (s *Server) LaunchFlags() []string {
	var flags []string
	for _, grant := range LaunchGrants() {
		if s.grants(grant.Profile) {
			flags = append(flags, grant.BrokerFlag())
		}
	}
	return flags
}

// grants reports whether the profile field of one launch grant is set.
func (s *Server) grants(profile string) bool {
	switch profile {
	case profileProcessControl:
		return s.ProcessControl
	case profileProcessDetail:
		return s.ProcessDetail
	case profileProcessInventory:
		return s.ProcessInventory
	case profileServiceProcesses:
		return s.ServiceProcesses
	case profileLogs:
		return s.Logs
	case profileDeviceDetails:
		return s.DeviceDetails
	case profileDriveTopology:
		return s.DriveTopology
	case profileEnclosureQueries:
		return s.EnclosureQueries
	}
	return false
}

// LaunchGrants lists every broker launch permission the console can grant. A permission the
// console deliberately never grants belongs in the coverage test's ignore list, with a reason.
func LaunchGrants() []LaunchGrant {
	return []LaunchGrant{
		{Broker: "AllowProcessControl", Profile: profileProcessControl, Flag: "process-control"},
		{Broker: "AllowProcessDetail", Profile: profileProcessDetail, Flag: "process-detail"},
		{Broker: "AllowProcessInventory", Profile: profileProcessInventory, Flag: "process-inventory"},
		{Broker: "AllowServiceProcesses", Profile: profileServiceProcesses, Flag: "service-processes"},
		{Broker: "AllowLogs", Profile: profileLogs, Flag: "logs"},
		{Broker: "AllowDeviceDetails", Profile: profileDeviceDetails, Flag: "device-details"},
		{Broker: "AllowDriveTopology", Profile: profileDriveTopology, Flag: "drive-topology"},
		{
			Broker: "AllowEnclosureQueries", Profile: profileEnclosureQueries, Flag: "enclosure-queries",
			Requires: profileDriveTopology,
		},
	}
}
