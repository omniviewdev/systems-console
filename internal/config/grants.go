package config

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

// LaunchGrants lists every broker launch permission the console can grant. A permission the
// console deliberately never grants belongs in the coverage test's ignore list, with a reason.
func LaunchGrants() []LaunchGrant {
	return []LaunchGrant{
		{Broker: "AllowProcessControl", Profile: "process_control", Flag: "process-control"},
		{Broker: "AllowProcessDetail", Profile: "process_detail", Flag: "process-detail"},
		{Broker: "AllowProcessInventory", Profile: "process_inventory", Flag: "process-inventory"},
		{Broker: "AllowServiceProcesses", Profile: "service_processes", Flag: "service-processes"},
		{Broker: "AllowLogs", Profile: "logs", Flag: "logs"},
		{Broker: "AllowDeviceDetails", Profile: "device_details", Flag: "device-details"},
		{Broker: "AllowDriveTopology", Profile: "drive_topology", Flag: "drive-topology"},
		{
			Broker: "AllowEnclosureQueries", Profile: "enclosure_queries", Flag: "enclosure-queries",
			Requires: "drive_topology",
		},
	}
}
