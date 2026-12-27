package pane

const (
	viewDisks      = "Disks"
	viewDrives     = "Drives"
	viewZFS        = "ZFS"
	viewGroups     = "Groups"
	viewLogs       = "Logs"
	viewPolicies   = "Policies (load, validate, unload; grant)"
	nameFilesystem = "filesystem"
)

// RecordView names where the console presents one Broker Record.value alternative.
// View is the subview or table within the destination, not a free-form note.
type RecordView struct {
	View string
	Pane ID
}

// RecordViews maps every presented Record.value alternative, by its protobuf field name,
// to its console view. An alternative that is deliberately not shown must instead appear
// with a reason in the coverage test's ignore list; the test fails when neither exists.
func RecordViews() map[string]RecordView {
	return map[string]RecordView{
		"process":           {Pane: Processes, View: "Tree and selected inspector"},
		"host":              {Pane: Overview, View: "Summary, CPUs, Memory, Pressure"},
		"physical_drive":    {Pane: Overview, View: viewDrives},
		"enclosure":         {Pane: Overview, View: viewDrives},
		"drive_slot":        {Pane: Overview, View: viewDrives},
		"zfs_pool":          {Pane: Overview, View: viewZFS},
		"zfs_arc":           {Pane: Overview, View: viewZFS},
		"sensor":            {Pane: Overview, View: "Sensors"},
		nameFilesystem:      {Pane: Overview, View: "Mounts"},
		"disk":              {Pane: Overview, View: viewDisks},
		"disk_details":      {Pane: Overview, View: "Disks (selected device details, joined by name)"},
		"interface":         {Pane: Network, View: "Interfaces"},
		"interface_details": {Pane: Network, View: "Interfaces (selected link details, joined by index and name)"},
		"route":             {Pane: Network, View: "Routes"},
		"neighbor":          {Pane: Network, View: "Neighbors"},
		"socket":            {Pane: Network, View: "Sockets"},
		"identity":          {Pane: Identity, View: "Users, Groups, Context"},
		"service":           {Pane: Services, View: "Services list"},
		"resource_group":    {Pane: Overview, View: viewGroups},
		"service_unit":      {Pane: Services, View: "Units list (services and timers)"},
		"capability":        {Pane: Capabilities, View: "Probes, Fields, Runtime"},
		"diagnostics":       {Pane: Diagnostics, View: "Health"},
		"installed_package": {Pane: Packages, View: "Installed"},
		"package_provider":  {Pane: Packages, View: "Providers"},
		"payload":           {Pane: Capabilities, View: "Policy records (columns from the record type's schema)"},
	}
}

// ProbeViews maps every probe ID a broker advertises in its capability list to the view that
// consumes it. A probe the console deliberately never reads belongs in the coverage test's ignore
// list with a reason. Probe IDs the broker only registers under a launch grant (for example
// host.disk-details and network.interface-details) are listed too. The policy.<name>.<type> probes a
// loaded collection policy registers are shown by Capabilities › Policy records.
func ProbeViews() map[string]RecordView {
	return map[string]RecordView{
		"capabilities":              {Pane: Capabilities, View: "Probes, Fields, Runtime"},
		"collection.policy":         {Pane: Capabilities, View: viewPolicies},
		"diagnostics":               {Pane: Diagnostics, View: "Health, History"},
		nameFilesystem:              {Pane: Files, View: "Roots, directories, previews"},
		"filesystem.observe":        {Pane: Files, View: "Observation hints and Live names"},
		"host.metrics":              {Pane: Overview, View: "Summary, CPUs, Memory, Pressure"},
		"host.filesystems":          {Pane: Overview, View: "Mounts"},
		"host.disks":                {Pane: Overview, View: viewDisks},
		"host.disk-details":         {Pane: Overview, View: "Disks (device details)"},
		"host.drive-topology":       {Pane: Overview, View: viewDrives},
		"host.zfs":                  {Pane: Overview, View: viewZFS},
		"host.sensors":              {Pane: Overview, View: "Sensors"},
		"identity.current":          {Pane: Identity, View: "Context"},
		"identity.groups":           {Pane: Identity, View: viewGroups},
		"identity.users":            {Pane: Identity, View: "Users"},
		"native.logs":               {Pane: Diagnostics, View: viewLogs},
		"network.interfaces":        {Pane: Network, View: "Interfaces"},
		"network.interface-details": {Pane: Network, View: "Interfaces (device details)"},
		"network.neighbors":         {Pane: Network, View: "Neighbors"},
		"network.routes":            {Pane: Network, View: "Routes"},
		"network.sockets":           {Pane: Network, View: "Sockets"},
		"resource-groups":           {Pane: Overview, View: viewGroups},
		"packages":                  {Pane: Packages, View: "Installed"},
		"packages.management":       {Pane: Packages, View: "Available, Updates, Jobs"},
		"packages.providers":        {Pane: Packages, View: "Providers"},
		"process-detail":            {Pane: Processes, View: "Selected process detail"},
		"process-inventory":         {Pane: Processes, View: "Open files, connections, threads"},
		"process.control":           {Pane: Processes, View: "TERM and KILL confirmation"},
		"processes":                 {Pane: Processes, View: "Tree and selected inspector"},
		"service-processes":         {Pane: Services, View: "Service process membership"},
		"service-units":             {Pane: Services, View: "Units list"},
		"service.control":           {Pane: Services, View: "Granted actions"},
		"services":                  {Pane: Services, View: "Services list"},
	}
}

// BatchResultViews maps every typed result a Batch can carry, other than records and metadata, to
// the view that presents it.
func BatchResultViews() map[string]RecordView {
	return map[string]RecordView{
		nameFilesystem:           {Pane: Files, View: "Roots, directories, previews"},
		"filesystem_observation": {Pane: Files, View: "Observation hints and Live names"},
		"service_control":        {Pane: Services, View: "Inspection and confirmed actions"},
		"package_management":     {Pane: Packages, View: "Available, Updates, Jobs"},
		"process_detail":         {Pane: Processes, View: "Selected process detail"},
		"process_inventory":      {Pane: Processes, View: "Open files, connections, threads"},
		"service_processes":      {Pane: Services, View: "Service process membership"},
		"log_sources":            {Pane: Diagnostics, View: viewLogs},
		"logs":                   {Pane: Diagnostics, View: viewLogs},
		"log_history":            {Pane: Diagnostics, View: viewLogs},
		"io_pressure":            {Pane: Overview, View: viewDisks},
		"collection_policy":      {Pane: Capabilities, View: viewPolicies},
	}
}
