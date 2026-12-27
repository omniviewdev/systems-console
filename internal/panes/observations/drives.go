package observations

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"

	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	probeDriveTopology  = "host.drive-topology"
	driveReadTimeout    = 15 * time.Second
	driveNameWidth      = 18
	driveKindWidth      = 9
	driveStateWidth     = 13
	driveDetailWidth    = 12
	drivePathPreview    = 3
	slotIndent          = "  "
	driveNotGranted     = "Not granted: profile drive_topology (--drive-topology with --local)"
	sesNotGrantedReason = "not read: enclosure queries are not granted; the default is passive " +
		"(profile enclosure_queries, --enclosure-queries)"
	hexBase = 16
)

// driveState holds the one explicit drive topology read of the active view. Nothing polls it: the
// tab reads once when it opens, and r reads again. With enclosure queries granted each read sends
// SES commands, so the console never repeats a read by itself.
type driveState struct {
	topology *client.DriveTopology
	readAt   time.Time
}

type drivesMsg struct {
	readAt   time.Time
	err      error
	topology *client.DriveTopology
	stamp    messageStamp
}

func (model *Model) drivesGranted() bool {
	return model.session != nil && model.session.Server() != nil && model.session.Server().DriveTopology
}

func (model *Model) enclosureQueriesGranted() bool {
	return model.session != nil && model.session.Server() != nil && model.session.Server().EnclosureQueries
}

// startDrives installs the cached read on a tab switch, or reads once when reread is set or no read exists.
func (model *Model) startDrives(dispose tea.Cmd, reread bool) tea.Cmd {
	if !reread {
		model.rows, model.metadata, model.limited = observationRows{model: model}, nil, false
		model.resetLoss()
		model.table.Sync(&model.rows)
	}
	if !model.drivesGranted() {
		model.rows, model.metadata, model.loading = observationRows{model: model}, nil, false
		model.table.Sync(&model.rows)
		model.status = driveNotGranted
		return dispose
	}
	if model.drives.topology != nil && !reread {
		model.installDrives()
		return dispose
	}
	ctx, cancel := context.WithTimeout(model.session.Context(), driveReadTimeout)
	model.cancel = cancel
	model.view = &boundedView{ctx: ctx}
	model.stale = model.rows.Len() > 0
	model.loading = true
	model.status = "Reading drive topology once"
	broker, stamp := model.session.Client(), model.stamp()
	read := func() tea.Msg {
		topology, err := broker.DriveTopology(ctx)
		return drivesMsg{stamp: stamp, topology: topology, err: err, readAt: time.Now()}
	}
	return tea.Batch(dispose, read)
}

func (model *Model) acceptDrives(message *drivesMsg) {
	if !model.accepts(message.stamp) {
		return
	}
	model.loading = false
	if message.err != nil {
		model.stale = model.rows.Len() > 0
		model.status = "Unavailable: " + operationError(message.err)
		if status, ok := errors.AsType[*client.Error](message.err); ok && status.Code == v1.Code_UNSUPPORTED {
			model.status = notSupportedPrefix + "drive topology needs a newer broker on Linux (" +
				ui.Safe(status.Message) + ")"
		}
		return
	}
	batch := message.topology.Batch
	if len(batch.GetRecords()) > maxRetainedRecords || !boundedFields(batch.ProtoReflect(), 0) {
		model.limited = true
		model.status = "Console retention limit: a field exceeds 4 KiB or more than 8192 records; nothing shown"
		return
	}
	model.drives = driveState{topology: message.topology, readAt: message.readAt}
	model.installDrives()
}

func (model *Model) installDrives() {
	batch := model.drives.topology.Batch
	model.metadata = batchContext(batch)
	model.stale, model.limited, model.loading = false, false, false
	model.status = "Read once at " + model.drives.readAt.UTC().Format(time.TimeOnly) + " UTC · r reads again"
	if model.drives.topology.Partial() {
		model.status += " · partial native visibility"
	}
	model.rebuild(batch.GetRecords())
}

func driveColumns() []ui.Column {
	return []ui.Column{
		{Title: "Drive / slot", Width: 0, Min: driveNameWidth, Middle: true},
		{Title: kindTitle, Width: driveKindWidth},
		{Title: "State", Width: driveStateWidth},
		{Title: detailColumn, Width: 0, Min: driveDetailWidth},
	}
}

