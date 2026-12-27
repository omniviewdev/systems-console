package observations

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"google.golang.org/protobuf/proto"

	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	maxSelectedDetailLines = 256
	detailValueColumn      = 12
	diagnosticsTitle       = "Diagnostics"
)

type detailTone uint8

const (
	detailNormal detailTone = iota
	detailWarning
	detailDanger
	detailSuccess
	detailHeading
)

type detailLine struct {
	label, value string
	tone         detailTone
	compact      bool
}

type detailText struct {
	lines           []detailLine
	width           int
	clipped         bool
	showDiagnostics bool
}

func (text *detailText) add(label, value string) {
	tone := detailNormal
	if value == "" {
		tone = detailWarning
	}
	text.addTone(label, value, tone)
}

func (text *detailText) measurement(label, value string) {
	tone := detailNormal
	switch value {
	case unknownText, zeroUnknownText, unreportedText, samplingText, absentText, unavailableText,
		invalidNativeText, "unknown (absent)", "incomplete (explicit)":
		tone = detailWarning
	}
	if strings.HasPrefix(value, unavailableText) {
		tone = detailWarning
	}
	text.addTone(label, value, tone)
}

func (text *detailText) addTone(label, value string, tone detailTone) {
	if len(text.lines) >= maxSelectedDetailLines {
		text.clipped = true
		return
	}
	label, value = ui.Safe(label), known(value)
	compact := text.width <= detailValueColumn
	wrapWidth := max(1, text.width-detailValueColumn)
	if compact {
		value = label + ": " + value
		label = ""
		wrapWidth = max(1, text.width)
	}
	for line := range strings.SplitSeq(ansi.Hardwrap(value, wrapWidth, false), "\n") {
		if !text.appendLine(detailLine{label: label, value: line, tone: tone, compact: compact}) {
			return
		}
		label = ""
	}
}

func (text *detailText) diagnostics() bool {
	if !text.showDiagnostics {
		return false
	}
	return text.appendLine(detailLine{value: diagnosticsTitle, tone: detailHeading, compact: true})
}

func (text *detailText) appendLine(line detailLine) bool {
	if len(text.lines) >= maxSelectedDetailLines {
		text.clipped = true
		return false
	}
	text.lines = append(text.lines, line)
	return true
}

func (line *detailLine) render(theme *ui.Theme, width int) string {
	if line.compact {
		style := theme.Text
		switch line.tone {
		case detailWarning:
			style = theme.Warning
		case detailDanger:
			style = theme.Danger
		case detailSuccess:
			style = theme.Success
		case detailHeading:
			style = theme.Heading
		case detailNormal:
		}
		return ui.Clip(style.Render(line.value), width)
	}
	var rendered string
	switch line.tone {
	case detailWarning:
		rendered = ui.DescriptionWarning(theme, line.label, line.value)
	case detailDanger:
		rendered = ui.DescriptionDanger(theme, line.label, line.value)
	case detailSuccess:
		rendered = ui.DescriptionSuccess(theme, line.label, line.value)
	case detailNormal, detailHeading:
		rendered = ui.Description(theme, line.label, line.value)
	}
	return ui.Clip(rendered, width)
}

func (model *Model) detailView(width, height int) string {
	row := model.selected()
	text := detailText{
		width: max(1, width-panelBorderSize), lines: make([]detailLine, 0, maxSelectedDetailLines),
		showDiagnostics: model.detailDiagnostics,
	}
	if row == nil {
		text.addTone("State", model.emptyReason(), model.observationTone())
	} else {
		state := model.badges()
		if state == "" {
			state = "Observed"
		}
		text.addTone("State", state, model.observationTone())
		model.rowDetails(&text, row)
	}
	model.detailProvenance(&text, row)
	if text.clipped {
		text.lines[len(text.lines)-1] = detailLine{
			value: "Detail limit: 256 lines", tone: detailWarning, compact: true,
		}
	}
	visible := max(0, height-panelBorderSize)
	offset := min(max(0, model.detailOffset), max(0, len(text.lines)-visible))
	end := min(len(text.lines), offset+visible)
	title := "Details"
	if model.detailDiagnostics {
		title = diagnosticsTitle
	}
	title += " " + strconv.Itoa(min(offset+1, end)) + "–" +
		strconv.Itoa(end) + "/" + strconv.Itoa(len(text.lines))
	if row != nil {
		title += " · " + detailTitle(row)
	}
	var content strings.Builder
	content.Grow(text.width * (end - offset))
	for index := offset; index < end; index++ {
		if index > offset {
			content.WriteByte('\n')
		}
		content.WriteString(text.lines[index].render(model.theme, text.width))
	}
	return ui.Frame(model.theme, title, content.String(), width, height)
}

