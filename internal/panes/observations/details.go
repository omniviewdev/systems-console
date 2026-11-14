package observations

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"google.golang.org/protobuf/proto"

	"github.com/omniviewdev/systems-console/internal/ui"
)

const maxSelectedDetailLines = 256

type detailText struct {
	lines   []string
	width   int
	clipped bool
}

func (text *detailText) add(label, value string) {
	if len(text.lines) >= maxSelectedDetailLines {
		text.clipped = true
		return
	}
	wrapped := ansi.Hardwrap(ui.Safe(label)+": "+known(value), max(1, text.width), false)
	for line := range strings.SplitSeq(wrapped, "\n") {
		if len(text.lines) >= maxSelectedDetailLines {
			text.clipped = true
			return
		}
		text.lines = append(text.lines, line)
	}
}

func (model *Model) coverageLine() string {
	batch := model.metadata
	if batch == nil {
		return "Probe " + model.current().probe + " · availability/coverage not yet observed"
	}
	metadata := batch.GetMetadata()
	coverage := "coverage " + enumeration(metadata)
	if metadata.GetPartial() {
		coverage += " · PARTIAL"
	}
	if len(metadata.GetLimitations()) > 0 {
		return coverage + " · " + ui.Safe(metadata.GetLimitations()[0]) + " · enter: all limitations"
	}
	return coverage + " · source " + known(metadata.GetSource()) + " · Σ=cumulative; scalar zero may be unreported"
}

func (model *Model) detailView() string {
	row := model.selected()
	text := detailText{width: model.width, lines: make([]string, 0, maxSelectedDetailLines)}
	if row == nil {
		text.add("Observation", model.emptyReason())
	} else {
		text.add("Selected native ID", row.key.resource)
		model.rowDetails(&text, row)
	}
	contextDetails(&text, model.metadata)
	if text.clipped {
		text.lines[len(text.lines)-1] = "More selected detail text exceeds console 256-line bound."
	}
	height := min(detailLines, max(0, (model.height-frameLines)/detailHeightDivisor))
	if height <= 0 {
		return ""
	}
	offset := min(model.detailOffset, max(0, len(text.lines)-max(1, height-1)))
	end := min(len(text.lines), offset+max(0, height-1))
	lines := make([]string, 0, height)
	lines = append(lines, model.theme.Accent.Render(ui.Clip(
		"Selected details "+strconv.Itoa(
			offset+1,
		)+"–"+strconv.Itoa(
			end,
		)+"/"+strconv.Itoa(
			len(text.lines),
		)+" · [/] scroll",
		model.width,
	)))
	for _, line := range text.lines[offset:end] {
		lines = append(lines, model.theme.Text.Render(ui.Clip(line, model.width)))
	}
	return strings.Join(lines, "\n")
}

func (model *Model) rowDetails(text *detailText, row *observationRow) {
	switch row.mode {
	case hostRows:
		value := hostMetric(row.metric, row.record.GetHost(), model.cpuRates)
		text.add(row.metric, value.text)
		text.add("Interpretation", value.interpretation)
	case cpuRows:
		cpuDetails(text, row.cpu, row.record.GetHost().GetOs(), model.cpuRates)
	case mountRows:
		mountDetails(text, row.record.GetFilesystem())
	case diskRows:
		diskDetails(text, row.record.GetDisk())
	case interfaceRows:
		interfaceDetails(text, row.record.GetInterface())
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
		text.add("Field", row.path)
		text.add("Typed message", string(row.field.ContainingMessage().FullName()))
		text.add("Native wire type", fieldType(row.field))
		text.add("Cardinality", row.field.Cardinality().String())
		text.add("Has explicit presence", strconv.FormatBool(row.field.HasPresence()))
		text.add(
			"Meaning",
			"Wire schema is not a promise of native field availability. Read capability reasons and collection limitations.",
		)
		text.add(
			"Nested schema",
			"Expanded to two nested levels; deeper message type names remain visible, not claimed unsupported.",
		)
		capabilityDetails(text, row.record.GetCapability())
	case metadataRows:
		value := metadataMetric(row.metric, model.metadata)
		text.add(row.metric, value.text)
		text.add("Interpretation", value.interpretation)
	case diagnosticRows:
		value := diagnosticMetric(row.metric, row.record.GetDiagnostics())
		text.add(row.metric, value.text)
		text.add("Interpretation", value.interpretation)
	case historyRows:
		historyDetails(text, row.batch)
	}
}

