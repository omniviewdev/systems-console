package observations

import (
	"slices"
	"strconv"
	"strings"

	policyv1alpha1 "github.com/omniviewdev/systems-broker/api/policy/v1alpha1"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/omniviewdev/systems-console/internal/ui"
)

type rowMode uint8

const (
	hostRows rowMode = iota
	cpuRows
	mountRows
	diskRows
	interfaceRows
	routeRows
	neighborRows
	socketRows
	identityRows
	capabilityRows
	schemaRows
	metadataRows
	diagnosticRows
	historyRows
	traceAccessRows
	pressureRows
	logRows
	groupRows
	memoryRows
	zfsRows
	sensorRows
	driveRows
	policyRows
	policyRecordRows
)

// Native identity is not a changing table index. Length-qualified components
// prevent a native ID containing separators from aliasing a different row.
type rowKey struct{ probe, resource, child string }

func (key *rowKey) encode() string {
	return keyPart(key.probe) + keyPart(key.resource) + keyPart(key.child)
}

func keyPart(value string) string { return strconv.Itoa(len(value)) + ":" + value }

type observationRow struct {
	record   *v1.Record
	cpu      *v1.CPU
	field    protoreflect.FieldDescriptor
	message  protoreflect.Message
	grant    *policyv1alpha1.SourceGrant
	problem  *policyProblem
	loaded   *client.LoadedPolicy
	batch    *v1.Batch
	key      rowKey
	identity string
	metric   string
	path     string
	mode     rowMode
}

type observationRows struct {
	model   *Model
	context *v1.Batch
	rates   map[uint32]float64
	health  *healthRates
	// slotByDrive maps a drive key to the slot that names it; only the Drives view sets it.
	slotByDrive map[string]*v1.DriveSlot
	items       []observationRow
	visible     []int
}

func (rows *observationRows) Len() int { return len(rows.visible) }

func (rows *observationRows) Key(index int) string { return rows.at(index).identity }

func (rows *observationRows) at(index int) *observationRow { return &rows.items[rows.visible[index]] }

func (rows *observationRows) Cells(index int, cells []string) {
	row := rows.at(index)
	switch row.mode {
	case groupRows:
		groupCells(row.record.GetResourceGroup(), rows.model, cells)
	case hostRows, pressureRows, memoryRows:
		cells[0], cells[1] = row.metric, rows.hostValue(row).text
	case zfsRows:
		zfsCells(row.record, rows.health, cells)
	case sensorRows:
		sensorCells(row.record.GetSensor(), cells)
	case driveRows:
		rows.driveCells(row, cells)
	case cpuRows:
		cpuCells(row, rows.rates, cells)
	case mountRows:
		mountCells(row.record.GetFilesystem(), cells)
	case diskRows:
		diskCells(row.record.GetDisk(), rows.health, cells)
	case interfaceRows:
		interfaceCells(row.record.GetInterface(), rows.linkRole(row.record.GetInterface()), cells)
	case routeRows:
		routeCells(row.record.GetRoute(), cells)
	case neighborRows:
		neighborCells(row.record.GetNeighbor(), cells)
	case socketRows:
		socketCells(row.record.GetSocket(), cells)
	case identityRows:
		identityCells(row, cells)
	case capabilityRows, traceAccessRows:
		capabilityCells(row.record.GetCapability(), cells)
	case schemaRows:
		schemaCells(row, cells)
	case metadataRows:
		metadataCells(row, rows.context, cells)
	case diagnosticRows:
		diagnosticCells(row.metric, row.record.GetDiagnostics(), cells)
	case historyRows:
		historyCells(row.batch, cells)
	case policyRows:
		rows.policyCells(row, cells)
	case policyRecordRows:
		rows.policyRecordCells(row, cells)
	case logRows:
		// The logs view renders its own rows.
	}
}

const (
	kindTitle            = "Kind"
	detailColumn         = "Detail"
	metricLabelWidth     = 22
	cpuLabelWidth        = 10
	cpuRateWidth         = 12
	cpuCounterWidth      = 12
	mountTypeWidth       = 10
	byteCounterWidth     = 13
	mountModeWidth       = 6
	diskByteWidth        = 14
	operationCountWidth  = 12
	interfaceNameWidth   = 18
	linkStateWidth       = 7
	routeGatewayWidth    = 24
	interfaceIndexWidth  = 7
	routeTableWidth      = 8
	routePriorityWidth   = 10
	hardwareAddressWidth = 20
	neighborStateWidth   = 16
	protocolWidth        = 7
	socketStateWidth     = 13
	socketOwnershipWidth = 19
	identityIDWidth      = 12
	identityKindWidth    = 11
	membershipCountWidth = 8
	probeIDWidth         = 24
	availabilityWidth    = 16
	wireTypeWidth        = 16
	fieldPresenceWidth   = 10
	historySequenceWidth = 12
	historyKindWidth     = 18
	historyRecordsWidth  = 9
	historyLossWidth     = 10
)