func (model *Model) detailProvenance(text *detailText, row *observationRow) {
	if !model.detailDiagnostics {
		return
	}
	if row == nil {
		text.diagnostics()
	} else {
		text.add("Native ID", row.key.resource)
	}
	text.add("Transport", model.status)
	lossTone := detailNormal
	if model.lost > 0 || model.gap {
		lossTone = detailWarning
	}
	text.addTone("Known loss", number(model.lost), lossTone)
	text.add("Resyncs", number(model.resyncs))
	batch := model.metadata
	if row != nil && row.mode == historyRows {
		batch = row.batch
	}
	contextDetails(text, batch)
}

func detailTitle(row *observationRow) string {
	switch row.mode {
	case hostRows:
		return "Host · " + row.metric
	case pressureRows:
		return "Pressure · " + row.metric
	case memoryRows, zfsRows, sensorRows, driveRows:
		return nodeTitle(row)
	case groupRows:
		return "Resource group"
	case cpuRows:
		if row.cpu.GetIndex() == aggregateCPU {
			return "All CPUs"
		}
		return "CPU " + number(uint64(row.cpu.GetIndex()))
	case mountRows:
		return "Mount"
	case diskRows:
		return "Disk"
	case interfaceRows:
		return interfaceLabel
	case routeRows:
		return "Route"
	case neighborRows:
		return "Neighbor"
	case socketRows:
		return "Socket"
	case identityRows:
		if row.record.GetIdentity().GetCurrent() {
			return "Broker credentials"
		}
		if row.record.GetIdentity().GetGroup() {
			return "Group"
		}
		return "User"
	case capabilityRows:
		return "Probe"
	case traceAccessRows:
		return "Trace availability"
	case schemaRows:
		return "Typed field"
	case metadataRows:
		return "Runtime · " + row.metric
	case diagnosticRows:
		return "Health · " + row.metric
	case historyRows:
		return "Diagnostic history"
	case logRows:
		return "Native logs"
	case policyRows, policyRecordRows:
		return policyTitle(row)
	}
	return "Observation"
}

func (model *Model) rowDetails(text *detailText, row *observationRow) {
	switch row.mode {
	case hostRows, pressureRows, memoryRows:
		metricDetails(text, row.metric, model.rows.hostValue(row))
	case zfsRows:
		zfsDetails(text, row.record, &model.health.rates)
	case sensorRows:
		sensorDetails(text, row.record.GetSensor(), model.metadata.GetMetadata().GetObservedUnixNano())
	case driveRows:
		model.driveDetails(text, row)
	case policyRows, policyRecordRows:
		model.policyDetails(text, row)
	case cpuRows:
		cpuDetails(text, row.cpu, row.record.GetHost(), model.cpuRates)
	case mountRows:
		mountDetails(text, row.record.GetFilesystem())
	case diskRows:
		diskDetails(text, row.record.GetDisk(), &model.devices, &model.health.rates)
	case interfaceRows:
		interfaceDetails(text, row.record.GetInterface(), &model.devices, &model.rows)
	case routeRows:
		routeDetails(text, row.record.GetRoute())
	case neighborRows:
		neighborDetails(text, row.record.GetNeighbor())
	case socketRows:
		socketDetails(text, row.record.GetSocket())
	case identityRows:
		identityDetails(text, row.record.GetIdentity())
	case capabilityRows, traceAccessRows:
		capabilityDetails(text, row.record.GetCapability())
	case schemaRows:
		capabilityStatus(text, row.record.GetCapability())
		text.add("Field", row.path)
		text.add("Wire type", fieldType(row.field))
		text.add("Cardinal", row.field.Cardinality().String())
		text.add("Presence", strconv.FormatBool(row.field.HasPresence()))
		if !text.diagnostics() {
			return
		}
		text.add("Message", string(row.field.ContainingMessage().FullName()))
		text.add(
			"Meaning",
			"Wire schema is not a promise of native field availability. Read capability reasons and collection limitations.",
		)
		text.add(
			"Expansion",
			"Expanded to two nested levels; deeper message type names remain visible, not claimed unsupported.",
		)
		capabilityDiagnostics(text, row.record.GetCapability())
	case metadataRows:
		metricDetails(text, row.metric, metadataMetric(row.metric, model.metadata))
	case diagnosticRows:
		metricDetails(text, row.metric, diagnosticMetric(row.metric, row.record.GetDiagnostics()))
	case historyRows:
		historyDetails(text, row.batch)
	case groupRows:
		groupDetails(text, row.record.GetResourceGroup(), model)
	case logRows:
		// The logs view renders its own rows and never builds observation rows.
	}
}