func cpuDetails(text *detailText, cpu *v1.CPU, platform string, rates map[uint32]float64) {
	text.add("Native logical index", number(uint64(cpu.GetIndex())))
	if cpu.GetIndex() == aggregateCPU {
		text.add("Index meaning", "Aggregate of visible CPUs; not logical CPU 4294967295")
	}
	text.add("Busy fraction since prior sample", cpuRate(rates, cpu.GetIndex()))
	text.add(
		"User / system / idle cumulative",
		seconds(cpu.GetUserNs())+" / "+seconds(cpu.GetSystemNs())+" / "+seconds(cpu.GetIdleNs()),
	)
	if platform == "linux" {
		text.add("Nice / I/O wait cumulative", seconds(cpu.GetNiceNs())+" / "+seconds(cpu.GetIowaitNs()))
		text.add(
			"IRQ / soft IRQ / steal cumulative",
			seconds(cpu.GetIrqNs())+" / "+seconds(cpu.GetSoftirqNs())+" / "+seconds(cpu.GetStealNs()),
		)
	} else {
		text.add(
			"Other CPU counters",
			"Not uniformly available on "+platform+"; absent scalar presence cannot prove zero. Read native limitations.",
		)
	}
	text.add(
		"Coverage",
		"Logical indices only; not physical package/core topology. Reset or wrapped counters invalidate the rate.",
	)
}

func mountDetails(text *detailText, filesystem *v1.Filesystem) {
	text.add("Mount", filesystem.GetMount())
	text.add("Backing device", filesystem.GetDevice())
	text.add("Filesystem type", filesystem.GetType())
	text.add(
		"Total / free / available",
		reportedBytes(
			filesystem.GetTotalBytes(),
		)+" / "+reportedBytes(
			filesystem.GetFreeBytes(),
		)+" / "+reportedBytes(
			filesystem.GetAvailableBytes(),
		),
	)
	text.add(
		"Total / free inodes",
		reportedNumber(filesystem.GetTotalInodes())+" / "+reportedNumber(filesystem.GetFreeInodes()),
	)
	text.add("Read-only", strconv.FormatBool(filesystem.GetReadOnly()))
	text.add(
		"Capacity meaning",
		"Free includes reserved space; available is unprivileged capacity. Zero/unavailable is not distinguished by scalar fields.",
	)
}

func diskDetails(text *detailText, disk *v1.Disk) {
	text.add("Device", disk.GetName())
	text.add("Read / written cumulative", reportedBytes(disk.GetReadBytes())+" / "+reportedBytes(disk.GetWriteBytes()))
	text.add(
		"Read / write operations cumulative",
		reportedNumber(disk.GetReads())+" / "+reportedNumber(disk.GetWrites()),
	)
	text.add("Native I/O time cumulative", reportedNumber(disk.GetIoTimeMs())+" ms")
	text.add(
		"Interpretation",
		"Cumulative native device counters, not rates or per-mount traffic. I/O-time semantics vary by platform.",
	)
}

func interfaceDetails(text *detailText, network *v1.Interface) {
	text.add("Interface", network.GetName())
	text.add("Native index / namespace", number(uint64(network.GetIndex()))+" / "+known(network.GetNamespace()))
	text.add("Link address", network.GetHardwareAddress())
	text.add("MTU", reportedNumber(uint64(network.GetMtu()))+" B")
	text.add("Administrative up", strconv.FormatBool(network.GetUp()))
	for _, address := range network.GetAddresses() {
		text.add("Native address", address)
	}
	text.add("RX / TX bytes cumulative", reportedBytes(network.GetRxBytes())+" / "+reportedBytes(network.GetTxBytes()))
	text.add(
		"RX / TX packets cumulative",
		reportedNumber(network.GetRxPackets())+" / "+reportedNumber(network.GetTxPackets()),
	)
	text.add(
		"RX / TX errors cumulative",
		reportedNumber(network.GetRxErrors())+" / "+reportedNumber(network.GetTxErrors()),
	)
	text.add(
		"Interpretation",
		"Administrative up is not proof of connectivity. Counters are cumulative and native coverage may be partial.",
	)
}