// driveOrder lists each enclosure with its slots, then drives no slot names, then drives a slot names.
func driveOrder(items []observationRow) []observationRow {
	var enclosures, drives []*v1.Record
	slots := make(map[string][]*v1.Record)
	named := make(map[string]bool)
	byRecord := make(map[*v1.Record]int, len(items))
	for index := range items {
		record := items[index].record
		byRecord[record] = index
		switch {
		case record.GetEnclosure() != nil:
			enclosures = append(enclosures, record)
		case record.GetDriveSlot() != nil:
			slot := record.GetDriveSlot()
			slots[slot.GetEnclosureId()] = append(slots[slot.GetEnclosureId()], record)
			if slot.GetDriveKey() != "" {
				named[slot.GetDriveKey()] = true
			}
		default:
			drives = append(drives, record)
		}
	}
	slices.SortStableFunc(enclosures, func(left, right *v1.Record) int {
		return strings.Compare(left.GetId(), right.GetId())
	})
	slices.SortStableFunc(drives, func(left, right *v1.Record) int {
		return strings.Compare(firstPath(left.GetPhysicalDrive()), firstPath(right.GetPhysicalDrive()))
	})
	order := make([]*v1.Record, 0, len(items))
	for _, enclosure := range enclosures {
		members := slots[enclosure.GetId()]
		slices.SortStableFunc(members, compareSlots)
		order = append(append(order, enclosure), members...)
	}
	for _, slotted := range [...]bool{false, true} {
		for _, drive := range drives {
			if named[drive.GetPhysicalDrive().GetDrive().GetKey()] == slotted {
				order = append(order, drive)
			}
		}
	}
	ordered := make([]observationRow, 0, len(order))
	for _, record := range order {
		ordered = append(ordered, items[byRecord[record]])
	}
	return ordered
}

func compareSlots(left, right *v1.Record) int {
	if order := cmp.Compare(slotOrder(left.GetDriveSlot()), slotOrder(right.GetDriveSlot())); order != 0 {
		return order
	}
	return strings.Compare(left.GetId(), right.GetId())
}

// slotOrder puts numbered slots in number order and elements without a number after them.
func slotOrder(slot *v1.DriveSlot) uint64 {
	if slot.SlotNumber != nil {
		return uint64(slot.GetSlotNumber())
	}
	return 1<<32 + uint64(slot.GetElementIndex())
}

// driveRef returns the identity of a drive, empty when the record has none, so that presence checks of its
// optional fields never dereference a missing message.
func driveRef(drive *v1.PhysicalDrive) *v1.DriveRef {
	if ref := drive.GetDrive(); ref != nil {
		return ref
	}
	return &v1.DriveRef{}
}

func firstPath(drive *v1.PhysicalDrive) string {
	if paths := drive.GetPaths(); len(paths) != 0 {
		return paths[0].GetBlockDevice()
	}
	return ""
}

func drivePaths(drive *v1.PhysicalDrive) string {
	names := make([]string, 0, len(drive.GetPaths()))
	for _, path := range drive.GetPaths() {
		names = append(names, path.GetBlockDevice())
	}
	return listPreview(names, drivePathPreview)
}

func (rows *observationRows) driveCells(row *observationRow, cells []string) {
	switch value := row.record.GetValue().(type) {
	case *v1.Record_Enclosure:
		enclosure := value.Enclosure
		cells[0], cells[1] = enclosureName(enclosure), "enclosure"
		cells[2] = enclosureRead(enclosure).short
		cells[3] = strconv.FormatUint(uint64(enclosure.GetSlotCount()), 10) + " slots · numbers: " +
			slotSource(enclosure.GetSlotNumberSource())
	case *v1.Record_DriveSlot:
		slot := value.DriveSlot
		cells[0], cells[1] = slotIndent+slotName(row.record), "slot"
		cells[2] = occupancyShort(slot.GetOccupancy())
		cells[3] = rows.slotSummary(slot)
		if alarms := slotAlarms(slot); len(alarms) != 0 {
			cells[2] = alarms[0]
			cells[3] = strings.Join(alarms, " · ") + " · " + occupancyShort(slot.GetOccupancy()) + " · " + cells[3]
		}
	case *v1.Record_PhysicalDrive:
		drive := driveRef(value.PhysicalDrive)
		cells[0] = optionalText(drive.Model != nil, drive.GetModel())
		cells[1] = transportName(drive.GetTransport())
		cells[2] = strengthName(drive.GetStrength())
		cells[3] = drivePaths(value.PhysicalDrive)
		if alarms := slotAlarms(rows.slotByDrive[drive.GetKey()]); len(alarms) != 0 {
			cells[2] = alarms[0]
			cells[3] = strings.Join(alarms, " · ") + " · " + cells[3]
		}
	}
}