func metricDetails(text *detailText, metric string, value metricValue) {
	text.add("Metric", metric)
	text.measurement("Value", value.text)
	if !text.diagnostics() {
		return
	}
	text.add("Meaning", value.interpretation)
}

func cpuDetails(text *detailText, cpu *v1.CPU, host *v1.Host, rates map[uint32]float64) {
	platform := host.GetOs()
	logical := number(uint64(cpu.GetIndex()))
	if cpu.GetIndex() == aggregateCPU {
		logical = "All visible CPUs"
	}
	text.add("CPU", logical)
	text.measurement("Busy", cpuRate(rates, cpu.GetIndex()))
	laneDetails(text, host, cpu)
	if !text.diagnostics() {
		return
	}
	text.add("Index", number(uint64(cpu.GetIndex())))
	if cpu.GetIndex() == aggregateCPU {
		text.add("Meaning", "Aggregate of visible CPUs; not logical CPU 4294967295")
	}
	text.add(
		"Coverage",
		"Topology comes from a separate native read and can be absent. Reset or wrapped counters invalidate the rate.",
	)
	text.add("Counters", "Cumulative native time, not rates. Scalar zero may be unavailable.")
	text.measurement("User", reportedSeconds(cpu.GetUserNs()))
	text.measurement("System", reportedSeconds(cpu.GetSystemNs()))
	text.measurement("Idle", reportedSeconds(cpu.GetIdleNs()))
	if platform == "linux" {
		text.measurement("Nice", reportedSeconds(cpu.GetNiceNs()))
		text.measurement("I/O wait", reportedSeconds(cpu.GetIowaitNs()))
		text.measurement("IRQ", reportedSeconds(cpu.GetIrqNs()))
		text.measurement("Soft IRQ", reportedSeconds(cpu.GetSoftirqNs()))
		text.measurement("Steal", reportedSeconds(cpu.GetStealNs()))
	} else {
		text.addTone(
			"Other time",
			"Not uniformly available on "+known(
				platform,
			)+"; absent scalar presence cannot prove zero. Read native limitations.",
			detailWarning,
		)
	}
}

func mountDetails(text *detailText, filesystem *v1.Filesystem) {
	text.add("Mount", filesystem.GetMount())
	text.add("Device", filesystem.GetDevice())
	text.add("Type", filesystem.GetType())
	text.measurement("Total", reportedBytes(filesystem.GetTotalBytes()))
	text.measurement("Free", reportedBytes(filesystem.GetFreeBytes()))
	text.measurement("Available", reportedBytes(filesystem.GetAvailableBytes()))
	text.add("Read-only", strconv.FormatBool(filesystem.GetReadOnly()))
	if !text.diagnostics() {
		return
	}
	text.measurement("Inodes", reportedNumber(filesystem.GetTotalInodes()))
	text.measurement("Inode free", reportedNumber(filesystem.GetFreeInodes()))
	text.add(
		"Meaning",
		"Free includes reserved space; available is unprivileged capacity. Zero/unavailable is not distinguished by scalar fields.",
	)
}