func routeDetails(text *detailText, route *v1.Route) {
	text.add("Destination", route.GetDestination())
	text.add("Gateway", route.GetGateway())
	text.add("Family / namespace", known(route.GetFamily())+" / "+known(route.GetNamespace()))
	text.add("Interface index", reportedNumber(uint64(route.GetInterfaceIndex())))
	text.add(
		"Native table / priority",
		reportedNumber(uint64(route.GetTable()))+" / "+reportedNumber(uint64(route.GetPriority())),
	)
	text.add(
		"Coverage",
		"Collector-visible namespace only. A missing gateway is not proof of no next hop; table/priority zero may be unreported.",
	)
}

func neighborDetails(text *detailText, neighbor *v1.Neighbor) {
	text.add("Address", neighbor.GetAddress())
	text.add("Link address", neighbor.GetHardwareAddress())
	text.add("Interface index", reportedNumber(uint64(neighbor.GetInterfaceIndex())))
	text.add("Namespace", neighbor.GetNamespace())
	text.add("Native state", neighbor.GetState())
	text.add(
		"Coverage",
		"Neighbor-cache observation, not active discovery, reachability testing, or all hosts on the network.",
	)
}

func socketDetails(text *detailText, socket *v1.Socket) {
	text.add("Protocol / family", known(socket.GetProtocol())+" / "+known(socket.GetFamily()))
	text.add("Local", endpoint(socket.GetLocalAddress(), socket.GetLocalPort()))
	text.add("Peer", endpoint(socket.GetRemoteAddress(), socket.GetRemotePort()))
	text.add("State / namespace", known(socket.GetState())+" / "+known(socket.GetNamespace()))
	text.add("Inode / lifetime cookie", reportedNumber(socket.GetInode())+" / "+reportedNumber(socket.GetCookie()))
	text.add("Ownership", ownership(socket))
	text.add(
		"Ownership scope",
		"Complete means only the stated visible scan. No observed owners plus incomplete scan means unknown, never unowned.",
	)
	for _, owner := range socket.GetOwners() {
		text.add(
			"Observed owner",
			"PID "+number(uint64(owner.GetPid()))+" · native start token "+number(owner.GetStartToken()),
		)
		text.add(
			"Owner host / boot / namespace",
			known(owner.GetHostId())+" / "+known(owner.GetBootId())+" / "+known(owner.GetNamespace()),
		)
	}
	text.add(
		"Lifetime",
		"Endpoint tuples and PIDs alone do not prove socket or process lifetime continuity. No process control is inferred.",
	)
}

func identityDetails(text *detailText, identity *v1.Identity) {
	text.add("Account name", identity.GetName())
	text.add("Display name", identity.GetDisplayName())
	text.add("Native user ID", identity.GetUserId())
	text.add("Native group ID", identity.GetGroupId())
	text.add("Effective native user ID", identity.GetEffectiveUserId())
	text.add("Home", identity.GetHome())
	text.add("Native source", identity.GetSource())
	text.add(
		"Current credentials / group record",
		strconv.FormatBool(identity.GetCurrent())+" / "+strconv.FormatBool(identity.GetGroup()),
	)
	membership := "Observed supplementary/group IDs"
	if identity.GetGroup() {
		membership = "Observed direct member ID"
	}
	for _, member := range identity.GetMemberIds() {
		text.add(membership, member)
	}
	text.add(
		"Coverage",
		"Only native local accounts and direct local membership are enumerated. NSS, LDAP, and Active Directory are not queried.",
	)
	if identity.GetCurrent() {
		text.add(
			"Credential context",
			"Real/effective broker credentials, not the SSH client's identity. Numeric IDs are authoritative; names may use cached local enrichment.",
		)
	}
}

