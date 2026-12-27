package observations

import (
	"context"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	probeDiskDetails      = "host.disk-details"
	probeInterfaceDetail  = "network.interface-details"
	deviceDetailsTimeout  = 5 * time.Second
	bitsPerKilobit        = 1000
	deviceNotGrantedText  = "not granted: profile device_details (--device-details with --local)"
	deviceNotReportedText = "no verified details for this device in the unary listing"
)

type deviceState uint8

const (
	deviceNotRequested deviceState = iota
	deviceNotGranted
	deviceLoading
	deviceLoaded
	deviceFailed
)

// deviceDetails holds the independently granted unary device listing. Mount paths
// live only here; nothing is retained after the view changes or closes.
type deviceDetails struct {
	disks   map[string]*v1.DiskDetails
	links   map[string]*v1.InterfaceDetails
	failure string
	state   deviceState
	partial bool
}

type detailsMsg struct {
	err     error
	records []*v1.Record
	stamp   messageStamp
	partial bool
}

func linkKey(index uint32, name string) string {
	return strconv.FormatUint(uint64(index), 10) + ":" + name
}

// deviceProbe returns the unary details probe paired with the active view, or "".
func (model *Model) deviceProbe() string {
	switch model.current().mode {
	case diskRows:
		return probeDiskDetails
	case interfaceRows:
		return probeInterfaceDetail
	case hostRows, cpuRows, mountRows, routeRows, neighborRows, socketRows, identityRows, capabilityRows,
		schemaRows, metadataRows, diagnosticRows, historyRows, traceAccessRows, pressureRows, logRows, groupRows,
		memoryRows, zfsRows, sensorRows, driveRows, policyRows, policyRecordRows:
		return ""
	}
	return ""
}

// startDevices begins the paired unary listing only when the profile grants it.
func (model *Model) startDevices() tea.Cmd {
	model.devices = deviceDetails{}
	probe := model.deviceProbe()
	if probe == "" || model.session == nil {
		return nil
	}
	server := model.session.Server()
	if server == nil || !server.DeviceDetails {
		model.devices.state = deviceNotGranted
		return nil
	}
	model.devices.state = deviceLoading
	broker, stamp, parent := model.session.Client(), model.stamp(), model.view.ctx
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, deviceDetailsTimeout)
		defer cancel()
		batch, err := broker.Call(ctx, &v1.Request{Probe: probe, Operation: v1.Operation_LIST})
		return detailsMsg{
			stamp: stamp, err: err, records: batch.GetRecords(),
			partial: batch.GetMetadata().GetPartial() || batch.GetSyncState() == v1.SyncState_PARTIAL,
		}
	}
}

func (model *Model) acceptDevices(message *detailsMsg) {
	if !model.accepts(message.stamp) {
		return
	}
	if message.err != nil {
		model.devices = deviceDetails{state: deviceFailed, failure: "unavailable: " + operationError(message.err)}
		return
	}
	devices := deviceDetails{state: deviceLoaded, partial: message.partial}
	for _, record := range message.records {
		if disk := record.GetDiskDetails(); disk != nil {
			if devices.disks == nil {
				devices.disks = make(map[string]*v1.DiskDetails)
			}
			devices.disks[disk.GetName()] = disk
		}
		if link := record.GetInterfaceDetails(); link != nil {
			if devices.links == nil {
				devices.links = make(map[string]*v1.InterfaceDetails)
			}
			devices.links[linkKey(link.GetIndex(), link.GetName())] = link
		}
	}
	model.devices = devices
}

// deviceNote explains why no per-device facts can be shown; blocked is false when a lookup is meaningful.
type deviceNote struct {
	text    string
	tone    detailTone
	blocked bool
}

func (devices *deviceDetails) unavailable() deviceNote {
	switch devices.state {
	case deviceNotRequested:
		return deviceNote{text: notRequestedText, tone: detailWarning, blocked: true}
	case deviceNotGranted:
		return deviceNote{text: deviceNotGrantedText, tone: detailWarning, blocked: true}
	case deviceLoading:
		return deviceNote{text: "loading…", tone: detailWarning, blocked: true}
	case deviceFailed:
		return deviceNote{text: devices.failure, tone: detailDanger, blocked: true}
	case deviceLoaded:
		return deviceNote{}
	}
	return deviceNote{}
}