func columns(mode rowMode) []ui.Column {
	switch mode {
	case hostRows, diagnosticRows, metadataRows, pressureRows, memoryRows:
		return []ui.Column{
			{Title: "Metric", Width: metricLabelWidth},
			{Title: "Value", Width: 0},
		}
	case zfsRows, sensorRows, driveRows, policyRows, policyRecordRows:
		return nodeColumns(mode)
	case cpuRows:
		return []ui.Column{
			{Title: "CPU", Width: cpuLabelWidth},
			{Title: "Busy Δ", Width: cpuRateWidth},
			{Title: "User Σ", Width: cpuCounterWidth},
			{Title: "System Σ", Width: cpuCounterWidth},
			{Title: "Idle Σ", Width: 0},
		}
	case mountRows:
		return []ui.Column{
			{Title: "Mount", Width: 0},
			{Title: "Type", Width: mountTypeWidth},
			{Title: "Total", Width: byteCounterWidth},
			{Title: "Avail", Width: byteCounterWidth},
			{Title: "Mode", Width: mountModeWidth},
		}
	case diskRows:
		return []ui.Column{
			{Title: "Device", Width: 0, Min: deviceNameWidth},
			{Title: "Read Σ", Width: diskByteWidth},
			{Title: "Write Σ", Width: diskByteWidth},
			{Title: "Reads Σ", Width: operationCountWidth},
			{Title: "Writes Σ", Width: operationCountWidth},
			{Title: "Queue", Width: queueDepthWidth},
		}
	case interfaceRows:
		return []ui.Column{
			{Title: interfaceLabel, Width: interfaceNameWidth},
			{Title: stateLabel, Width: linkStateWidth},
			{Title: "Link", Width: linkRoleWidth},
			{Title: "Addresses", Width: 0},
			{Title: "RX Σ", Width: byteCounterWidth},
			{Title: "TX Σ", Width: byteCounterWidth},
		}
	case routeRows:
		return []ui.Column{
			{Title: "Destination", Width: 0},
			{Title: "Gateway", Width: routeGatewayWidth},
			{Title: "If #", Width: interfaceIndexWidth},
			{Title: "Table", Width: routeTableWidth},
			{Title: "Priority", Width: routePriorityWidth},
		}
	case neighborRows:
		return []ui.Column{
			{Title: "Address", Width: 0},
			{Title: "Link address", Width: hardwareAddressWidth},
			{Title: "If #", Width: interfaceIndexWidth},
			{Title: stateLabel, Width: neighborStateWidth},
		}
	case socketRows:
		return []ui.Column{
			{Title: "Proto", Width: protocolWidth},
			{Title: "Local", Width: 0},
			{Title: "Peer", Width: 0},
			{Title: stateLabel, Width: socketStateWidth},
			{Title: "Ownership", Width: socketOwnershipWidth},
		}
	case identityRows:
		return []ui.Column{
			{Title: "Account", Width: 0},
			{Title: "User ID", Width: identityIDWidth},
			{Title: "Group ID", Width: identityIDWidth},
			{Title: kindTitle, Width: identityKindWidth},
			{Title: "Members", Width: membershipCountWidth},
		}
	case capabilityRows, traceAccessRows:
		return []ui.Column{
			{Title: "Probe", Width: probeIDWidth},
			{Title: "Availability", Width: availabilityWidth},
			{Title: "Source / reason", Width: 0},
		}
	case schemaRows:
		return []ui.Column{
			{Title: "Typed field", Width: 0},
			{Title: "Wire type", Width: wireTypeWidth},
			{Title: "Presence", Width: fieldPresenceWidth},
		}
	case historyRows:
		return []ui.Column{
			{Title: sequenceLabel, Width: historySequenceWidth},
			{Title: "Native batch", Width: historyKindWidth},
			{Title: "Records", Width: historyRecordsWidth},
			{Title: "Loss", Width: historyLossWidth},
			{Title: observedLabel, Width: 0},
		}
	case groupRows:
		return groupColumns()
	case logRows:
		return nil
	}
	return nil
}