func capabilityDetails(text *detailText, capability *v1.Capability) {
	descriptor := capability.GetDescriptor_()
	text.add("Probe / contract version", known(descriptor.GetId())+" / "+known(descriptor.GetVersion()))
	text.add("Current availability", capability.GetStatus().String())
	text.add("Reason", capability.GetReason())
	text.add("Description", descriptor.GetDescription())
	text.add("Native source", capability.GetSource())
	text.add("Domain / delivery mode", known(descriptor.GetDomain())+" / "+known(descriptor.GetMode()))
	text.add("Compiled platforms", strings.Join(descriptor.GetPlatforms(), ", "))
	operations := make([]string, 0, len(descriptor.GetOperations()))
	for _, operation := range descriptor.GetOperations() {
		operations = append(operations, operation.String())
	}
	text.add("Typed operations", strings.Join(operations, ", "))
	text.add("Default enabled", strconv.FormatBool(descriptor.GetDefaultEnabled()))
	text.add("Facilities", strings.Join(descriptor.GetFacilities(), "; "))
	text.add("Privileges", strings.Join(descriptor.GetPrivileges(), "; "))
	text.add("Cost / stated limits", descriptor.GetCost())
	text.add("Sensitivity", descriptor.GetSensitivity())
	text.add("Dependencies", strings.Join(descriptor.GetDependencies(), "; "))
	text.add("Native fallback", descriptor.GetFallback())
	for _, requirement := range capability.GetRequirements() {
		text.add("Requirement", requirement)
	}
	text.add("Remediation (not authorization)", capability.GetRemediation())
	text.add(
		"Availability scope",
		"Probe availability does not prove every native field or resource is visible. Fields tab shows actual typed schema, not per-field discovery.",
	)
}

func historyDetails(text *detailText, batch *v1.Batch) {
	text.add("Native history batch", batch.GetKind().String())
	text.add(
		"Sequence / continuity / known loss",
		number(batch.GetSequence())+" / "+batch.GetSyncState().String()+" / "+number(batch.GetLost()),
	)
	encodedSize := unknownText
	if size := proto.Size(batch); size >= 0 {
		encodedSize = ui.Bytes(uint64(size))
	}
	text.add(
		"Native record count / encoded size",
		strconv.Itoa(len(batch.GetRecords()))+" / "+encodedSize,
	)
	for _, record := range batch.GetRecords() {
		text.add("History record ID", record.GetId())
		if record.GetDiagnostics() == nil {
			continue
		}
		for _, metric := range diagnosticMetrics() {
			value := diagnosticMetric(metric, record.GetDiagnostics())
			text.add(metric, value.text)
		}
	}
	text.add(
		"History scope",
		"Broker-retained diagnostic observations only, not a system audit log. A gap is not silently skipped or reconstructed.",
	)
	contextDetails(text, batch)
}

func contextDetails(text *detailText, batch *v1.Batch) {
	if batch == nil {
		text.add("Collection context", "Not observed")
		return
	}
	text.add("Instance / source generation", known(batch.GetInstanceId())+" / "+known(batch.GetSourceGeneration()))
	text.add(
		"Sequence / sync / batch loss",
		number(batch.GetSequence())+" / "+batch.GetSyncState().String()+" / "+number(batch.GetLost()),
	)
	metadata := batch.GetMetadata()
	text.add("Native source / delivery", known(metadata.GetSource())+" / "+known(batch.GetSourceType()))
	text.add(
		"Host / boot / namespace",
		known(metadata.GetHostId())+" / "+known(metadata.GetBootId())+" / "+known(metadata.GetNamespace()),
	)
	text.add(
		"Observed / collection start / end",
		wallTime(
			metadata.GetObservedUnixNano(),
		)+" / "+wallTime(
			batch.GetCollectionStartUnixNano(),
		)+" / "+wallTime(
			batch.GetCollectionEndUnixNano(),
		),
	)
	text.add("Native enumeration", enumeration(metadata))
	text.add("Partial native visibility", strconv.FormatBool(metadata.GetPartial()))
	for _, limitation := range metadata.GetLimitations() {
		text.add("Native limitation", limitation)
	}
	text.add(
		"Scalar presence",
		"Non-optional scalar zero cannot distinguish unavailable from zero. Optional load/RSS/CPU fields use explicit presence; zero is displayed only when present.",
	)
}