func diskLocation(location v1.DiskLocation) string {
	switch location {
	case v1.DiskLocation_DISK_LOCATION_INTERNAL:
		return "internal"
	case v1.DiskLocation_DISK_LOCATION_EXTERNAL:
		return "external"
	case v1.DiskLocation_DISK_LOCATION_UNSPECIFIED:
		return unknownText
	}
	return unknownText
}

func diskMedium(medium v1.DiskMedium) string {
	switch medium {
	case v1.DiskMedium_DISK_MEDIUM_SSD:
		return "SSD"
	case v1.DiskMedium_DISK_MEDIUM_HDD:
		return "HDD"
	case v1.DiskMedium_DISK_MEDIUM_UNSPECIFIED:
		return unknownText
	}
	return unknownText
}

func interfaceKind(kind v1.InterfaceKind) string {
	switch kind {
	case v1.InterfaceKind_INTERFACE_KIND_WIFI:
		return "Wi-Fi"
	case v1.InterfaceKind_INTERFACE_KIND_ETHERNET:
		return "Ethernet"
	case v1.InterfaceKind_INTERFACE_KIND_LOOPBACK:
		return "loopback"
	case v1.InterfaceKind_INTERFACE_KIND_BRIDGE:
		return "bridge"
	case v1.InterfaceKind_INTERFACE_KIND_TUNNEL:
		return "tunnel"
	case v1.InterfaceKind_INTERFACE_KIND_UNSPECIFIED:
		return unknownText
	}
	return unknownText
}

func (devices *deviceDetails) diskFacts(text *detailText, name string) {
	if note := devices.unavailable(); note.blocked {
		text.addTone("Details", note.text, note.tone)
		return
	}
	disk := devices.disks[name]
	if disk == nil {
		text.addTone("Details", deviceNotReportedText, detailWarning)
		return
	}
	text.measurement("Location", diskLocation(disk.GetLocation()))
	text.measurement("Medium", diskMedium(disk.GetMedium()))
	if disk.GetVirtualDevice() {
		text.add("Virtual", "virtual whole disk; no physical medium or location implied")
	}
	for _, volume := range disk.GetVolumes() {
		text.add("Volume", ui.Safe(volume.GetMount())+" · avail "+
			optionalBytesPresent(volume.AvailableBytes != nil, volume.GetAvailableBytes())+" / total "+
			optionalBytesPresent(volume.TotalBytes != nil, volume.GetTotalBytes()))
	}
	if len(disk.GetVolumes()) == 0 {
		text.addTone("Volume", "no verified local mounts reported", detailWarning)
	}
	if devices.partial {
		text.addTone("Coverage", "PARTIAL device listing; absent rows are not proof of absence", detailWarning)
	}
}

func (devices *deviceDetails) linkFacts(text *detailText, network *v1.Interface) {
	if note := devices.unavailable(); note.blocked {
		text.addTone("Kind", note.text, note.tone)
		return
	}
	link := devices.links[linkKey(network.GetIndex(), network.GetName())]
	if link == nil {
		text.addTone("Kind", deviceNotReportedText, detailWarning)
		return
	}
	text.measurement("Kind", interfaceKind(link.GetKind()))
}

func optionalBytesPresent(present bool, value uint64) string {
	if !present {
		return absentText
	}
	return ui.Bytes(value)
}

// linkSpeed formats reported capacity, not throughput. Absent is not zero.
func linkSpeed(present bool, bitsPerSecond uint64) string {
	if !present {
		return absentText
	}
	switch {
	case bitsPerSecond >= bitsPerKilobit*bitsPerKilobit*bitsPerKilobit:
		return trimFloat(float64(bitsPerSecond)/(bitsPerKilobit*bitsPerKilobit*bitsPerKilobit)) + " Gb/s"
	case bitsPerSecond >= bitsPerKilobit*bitsPerKilobit:
		return trimFloat(float64(bitsPerSecond)/(bitsPerKilobit*bitsPerKilobit)) + " Mb/s"
	}
	return strconv.FormatUint(bitsPerSecond, 10) + " b/s"
}

func trimFloat(value float64) string {
	return strings.TrimSuffix(strconv.FormatFloat(value, 'f', 1, 64), ".0")
}