func diskDetails(text *detailText, disk *v1.Disk, devices *deviceDetails, health *healthRates) {
	text.add("Device", disk.GetName())
	text.measurement("Read sum", reportedBytes(disk.GetReadBytes()))
	text.measurement("Write sum", reportedBytes(disk.GetWriteBytes()))
	text.measurement("Read ops", reportedNumber(disk.GetReads()))
	text.measurement("Write ops", reportedNumber(disk.GetWrites()))
	text.measurement("Read time", requestTime(disk.ReadTimeNs != nil, disk.GetReadTimeNs()))
	text.measurement("Write time", requestTime(disk.WriteTimeNs != nil, disk.GetWriteTimeNs()))
	text.measurement("In flight", optionalCount(disk.InFlight != nil, disk.GetInFlight()))
	diskHealthDetails(text, disk, health)
	devices.diskFacts(text, disk.GetName())
	if !text.diagnostics() {
		return
	}
	text.add("Timing", timingSource(disk.GetTimingSource()))
	text.add(
		"Meaning",
		"Cumulative native device counters, not rates or per-mount traffic. I/O-time semantics vary by platform.",
	)
	text.measurement("I/O ms", reportedNumber(disk.GetIoTimeMs()))
}

func interfaceDetails(text *detailText, network *v1.Interface, devices *deviceDetails, rows *observationRows) {
	text.add(interfaceLabel, network.GetName())
	if network.GetUp() {
		text.addTone("Admin", "up (not connectivity)", detailSuccess)
	} else {
		text.addTone("Admin", "down / not reported", detailWarning)
	}
	text.measurement("RX total", interfaceCounter(network, network.GetRxBytes()))
	text.measurement("TX total", interfaceCounter(network, network.GetTxBytes()))
	interfaceHealth(text, network)
	rows.linkDetails(text, network)
	devices.linkFacts(text, network)
	if len(network.GetAddresses()) == 0 {
		text.addTone("Addresses", "None reported", detailWarning)
	}
	for _, address := range network.GetAddresses() {
		text.add("Address", address)
		if text.clipped {
			break
		}
	}
	if !text.diagnostics() {
		return
	}
	text.add(
		"Meaning",
		"Administrative up is not proof of connectivity. Counters are cumulative, never rates; native coverage may be partial.",
	)
	text.add("Index", number(uint64(network.GetIndex())))
	text.add(namespaceLabel, network.GetNamespace())
	text.add("Link addr", network.GetHardwareAddress())
	text.measurement("MTU bytes", reportedNumber(uint64(network.GetMtu())))
	text.measurement("RX packets", reportedNumber(network.GetRxPackets()))
	text.measurement("TX packets", reportedNumber(network.GetTxPackets()))
}

func routeDetails(text *detailText, route *v1.Route) {
	text.add("To", route.GetDestination())
	text.add("Gateway", route.GetGateway())
	text.add("Family", route.GetFamily())
	text.measurement(interfaceLabel, reportedNumber(uint64(route.GetInterfaceIndex())))
	if !text.diagnostics() {
		return
	}
	text.add(namespaceLabel, route.GetNamespace())
	text.measurement("Table", reportedNumber(uint64(route.GetTable())))
	text.measurement("Priority", reportedNumber(uint64(route.GetPriority())))
	text.add(
		"Coverage",
		"Collector-visible namespace only. A missing gateway is not proof of no next hop; table/priority zero may be unreported.",
	)
}

func neighborDetails(text *detailText, neighbor *v1.Neighbor) {
	text.add("Address", neighbor.GetAddress())
	text.add("Link addr", neighbor.GetHardwareAddress())
	text.add("State", neighbor.GetState())
	text.measurement(interfaceLabel, reportedNumber(uint64(neighbor.GetInterfaceIndex())))
	if !text.diagnostics() {
		return
	}
	text.add(namespaceLabel, neighbor.GetNamespace())
	text.add(
		"Coverage",
		"Neighbor-cache observation, not active discovery, reachability testing, or all hosts on the network.",
	)
}

func socketDetails(text *detailText, socket *v1.Socket) {
	text.add("Protocol", socket.GetProtocol())
	text.add("Family", socket.GetFamily())
	text.add("Local", endpoint(socket.GetLocalAddress(), socket.GetLocalPort()))
	text.add("Peer", endpoint(socket.GetRemoteAddress(), socket.GetRemotePort()))
	text.add("State", socket.GetState())
	ownerTone := detailNormal
	if !socket.GetOwnershipComplete() {
		ownerTone = detailWarning
	}
	text.addTone("Owners", ownership(socket), ownerTone)
	if !text.diagnostics() {
		return
	}
	text.add(
		"Scan scope",
		"Complete means only the stated visible scan. No observed owners plus incomplete scan means unknown, never unowned.",
	)
	text.add(
		"Lifetime",
		"Endpoint tuples and PIDs alone do not prove socket or process lifetime continuity. No process control is inferred.",
	)
	text.add(namespaceLabel, socket.GetNamespace())
	text.measurement("Inode", reportedNumber(socket.GetInode()))
	text.measurement("Cookie", reportedNumber(socket.GetCookie()))
	for _, owner := range socket.GetOwners() {
		text.add("Owner PID", number(uint64(owner.GetPid())))
		text.add("Start ID", number(owner.GetStartToken()))
		text.add("Host ID", owner.GetHostId())
		text.add("Boot ID", owner.GetBootId())
		text.add(namespaceLabel, owner.GetNamespace())
		if text.clipped {
			break
		}
	}
}