// slotAlarms lists the SES conditions of a slot that need a person: a failed status and the fault,
// predicted-failure and device-off indicators. A slot without SES status has none to list.
func slotAlarms(slot *v1.DriveSlot) []string {
	var alarms []string
	switch slot.GetStatus() {
	case v1.ElementStatus_ELEMENT_STATUS_CRITICAL:
		alarms = append(alarms, "critical")
	case v1.ElementStatus_ELEMENT_STATUS_UNRECOVERABLE:
		alarms = append(alarms, "unrecoverable")
	case v1.ElementStatus_ELEMENT_STATUS_NONCRITICAL:
		alarms = append(alarms, "noncritical")
	case v1.ElementStatus_ELEMENT_STATUS_UNSPECIFIED, v1.ElementStatus_ELEMENT_STATUS_UNSUPPORTED,
		v1.ElementStatus_ELEMENT_STATUS_OK, v1.ElementStatus_ELEMENT_STATUS_NOT_INSTALLED,
		v1.ElementStatus_ELEMENT_STATUS_UNKNOWN, v1.ElementStatus_ELEMENT_STATUS_NOT_AVAILABLE,
		v1.ElementStatus_ELEMENT_STATUS_NO_ACCESS, v1.ElementStatus_ELEMENT_STATUS_RESERVED:
	}
	for _, flag := range []struct {
		name string
		set  bool
	}{
		{"fault sensed", slot.GetFaultSensed()},
		{"fault requested", slot.GetFaultRequested()},
		{"predicted failure", slot.GetPredictedFailure()},
		{"device off", slot.GetDeviceOff()},
	} {
		if flag.set {
			alarms = append(alarms, flag.name)
		}
	}
	return alarms
}

// Danger marks a slot with an SES alarm or with conflicting reports, and the drive that a slot with an
// alarm names, for the list's danger colour.
func (rows *observationRows) Danger(index int) bool {
	row := rows.at(index)
	if row.mode == policyRows {
		return row.problem != nil && !row.problem.warning
	}
	if row.mode != driveRows {
		return false
	}
	if slot := row.record.GetDriveSlot(); slot != nil {
		// Reports that contradict each other can hide an alarm.
		return len(slotAlarms(slot)) != 0 || len(slot.GetConflicts()) != 0
	}
	if drive := row.record.GetPhysicalDrive(); drive != nil {
		return len(slotAlarms(rows.slotByDrive[driveRef(drive).GetKey()])) != 0
	}
	return false
}

// slotsByDrive indexes the slots that name a drive, so a drive row shows its slot's alarms.
func slotsByDrive(items []observationRow) map[string]*v1.DriveSlot {
	slots := make(map[string]*v1.DriveSlot)
	for index := range items {
		if slot := items[index].record.GetDriveSlot(); slot.GetDriveKey() != "" {
			slots[slot.GetDriveKey()] = slot
		}
	}
	return slots
}

func enclosureName(enclosure *v1.Enclosure) string {
	name := strings.TrimSpace(enclosure.GetVendor() + " " + enclosure.GetProduct())
	if name == "" {
		return "Enclosure"
	}
	return ui.Safe(name)
}

// slotName is the slot number with its scale, else the key of its record ID, plus the untrusted label.
func slotName(record *v1.Record) string {
	slot := record.GetDriveSlot()
	name := "slot " + record.GetId()[strings.LastIndexByte(record.GetId(), '/')+1:]
	if slot.SlotNumber != nil {
		name = "slot " + strconv.FormatUint(uint64(slot.GetSlotNumber()), 10)
	}
	if slot.Label != nil && slot.GetLabel() != "" {
		name += " · " + ui.Safe(slot.GetLabel())
	}
	return name
}

func (rows *observationRows) slotSummary(slot *v1.DriveSlot) string {
	switch {
	case slot.GetDriveKey() != "":
		return rows.driveLabel(slot.GetDriveKey()) + " · " + evidenceShort(client.DriveSlotEvidence(slot))
	case len(slot.GetConflicts()) != 0:
		return "conflict: " + ui.Safe(slot.GetConflicts()[0])
	case slot.OccupancyReason != nil:
		return ui.Safe(slot.GetOccupancyReason())
	}
	return noValueCell
}