func (model *Model) rebuild(records []*v1.Record) {
	mode := model.current().mode
	if mode == policyRows || mode == policyRecordRows {
		model.rebuildPolicyView(records)
		return
	}
	model.rebuildRecords(mode, records)
}

func (model *Model) rebuildRecords(mode rowMode, records []*v1.Record) {
	items := make([]observationRow, 0, len(records))
	for _, record := range records {
		if !matchesPayload(mode, record) {
			continue
		}
		key := rowKey{probe: model.current().probe, resource: record.GetId()}
		base := observationRow{key: key, mode: mode, record: record}
		switch mode {
		case hostRows:
			items = appendMetricRows(items, &base, hostMetrics())
		case pressureRows:
			items = appendMetricRows(items, &base, pressureMetrics())
		case memoryRows:
			items = appendMetricRows(items, &base, labels(memoryMetrics()))
		case diagnosticRows:
			items = appendMetricRows(items, &base, diagnosticMetrics())
		case cpuRows:
			for _, cpu := range record.GetHost().GetCpus() {
				if cpu == nil {
					continue
				}
				row := base
				row.cpu = cpu
				row.key.child = strconv.FormatUint(uint64(cpu.GetIndex()), 10)
				items = append(items, row)
			}
		case schemaRows:
			if record.GetCapability().GetDescriptor_().GetId() == model.schemaProbe {
				items = appendSchemaRows(items, &base, payloadDescriptor(model.schemaProbe), "", 0)
			}
		case metadataRows, historyRows, logRows:
			// Metadata comes from the envelope; logs are owned by their own stream.
		case traceAccessRows:
			if record.GetCapability().GetDescriptor_().GetDomain() == "tracing" {
				items = append(items, base)
			}
		case mountRows, diskRows, interfaceRows, routeRows, neighborRows, socketRows, identityRows, capabilityRows,
			groupRows, zfsRows, sensorRows, driveRows, policyRows, policyRecordRows:
			items = append(items, base)
		}
	}
	items = orderRows(mode, items)
	if mode == metadataRows {
		base := observationRow{key: rowKey{probe: probeCapabilities, resource: "envelope"}, mode: mode}
		items = appendMetricRows(items, &base, metadataMetrics())
	}
	model.rows = observationRows{
		model: model, items: items, context: model.metadata, rates: model.cpuRates, health: &model.health.rates,
	}
	if mode == driveRows {
		model.rows.slotByDrive = slotsByDrive(items)
	}
	model.filter()
}

// orderRows puts rows of one view in a reading order; records otherwise arrive by ID.
func orderRows(mode rowMode, items []observationRow) []observationRow {
	switch mode {
	case groupRows:
		// A path order lets a parent precede its children.
		slices.SortStableFunc(items, func(left, right observationRow) int {
			return strings.Compare(left.record.GetResourceGroup().GetRef().GetPath(),
				right.record.GetResourceGroup().GetRef().GetPath())
		})
	case zfsRows:
		// The cache first, then pools by name.
		slices.SortStableFunc(items, func(left, right observationRow) int {
			if (left.record.GetZfsArc() != nil) != (right.record.GetZfsArc() != nil) {
				if left.record.GetZfsArc() != nil {
					return -1
				}
				return 1
			}
			return strings.Compare(left.record.GetZfsPool().GetName(), right.record.GetZfsPool().GetName())
		})
	case driveRows:
		return driveOrder(items)
	case hostRows, cpuRows, mountRows, diskRows, interfaceRows, routeRows, neighborRows, socketRows,
		identityRows, capabilityRows, schemaRows, metadataRows, diagnosticRows, historyRows, traceAccessRows,
		pressureRows, logRows, memoryRows, sensorRows, policyRows, policyRecordRows:
	}
	return items
}

// hostValue reads one host metric row: a node health metric, else a classic host or pressure metric.
func (rows *observationRows) hostValue(row *observationRow) metricValue {
	host := row.record.GetHost()
	if metric, found := healthMetricByLabel(row.metric); found {
		health := rows.health
		if health == nil {
			health = &healthRates{}
		}
		text := metric.value(host, health)
		if metric.rate {
			text += health.over()
		}
		return metricValue{text: text, interpretation: metric.meaning}
	}
	return hostMetric(row.metric, host, rows.rates)
}