func identityDetails(text *detailText, identity *v1.Identity) {
	kind := "Local user"
	if identity.GetGroup() {
		kind = "Local group"
	}
	if identity.GetCurrent() {
		kind = "Broker credentials"
	}
	text.add("Account", identity.GetName())
	text.add("Kind", kind)
	text.add("Display", identity.GetDisplayName())
	text.add("User ID", identity.GetUserId())
	text.add("Group ID", identity.GetGroupId())
	if identity.GetCurrent() || identity.GetEffectiveUserId() != "" {
		text.add("Effective", identity.GetEffectiveUserId())
	}
	text.add("Home", identity.GetHome())
	text.add("Membership", strconv.Itoa(len(identity.GetMemberIds()))+" observed")
	if !text.diagnostics() {
		return
	}
	text.add("Source", identity.GetSource())
	text.add(
		"Coverage",
		"Only native local accounts and direct local membership are enumerated. NSS, LDAP, and Active Directory are not queried.",
	)
	if identity.GetCurrent() {
		text.add(
			"Context",
			"Real/effective broker credentials, not the SSH client's identity. Numeric IDs are authoritative; names may use cached local enrichment.",
		)
	}
	membership := "Group ID"
	if identity.GetGroup() {
		membership = "Member ID"
	}
	for _, member := range identity.GetMemberIds() {
		text.add(membership, member)
		if text.clipped {
			break
		}
	}
}

func capabilityDetails(text *detailText, capability *v1.Capability) {
	capabilityStatus(text, capability)
	text.add("Probe", capability.GetDescriptor_().GetId())
	text.add("Reason", capability.GetReason())
	text.add("Summary", capability.GetDescriptor_().GetDescription())
	if !text.diagnostics() {
		return
	}
	capabilityDiagnostics(text, capability)
}

func capabilityStatus(text *detailText, capability *v1.Capability) {
	if capability == nil {
		text.addTone("Status", unreportedText, detailWarning)
		return
	}
	tone := detailWarning
	switch capability.GetStatus() {
	case v1.CapabilityStatus_AVAILABLE:
		tone = detailSuccess
	case v1.CapabilityStatus_CAP_PERMISSION_DENIED, v1.CapabilityStatus_CAP_POLICY_DENIED,
		v1.CapabilityStatus_FAILED:
		tone = detailDanger
	case v1.CapabilityStatus_UNSUPPORTED_OS, v1.CapabilityStatus_UNSUPPORTED_KERNEL,
		v1.CapabilityStatus_DISABLED, v1.CapabilityStatus_RESOURCE_LIMIT, v1.CapabilityStatus_DEGRADED,
		v1.CapabilityStatus_CAP_NOT_ASSESSED, v1.CapabilityStatus_CAP_API_MISSING:
	}
	text.addTone("Status", capability.GetStatus().String(), tone)
}