// readSummary is the SES outcome of an enclosure: a short state and why status is present or missing.
type readSummary struct{ short, why string }

const sesComplete = "SES read"

// enclosureRead summarizes the SES outcome of an enclosure's processors: why status is present or missing.
func enclosureRead(enclosure *v1.Enclosure) readSummary {
	processors := enclosure.GetProcessors()
	if len(processors) == 0 {
		return readSummary{"no processor", "known only from HBA firmware numbers; no enclosure processor to read"}
	}
	counts := make(map[v1.EnclosureRead]int, len(processors))
	for _, processor := range processors {
		counts[processor.GetRead()]++
	}
	switch {
	case counts[v1.EnclosureRead_ENCLOSURE_READ_COMPLETE] == len(processors):
		return readSummary{sesComplete, "every processor was read completely over SES"}
	case counts[v1.EnclosureRead_ENCLOSURE_READ_NOT_GRANTED] == len(processors):
		return readSummary{"passive", sesNotGrantedReason}
	case counts[v1.EnclosureRead_ENCLOSURE_READ_UNSPECIFIED] == len(processors):
		return readSummary{"passive", "not read: no SES read was attempted"}
	case counts[v1.EnclosureRead_ENCLOSURE_READ_REFUSED_KNOWN_RISK] != 0:
		return readSummary{"SES refused", "not read: this enclosure family is reported to reset on SES queries, " +
			"so the broker refuses them even with the grant"}
	case counts[v1.EnclosureRead_ENCLOSURE_READ_COMPLETE]+counts[v1.EnclosureRead_ENCLOSURE_READ_PARTIAL] != 0:
		return readSummary{"SES partial", "some processors or pages were not read; see each processor"}
	}
	return readSummary{"SES failed", "no processor answered completely; see each processor"}
}

func processorRead(read v1.EnclosureRead) string {
	switch read {
	case v1.EnclosureRead_ENCLOSURE_READ_UNSPECIFIED:
		return "no SES read attempted; sysfs only"
	case v1.EnclosureRead_ENCLOSURE_READ_COMPLETE:
		return "pages 1, 2, 7 and 10 read and consistent"
	case v1.EnclosureRead_ENCLOSURE_READ_PARTIAL:
		return "pages 1 and 2 read; page 7 or 10 unavailable"
	case v1.EnclosureRead_ENCLOSURE_READ_NO_GENERIC_DEVICE:
		return "no SCSI generic node exists"
	case v1.EnclosureRead_ENCLOSURE_READ_PERMISSION_DENIED:
		return "the OS denied opening or commanding the node"
	case v1.EnclosureRead_ENCLOSURE_READ_BUSY:
		return "an earlier request has not returned"
	case v1.EnclosureRead_ENCLOSURE_READ_TIMEOUT:
		return "did not answer in time"
	case v1.EnclosureRead_ENCLOSURE_READ_DEVICE_ERROR:
		return "the processor or transport rejected the command"
	case v1.EnclosureRead_ENCLOSURE_READ_MALFORMED:
		return "a page failed validation and was discarded"
	case v1.EnclosureRead_ENCLOSURE_READ_CHANGED:
		return "the configuration changed during the read"
	case v1.EnclosureRead_ENCLOSURE_READ_NODE_MISMATCH:
		return "the device node did not match sysfs"
	case v1.EnclosureRead_ENCLOSURE_READ_DEFERRED:
		return "an earlier command timed out or failed in transport; this broker does not query it again"
	case v1.EnclosureRead_ENCLOSURE_READ_NOT_GRANTED:
		return "enclosure queries not granted; no command sent (default)"
	case v1.EnclosureRead_ENCLOSURE_READ_REFUSED_KNOWN_RISK:
		return "refused: a family reported to reset on SES queries, or unreadable identification"
	}
	return unknownText
}

func slotSource(source v1.SlotNumberSource) string {
	switch source {
	case v1.SlotNumberSource_SLOT_NUMBER_SOURCE_SES:
		return "SES"
	case v1.SlotNumberSource_SLOT_NUMBER_SOURCE_KERNEL:
		return "kernel only"
	case v1.SlotNumberSource_SLOT_NUMBER_SOURCE_FIRMWARE:
		return "HBA only"
	case v1.SlotNumberSource_SLOT_NUMBER_SOURCE_KERNEL_AND_FIRMWARE:
		return "kernel and HBA agree"
	case v1.SlotNumberSource_SLOT_NUMBER_SOURCE_UNSPECIFIED:
	}
	return unknownText
}