func appendMetricRows(rows []observationRow, base *observationRow, metrics []string) []observationRow {
	for _, metric := range metrics {
		row := *base
		row.metric, row.key.child = metric, metric
		rows = append(rows, row)
	}
	return rows
}

func matchesPayload(mode rowMode, record *v1.Record) bool {
	if record == nil {
		return false
	}
	switch mode {
	case hostRows, cpuRows, pressureRows, memoryRows:
		return record.GetHost() != nil
	case zfsRows:
		return record.GetZfsArc() != nil || record.GetZfsPool() != nil
	case sensorRows:
		return record.GetSensor() != nil
	case driveRows:
		return record.GetPhysicalDrive() != nil || record.GetEnclosure() != nil || record.GetDriveSlot() != nil
	case mountRows:
		return record.GetFilesystem() != nil
	case diskRows:
		return record.GetDisk() != nil
	case interfaceRows:
		return record.GetInterface() != nil
	case routeRows:
		return record.GetRoute() != nil
	case neighborRows:
		return record.GetNeighbor() != nil
	case socketRows:
		return record.GetSocket() != nil
	case identityRows:
		return record.GetIdentity() != nil
	case capabilityRows, schemaRows, metadataRows, traceAccessRows:
		return record.GetCapability() != nil
	case diagnosticRows:
		return record.GetDiagnostics() != nil
	case groupRows:
		return record.GetResourceGroup() != nil
	case policyRecordRows:
		_, payload := record.GetValue().(*v1.Record_Payload)
		return payload
	case historyRows, logRows, policyRows:
		return false
	}
	return false
}

func (model *Model) filter() {
	rows := &model.rows
	rows.visible = rows.visible[:0]
	query := strings.ToLower(model.query)
	for index := range rows.items {
		row := &rows.items[index]
		if row.identity == "" {
			row.identity = row.key.encode()
		}
		if query == "" || row.matches(query) ||
			(row.message != nil && model.policyView != nil && row.matchesPolicyRecord(query, model.policyView)) {
			rows.visible = append(rows.visible, index)
		}
	}
	model.table.Sync(rows)
}

func (row *observationRow) matches(query string) bool {
	if contains(query, row.metric, row.path, row.key.resource) {
		return true
	}
	if row.problem != nil {
		return contains(query, row.problem.text, row.problem.code)
	}
	if row.grant != nil {
		return contains(query, sourceKind(row.grant.GetKind()), grantClasses(row.grant)) ||
			containsList(query, row.grant.GetPathGlobs()) || containsList(query, row.grant.GetOwners())
	}
	if row.loaded != nil {
		// The list shows the record type's message name, which the probe ID need not contain.
		descriptor := row.record.GetCapability().GetDescriptor_()
		if contains(query, descriptor.GetRecordType(), descriptor.GetPolicy().GetName()) {
			return true
		}
	}
	if row.batch != nil {
		return contains(query, row.batch.GetKind().String(), row.batch.GetSyncState().String(),
			strconv.FormatUint(row.batch.GetSequence(), 10))
	}
	if row.record == nil {
		return false
	}
	if value := row.record.GetIdentity(); value != nil {
		return contains(query, value.GetName(), value.GetDisplayName(), value.GetUserId(), value.GetGroupId(),
			value.GetEffectiveUserId(), value.GetHome(), value.GetSource()) || containsList(query, value.GetMemberIds())
	}
	if value := row.record.GetCapability(); value != nil {
		return contains(query, value.GetDescriptor_().GetId(), value.GetDescriptor_().GetDescription(),
			value.GetReason(), value.GetSource(), value.GetStatus().String())
	}
	return row.matchesNative(query)
}