func capabilityDiagnostics(text *detailText, capability *v1.Capability) {
	descriptor := capability.GetDescriptor_()
	text.add("Probe", descriptor.GetId())
	text.add("Version", descriptor.GetVersion())
	text.add("Source", capability.GetSource())
	text.add("Domain", descriptor.GetDomain())
	text.add("Delivery", descriptor.GetMode())
	text.add(
		"Coverage",
		"Probe availability does not prove every native field or resource is visible. Fields tab shows actual typed schema, not per-field discovery.",
	)
	text.add("Platforms", strings.Join(descriptor.GetPlatforms(), ", "))
	operations := make([]string, 0, len(descriptor.GetOperations()))
	for _, operation := range descriptor.GetOperations() {
		operations = append(operations, operation.String())
	}
	text.add("Operations", strings.Join(operations, ", "))
	operationCapabilityDetails(text, descriptor, capability)
	text.add("Default on", strconv.FormatBool(descriptor.GetDefaultEnabled()))
	text.add("Facilities", strings.Join(descriptor.GetFacilities(), "; "))
	text.add("Privileges", strings.Join(descriptor.GetPrivileges(), "; "))
	text.add("Cost", descriptor.GetCost())
	text.add("Sensitive", descriptor.GetSensitivity())
	text.add("Depends on", strings.Join(descriptor.GetDependencies(), "; "))
	text.add("Fallback", descriptor.GetFallback())
	text.add("Authority", "Remediation is not authorization; this inventory does not enable native facilities.")
	text.add("Remedy", capability.GetRemediation())
	for _, requirement := range capability.GetRequirements() {
		text.add("Requires", requirement)
		if text.clipped {
			break
		}
	}
}

func historyDetails(text *detailText, batch *v1.Batch) {
	text.add("Batch", batch.GetKind().String())
	text.add("Sequence", number(batch.GetSequence()))
	text.add("Sync", batch.GetSyncState().String())
	lossTone := detailNormal
	if batch.GetLost() > 0 {
		lossTone = detailWarning
	}
	text.addTone("Batch loss", number(batch.GetLost()), lossTone)
	if !text.diagnostics() {
		return
	}
	text.add(
		"Scope",
		"Broker-retained diagnostic observations only, not a system audit log. A gap is not silently skipped or reconstructed.",
	)
	text.add("Records", strconv.Itoa(len(batch.GetRecords())))
	encodedSize := unknownText
	if size := proto.Size(batch); size >= 0 {
		encodedSize = ui.Bytes(uint64(size))
	}
	text.measurement("Encoded", encodedSize)
	for _, record := range batch.GetRecords() {
		text.add("Record ID", record.GetId())
		if record.GetDiagnostics() == nil {
			continue
		}
		for _, metric := range diagnosticMetrics() {
			value := diagnosticMetric(metric, record.GetDiagnostics())
			text.add("Metric", metric)
			text.measurement("Value", value.text)
			if text.clipped {
				break
			}
		}
		if text.clipped {
			break
		}
	}
}

func contextDetails(text *detailText, batch *v1.Batch) {
	if batch == nil {
		text.addTone("Collection", "Not observed", detailWarning)
		return
	}
	text.add("Instance", batch.GetInstanceId())
	text.add("Generation", batch.GetSourceGeneration())
	text.add("Sequence", number(batch.GetSequence()))
	syncTone := detailWarning
	switch batch.GetSyncState() {
	case v1.SyncState_SYNCHRONIZED:
		syncTone = detailNormal
	case v1.SyncState_PARTIAL, v1.SyncState_GAP_DETECTED, v1.SyncState_SYNC_RESYNC_REQUIRED:
	}
	text.addTone("Sync", batch.GetSyncState().String(), syncTone)
	lossTone := detailNormal
	if batch.GetLost() > 0 {
		lossTone = detailWarning
	}
	text.addTone("Batch loss", number(batch.GetLost()), lossTone)
	metadata := batch.GetMetadata()
	text.add("Source", metadata.GetSource())
	text.add("Delivery", batch.GetSourceType())
	text.add("Host ID", metadata.GetHostId())
	text.add("Boot ID", metadata.GetBootId())
	text.add(namespaceLabel, metadata.GetNamespace())
	text.add("Observed", wallTime(metadata.GetObservedUnixNano()))
	text.add("Started", wallTime(batch.GetCollectionStartUnixNano()))
	text.add("Ended", wallTime(batch.GetCollectionEndUnixNano()))
	text.measurement("Enumerated", enumeration(metadata))
	if metadata.GetPartial() || batch.GetSyncState() == v1.SyncState_PARTIAL {
		text.addTone("Visibility", "Partial", detailWarning)
	} else {
		text.add("Visibility", "No partial flag; not proof of complete visibility")
	}
	for _, limitation := range metadata.GetLimitations() {
		text.addTone("Limitation", limitation, detailWarning)
		if text.clipped {
			break
		}
	}
	text.add(
		"Presence",
		"Non-optional scalar zero cannot distinguish unavailable from zero. Optional load/RSS/CPU fields use explicit presence; zero is displayed only when present.",
	)
}