func occupancyShort(occupancy v1.SlotOccupancy) string {
	switch occupancy {
	case v1.SlotOccupancy_SLOT_OCCUPANCY_EMPTY:
		return "empty"
	case v1.SlotOccupancy_SLOT_OCCUPANCY_OCCUPIED:
		return "occupied"
	case v1.SlotOccupancy_SLOT_OCCUPANCY_NO_OS_DEVICE:
		return "no OS device"
	case v1.SlotOccupancy_SLOT_OCCUPANCY_HIDDEN_BY_CONTROLLER:
		return "behind RAID"
	case v1.SlotOccupancy_SLOT_OCCUPANCY_UNSPECIFIED:
	}
	return unknownText
}

func occupancyMeaning(occupancy v1.SlotOccupancy) string {
	switch occupancy {
	case v1.SlotOccupancy_SLOT_OCCUPANCY_EMPTY:
		return "the enclosure reports no device installed"
	case v1.SlotOccupancy_SLOT_OCCUPANCY_OCCUPIED:
		return "the slot names exactly one drive under the join rule"
	case v1.SlotOccupancy_SLOT_OCCUPANCY_NO_OS_DEVICE:
		return "proven installed, but this host presents no device for it; another host sharing the shelf may"
	case v1.SlotOccupancy_SLOT_OCCUPANCY_HIDDEN_BY_CONTROLLER:
		return "a device behind a RAID controller that shows only logical volumes"
	case v1.SlotOccupancy_SLOT_OCCUPANCY_UNSPECIFIED:
	}
	return "no evidence proves the slot empty or occupied, or evidence conflicts"
}

func evidenceShort(evidence client.SlotEvidence) string {
	switch evidence {
	case client.SlotEvidenceEnclosure:
		return "enclosure SAS address"
	case client.SlotEvidenceTwoReaders:
		return "kernel and HBA agree"
	case client.SlotEvidenceOneReader:
		return "HBA number only"
	case client.SlotEvidenceNone:
	}
	return "no drive named"
}

func evidenceMeaning(evidence client.SlotEvidence) string {
	switch evidence {
	case client.SlotEvidenceEnclosure:
		return "the enclosure itself reported the drive's SAS address for this slot (SES page 10)"
	case client.SlotEvidenceTwoReaders:
		return "kernel enclosure link and HBA bay agree; both may read the same enclosure data, so this is " +
			"not proof of the printed bay label"
	case client.SlotEvidenceOneReader:
		return "only the HBA's bay number places the drive; the controller's number, not verified"
	case client.SlotEvidenceNone:
	}
	return "the slot names no drive"
}

func transportName(transport v1.DriveTransport) string {
	switch transport {
	case v1.DriveTransport_DRIVE_TRANSPORT_FIBRE_CHANNEL:
		return "FC"
	case v1.DriveTransport_DRIVE_TRANSPORT_ISCSI:
		return "iSCSI"
	case v1.DriveTransport_DRIVE_TRANSPORT_UNSPECIFIED:
		return unknownText
	case v1.DriveTransport_DRIVE_TRANSPORT_SATA, v1.DriveTransport_DRIVE_TRANSPORT_SAS,
		v1.DriveTransport_DRIVE_TRANSPORT_NVME, v1.DriveTransport_DRIVE_TRANSPORT_USB,
		v1.DriveTransport_DRIVE_TRANSPORT_VIRTIO, v1.DriveTransport_DRIVE_TRANSPORT_SCSI,
		v1.DriveTransport_DRIVE_TRANSPORT_MMC:
	}
	text := strings.TrimPrefix(transport.String(), "DRIVE_TRANSPORT_")
	if transport == v1.DriveTransport_DRIVE_TRANSPORT_VIRTIO {
		return strings.ToLower(text)
	}
	return text
}

func strengthName(strength v1.DriveIdentityStrength) string {
	switch strength {
	case v1.DriveIdentityStrength_DRIVE_IDENTITY_STRENGTH_WWN:
		return "WWN"
	case v1.DriveIdentityStrength_DRIVE_IDENTITY_STRENGTH_SERIAL:
		return "serial"
	case v1.DriveIdentityStrength_DRIVE_IDENTITY_STRENGTH_PATH:
		return "path only"
	case v1.DriveIdentityStrength_DRIVE_IDENTITY_STRENGTH_KERNEL_NAME:
		return "kernel name"
	case v1.DriveIdentityStrength_DRIVE_IDENTITY_STRENGTH_UNSPECIFIED:
	}
	return "no identity"
}