func (row *observationRow) matchesNative(query string) bool {
	record := row.record
	if value := record.GetInterface(); value != nil {
		return contains(query, value.GetName(), value.GetHardwareAddress(), value.GetNamespace()) ||
			containsList(query, value.GetAddresses())
	}
	if value := record.GetRoute(); value != nil {
		return contains(query, value.GetDestination(), value.GetGateway(), value.GetFamily(), value.GetNamespace())
	}
	if value := record.GetNeighbor(); value != nil {
		return contains(query, value.GetAddress(), value.GetHardwareAddress(), value.GetState(), value.GetNamespace())
	}
	if value := record.GetSocket(); value != nil {
		if contains(query, value.GetProtocol(), value.GetFamily(), value.GetLocalAddress(), value.GetRemoteAddress(),
			value.GetState(), strconv.FormatUint(uint64(value.GetLocalPort()), 10),
			strconv.FormatUint(uint64(value.GetRemotePort()), 10)) {
			return true
		}
		for _, owner := range value.GetOwners() {
			if contains(query, strconv.FormatUint(uint64(owner.GetPid()), 10)) {
				return true
			}
		}
	}
	if value := record.GetResourceGroup(); value != nil {
		return contains(query, value.GetRef().GetPath())
	}
	if value := record.GetSensor(); value != nil {
		return contains(query, value.GetChip(), value.GetLabel(), value.GetDevicePath(), sensorKind(value.GetKind()))
	}
	if value := record.GetZfsPool(); value != nil {
		return contains(query, value.GetName(), value.GetStateText())
	}
	if record.GetPhysicalDrive() != nil || record.GetEnclosure() != nil || record.GetDriveSlot() != nil {
		return row.matchesDrive(query)
	}
	if value := record.GetFilesystem(); value != nil {
		return contains(query, value.GetDevice(), value.GetMount(), value.GetType())
	}
	if value := record.GetDisk(); value != nil {
		return contains(query, value.GetName())
	}
	if value := record.GetHost(); value != nil {
		return contains(query, value.GetHostname(), value.GetOs(), value.GetArch(), value.GetKernel())
	}
	return false
}

func contains(query string, values ...string) bool {
	for _, value := range values {
		if strings.Contains(strings.ToLower(value), query) {
			return true
		}
	}
	return false
}

func containsList(query string, values []string) bool {
	for _, value := range values {
		if contains(query, value) {
			return true
		}
	}
	return false
}

func (model *Model) selected() *observationRow {
	if model.rows.Len() == 0 {
		return nil
	}
	return model.rows.at(model.table.Index())
}

func payloadDescriptor(probe string) protoreflect.MessageDescriptor {
	name := payloadName(probe)
	if name == "InstalledPackage" {
		return v1.File_broker_v1_packages_proto.Messages().ByName(name)
	}
	if name == "FilesystemResult" {
		return v1.File_broker_v1_filesystem_proto.Messages().ByName(name)
	}
	if name == "ServiceControlResult" {
		return v1.File_broker_v1_service_control_proto.Messages().ByName(name)
	}
	if message := v1.File_broker_v1_node_health_proto.Messages().ByName(name); message != nil {
		return message
	}
	if message := v1.File_broker_v1_drive_topology_proto.Messages().ByName(name); message != nil {
		return message
	}
	return v1.File_api_proto_broker_v1_broker_proto.Messages().ByName(name)
}

func payloadName(probe string) protoreflect.Name {
	switch probe {
	case probeHostMetrics:
		return hostLabel
	case probeHostFilesystems:
		return "Filesystem"
	case probeHostDisks:
		return "Disk"
	case probeHostSensors:
		return sensorLabel
	case probeHostZFS:
		return "ZfsPool"
	case probeDriveTopology:
		return "PhysicalDrive"
	case probeNetworkInterfaces:
		return "Interface"
	case probeNetworkRoutes:
		return "Route"
	case probeNetworkNeighbors:
		return "Neighbor"
	case probeNetworkSockets:
		return "Socket"
	case probeIdentityUsers, probeIdentityGroups, probeIdentityCurrent:
		return "Identity"
	case probeCapabilities:
		return "Capability"
	case probeDiagnostics:
		return "Diagnostics"
	case "processes":
		return "Process"
	case "process.control":
		return "Action"
	case "process.lifecycle", "network.lifecycle":
		return "Trace"
	case "services":
		return "Service"
	case "packages":
		return "InstalledPackage"
	case "filesystem":
		return "FilesystemResult"
	case "service.control":
		return "ServiceControlResult"
	}
	return ""
}

const maxSchemaDepth = 2

func appendSchemaRows(
	rows []observationRow, base *observationRow, descriptor protoreflect.MessageDescriptor, prefix string, depth int,
) []observationRow {
	if descriptor == nil || depth > maxSchemaDepth {
		return rows
	}
	fields := descriptor.Fields()
	for index := range fields.Len() {
		field := fields.Get(index)
		row := *base
		row.field, row.path = field, prefix+string(field.Name())
		row.key.child = row.path
		rows = append(rows, row)
		if field.Kind() == protoreflect.MessageKind {
			rows = appendSchemaRows(rows, base, field.Message(), row.path+".", depth+1)
		}
	}
	return rows
}