func strengthMeaning(strength v1.DriveIdentityStrength) string {
	switch strength {
	case v1.DriveIdentityStrength_DRIVE_IDENTITY_STRENGTH_WWN:
		return "a globally unique device identifier; hosts sharing a shelf join on it"
	case v1.DriveIdentityStrength_DRIVE_IDENTITY_STRENGTH_SERIAL:
		return "vendor, model and serial; bridges and clones can repeat it"
	case v1.DriveIdentityStrength_DRIVE_IDENTITY_STRENGTH_PATH:
		return "only the attachment path; it changes with cabling and controller moves"
	case v1.DriveIdentityStrength_DRIVE_IDENTITY_STRENGTH_KERNEL_NAME:
		return "only the current kernel name; not stable across boots"
	case v1.DriveIdentityStrength_DRIVE_IDENTITY_STRENGTH_UNSPECIFIED:
	}
	return "no identity was established"
}

func driveTitle(record *v1.Record) string {
	switch {
	case record.GetEnclosure() != nil:
		return "Enclosure"
	case record.GetDriveSlot() != nil:
		return "Drive slot"
	}
	return "Physical drive"
}

func (row *observationRow) matchesDrive(query string) bool {
	record := row.record
	if enclosure := record.GetEnclosure(); enclosure != nil {
		return contains(query, enclosure.GetVendor(), enclosure.GetProduct(), record.GetId())
	}
	if slot := record.GetDriveSlot(); slot != nil {
		return contains(query, slot.GetLabel(), slot.GetDriveKey(), record.GetId())
	}
	drive := record.GetPhysicalDrive()
	identity := drive.GetDrive()
	if contains(query, identity.GetModel(), identity.GetSerial(), identity.GetWwn(), identity.GetKey()) {
		return true
	}
	for _, path := range drive.GetPaths() {
		if contains(query, path.GetBlockDevice(), path.GetByPath()) {
			return true
		}
	}
	return false
}

func (model *Model) driveDetails(text *detailText, row *observationRow) {
	switch value := row.record.GetValue().(type) {
	case *v1.Record_Enclosure:
		enclosureDetails(text, row.record.GetId(), value.Enclosure)
	case *v1.Record_DriveSlot:
		model.slotDetails(text, row.record, value.DriveSlot)
	case *v1.Record_PhysicalDrive:
		model.physicalDriveDetails(text, value.PhysicalDrive)
	}
}

func enclosureDetails(text *detailText, id string, enclosure *v1.Enclosure) {
	text.add("Product", enclosureName(enclosure)+" "+ui.Safe(enclosure.GetRevision()))
	text.measurement("Identifier", hexIdentifier(enclosure.LogicalIdentifier))
	text.add("Slots", strconv.FormatUint(uint64(enclosure.GetSlotCount()), 10)+" on one scale: "+
		slotSource(enclosure.GetSlotNumberSource()))
	read := enclosureRead(enclosure)
	tone := detailNormal
	if read.short != sesComplete {
		tone = detailWarning
	}
	text.addTone("Status", read.short+": "+read.why, tone)
	for _, processor := range enclosure.GetProcessors() {
		text.add("Processor", ui.Safe(processor.GetScsiAddress())+" "+ui.Safe(processor.GetGenericDevice())+" "+
			ui.Safe(processor.GetHostDriver())+" · "+processorRead(processor.GetRead()))
		if text.clipped {
			break
		}
	}
	for _, conflict := range enclosure.GetConflicts() {
		text.addTone("Conflict", conflict, detailWarning)
	}
	if !text.diagnostics() {
		return
	}
	text.add("Record ID", id)
	for _, evidence := range enclosure.GetMergeEvidence() {
		text.add("Merged by", evidence)
	}
	text.add("Scope", "A drive visible here is not necessarily used by this host. Slot keys match across hosts "+
		"only on the same number scale.")
}

func hexIdentifier(value *uint64) string {
	if value == nil {
		return absentText
	}
	return "0x" + strconv.FormatUint(*value, hexBase)
}

func (model *Model) slotDetails(text *detailText, record *v1.Record, slot *v1.DriveSlot) {
	text.add("Slot", slotName(record)+" · numbers: "+slotSource(slot.GetSlotNumberSource()))
	tone := detailNormal
	if slot.GetOccupancy() == v1.SlotOccupancy_SLOT_OCCUPANCY_UNSPECIFIED ||
		slot.GetOccupancy() == v1.SlotOccupancy_SLOT_OCCUPANCY_NO_OS_DEVICE {
		tone = detailWarning
	}
	text.addTone("Occupancy", occupancyShort(slot.GetOccupancy())+": "+occupancyMeaning(slot.GetOccupancy()), tone)
	if slot.OccupancyReason != nil {
		text.add("Why", slot.GetOccupancyReason())
	}
	evidence := client.DriveSlotEvidence(slot)
	if key := slot.GetDriveKey(); key != "" {
		text.add("Drive", model.rows.driveLabel(key))
		text.add("Evidence", evidenceShort(evidence)+": "+evidenceMeaning(evidence))
	}
	model.slotStatus(text, slot)
	for _, conflict := range slot.GetConflicts() {
		text.addTone("Conflict", conflict, detailWarning)
		if text.clipped {
			break
		}
	}
	if !text.diagnostics() {
		return
	}
	text.add("Record ID", record.GetId())
	text.measurement("Element", optionalCount(slot.ElementIndex != nil, uint64(slot.GetElementIndex()))+
		" · subenclosure "+optionalCount(slot.SubenclosureId != nil, uint64(slot.GetSubenclosureId())))
	for _, address := range slot.GetSasAddresses() {
		text.add("SAS address", "0x"+strconv.FormatUint(address, hexBase))
	}
}

// slotStatus shows SES status and indicators, or says why they are missing: never a healthy default.
func (model *Model) slotStatus(text *detailText, slot *v1.DriveSlot) {
	if slot.GetStatus() == v1.ElementStatus_ELEMENT_STATUS_UNSPECIFIED {
		text.addTone("Status", model.statusMissing(slot.GetEnclosureId()), detailWarning)
		return
	}
	tone := detailNormal
	switch slot.GetStatus() {
	case v1.ElementStatus_ELEMENT_STATUS_OK:
		tone = detailSuccess
	case v1.ElementStatus_ELEMENT_STATUS_CRITICAL, v1.ElementStatus_ELEMENT_STATUS_UNRECOVERABLE:
		tone = detailDanger
	case v1.ElementStatus_ELEMENT_STATUS_UNSPECIFIED, v1.ElementStatus_ELEMENT_STATUS_UNSUPPORTED,
		v1.ElementStatus_ELEMENT_STATUS_NONCRITICAL, v1.ElementStatus_ELEMENT_STATUS_NOT_INSTALLED,
		v1.ElementStatus_ELEMENT_STATUS_UNKNOWN, v1.ElementStatus_ELEMENT_STATUS_NOT_AVAILABLE,
		v1.ElementStatus_ELEMENT_STATUS_NO_ACCESS, v1.ElementStatus_ELEMENT_STATUS_RESERVED:
		tone = detailWarning
	}
	text.addTone("Status", enumWord(slot.GetStatus().String(), "ELEMENT_STATUS_"), tone)
	alarms := slotAlarms(slot)
	if slot.GetIdentify() {
		text.add("Identify", "locate indicator on")
	}
	if len(alarms) == 0 {
		text.add("Alarms", "none")
		return
	}
	text.addTone("Alarms", strings.Join(alarms, ", "), detailDanger)
}

// statusMissing explains a slot without SES status from its enclosure's processors.
func (model *Model) statusMissing(enclosureID string) string {
	for index := range model.rows.items {
		record := model.rows.items[index].record
		if enclosure := record.GetEnclosure(); enclosure != nil && record.GetId() == enclosureID {
			return enclosureRead(enclosure).why
		}
	}
	return "not read: the enclosure record is not loaded"
}

// driveLabel names a drive by its record: block devices and model, else its key.
func (rows *observationRows) driveLabel(key string) string {
	for index := range rows.items {
		if drive := rows.items[index].record.GetPhysicalDrive(); drive != nil && drive.GetDrive().GetKey() == key {
			ref := driveRef(drive)
			return drivePaths(drive) + " · " + optionalText(ref.Model != nil, ref.GetModel())
		}
	}
	return ui.Safe(key)
}

func (model *Model) slotOf(key string) string {
	for index := range model.rows.items {
		record := model.rows.items[index].record
		if slot := record.GetDriveSlot(); slot != nil && slot.GetDriveKey() == key {
			return slotName(record) + " · " + evidenceShort(client.DriveSlotEvidence(slot))
		}
	}
	return "no slot names this drive"
}

func (model *Model) physicalDriveDetails(text *detailText, drive *v1.PhysicalDrive) {
	identity := driveRef(drive)
	text.measurement("Model", optionalText(identity.Model != nil, identity.GetModel()))
	text.measurement("Vendor", optionalText(identity.Vendor != nil, identity.GetVendor()))
	text.measurement("Serial", optionalText(identity.Serial != nil, identity.GetSerial()))
	text.measurement("WWN", optionalText(identity.Wwn != nil, identity.GetWwn()))
	text.add("Identity", strengthName(identity.GetStrength())+": "+strengthMeaning(identity.GetStrength()))
	text.add("Transport", transportName(identity.GetTransport()))
	text.add("Slot", model.slotOf(identity.GetKey()))
	if alarms := slotAlarms(model.rows.slotByDrive[identity.GetKey()]); len(alarms) != 0 {
		text.addTone("Alarms", strings.Join(alarms, ", ")+" (reported by the enclosure for its slot)", detailDanger)
	}
	for _, path := range drive.GetPaths() {
		text.add("Path", ui.Safe(path.GetBlockDevice())+" · "+model.blockSummary(path.GetBlockDevice())+" · "+
			optionalText(path.State != nil, path.GetState()))
		if text.clipped {
			break
		}
	}
	if len(drive.GetMultipathDevices()) != 0 {
		text.add("Multipath", strings.Join(drive.GetMultipathDevices(), ", "))
	}
	for _, conflict := range drive.GetIdentityConflicts() {
		text.addTone("Conflict", conflict, detailWarning)
	}
	if !text.diagnostics() {
		return
	}
	text.add("Key", identity.GetKey())
	for _, path := range drive.GetPaths() {
		text.add("By-path", optionalText(path.ByPath != nil, path.GetByPath()))
		text.add("Controller", optionalText(path.HostDriver != nil, path.GetHostDriver())+" "+
			optionalText(path.ControllerPci != nil, path.GetControllerPci())+" · HBA bay "+
			optionalCount(path.FirmwareBay != nil, uint64(path.GetFirmwareBay())))
	}
	text.add("Scope", "Serial numbers and WWNs are sensitive hardware identifiers. A drive visible here is not "+
		"necessarily used by this host.")
}

// blockSummary describes the kernel block device of one path: size, partitions and what is stacked on it.
func (model *Model) blockSummary(name string) string {
	if model.drives.topology == nil {
		return unknownText
	}
	for _, disk := range model.drives.topology.Disks {
		if disk.GetName() != name {
			continue
		}
		text := optionalBytesPresent(
			disk.SizeBytes != nil,
			disk.GetSizeBytes(),
		) + " · " + strconv.Itoa(
			len(disk.GetPartitions()),
		) + " partitions"
		holders := slices.Clone(disk.GetHolders())
		for _, partition := range disk.GetPartitions() {
			holders = append(holders, partition.GetHolders()...)
		}
		if len(holders) != 0 {
			text += " · used by " + listPreview(holders, drivePathPreview)
		}
		return text
	}
	return "no block record"
}

// driveHeader is the two-line header over Drives: the collection policy and the read.
func (model *Model) driveHeader(width int) string {
	first := ui.Description(model.theme, "Policy", "passive: sysfs only, no command to any device · "+
		"SES enclosure reads not granted (enclosure_queries)")
	if model.enclosureQueriesGranted() {
		first = ui.DescriptionWarning(model.theme, "Policy", "SES enclosure reads granted: read-only commands to "+
			"enclosure processors; known risky families are refused")
	}
	counts := map[string]int{}
	for index := range model.rows.items {
		counts[driveTitle(model.rows.items[index].record)]++
	}
	second := ui.Description(model.theme, "Read", strconv.Itoa(counts["Enclosure"])+" enclosures · "+
		strconv.Itoa(counts["Drive slot"])+" slots · "+strconv.Itoa(counts["Physical drive"])+
		" drives · read once, r reads again; nothing polls")
	return ui.Clip(first, width) + "\n" + ui.Clip(second, width)
}
