package observations

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"
	"github.com/omniviewdev/systems-broker/pkg/extension"
	"github.com/omniviewdev/systems-broker/pkg/observation"

	"github.com/omniviewdev/systems-console/internal/pane"
	"github.com/omniviewdev/systems-console/internal/ui"
)

func hostRecord(host *v1.Host) *v1.Record {
	return &v1.Record{Id: "host", Value: &v1.Record_Host{Host: host}}
}

func metricText(t *testing.T, label string, host *v1.Host, health *healthRates) string {
	t.Helper()
	metric, found := healthMetricByLabel(label)
	if !found {
		t.Fatalf("no metric %q", label)
	}
	return metric.value(host, health)
}

// An older broker, a missing line and a measured zero must each read differently, and none of the
// first two may look like a zero.
func TestNodeHealthKeepsAbsentDistinctFromZero(t *testing.T) {
	t.Parallel()
	unsampled := &healthRates{}
	old := &v1.Host{}
	for _, label := range []string{"Free", "OOM kills", "Major faults", clockLabel, "Huge pages"} {
		if got := metricText(t, label, old, unsampled); strings.Contains(got, "0") {
			t.Errorf("%s from an older broker = %q", label, got)
		}
	}
	partial := &v1.Host{MemoryDetail: &v1.HostMemoryDetail{DirtyBytes: new(uint64(0))}, SwapInBytes: new(uint64(7))}
	if got := metricText(t, "Dirty", partial, unsampled); got != "0 B" {
		t.Errorf("measured zero dirty = %q", got)
	}
	if got := metricText(t, "Free", partial, unsampled); got != absentText {
		t.Errorf("missing MemFree line = %q", got)
	}
	if got := metricText(t, "Swap in rate", partial, unsampled); got != samplingText {
		t.Errorf("first collection rate = %q", got)
	}
	reset := &healthRates{sampled: true}
	if got := metricText(t, "Swap in rate", partial, reset); got != noRateText {
		t.Errorf("rate after a reset = %q", got)
	}
	if got := metricText(t, "Stall in interval", partial, reset); strings.Contains(got, "0.00%") {
		t.Errorf("stall without PSI = %q", got)
	}
}

func hostBatch(start, end, faults uint64) *v1.Batch {
	host := &v1.Host{Vmstat: &v1.HostVmstat{PageSizeBytes: 4096, MajorFaults: &faults, OomKills: new(uint64(2))}}
	return &v1.Batch{
		InstanceId: "broker", Metadata: &v1.Metadata{HostId: "host", BootId: "boot", Namespace: "ns"},
		CollectionStartMonotonicNs: start, CollectionEndMonotonicNs: end,
		Records: []*v1.Record{hostRecord(host)},
	}
}

// Rates come from the SDK between two collections of one source; another boot gives none.
func TestNodeHealthRatesNeedTwoCollectionsOfOneBoot(t *testing.T) {
	t.Parallel()
	model := New(nil, pane.Overview)
	model.active = 2 // Memory reads host.metrics.
	first := hostBatch(1_000_000_000, 1_001_000_000, 100)
	model.updateHealth(first.GetRecords(), first)
	host := first.GetRecords()[0].GetHost()
	if got := metricText(t, "Major faults", host, &model.health.rates); !strings.HasPrefix(got, samplingText) {
		t.Fatalf("first collection = %q", got)
	}
	second := hostBatch(3_000_000_000, 3_001_000_000, 120)
	model.updateHealth(second.GetRecords(), second)
	host = second.GetRecords()[0].GetHost()
	if got := metricText(t, "Major faults", host, &model.health.rates); !strings.HasPrefix(got, "10.0/s") {
		t.Fatalf("20 faults over 2 s = %q", got)
	}
	if got := metricText(t, "OOM kills", host, &model.health.rates); !strings.Contains(got, "+0 in the interval") {
		t.Fatalf("unchanged OOM kills = %q", got)
	}
	rebooted := hostBatch(5_000_000_000, 5_001_000_000, 5)
	rebooted.Metadata.BootId = "other"
	model.updateHealth(rebooted.GetRecords(), rebooted)
	host = rebooted.GetRecords()[0].GetHost()
	if got := metricText(t, "Major faults", host, &model.health.rates); !strings.HasPrefix(got, noRateText) {
		t.Fatalf("rate across a reboot = %q", got)
	}
}

func TestSensorShowsAValueOnlyWithStatusOK(t *testing.T) {
	t.Parallel()
	temperature := v1.SensorKind_SENSOR_KIND_TEMPERATURE
	cases := map[string]*v1.Sensor{
		"timed out": {Kind: temperature, Status: v1.SensorReadStatus_SENSOR_READ_STATUS_TIMED_OUT, Value: new(0.0)},
		"not read":  {Kind: temperature, Status: v1.SensorReadStatus_SENSOR_READ_STATUS_NOT_READ_WAKES_DEVICE},
		absentText:  {Kind: temperature, Status: v1.SensorReadStatus_SENSOR_READ_STATUS_OK},
		"0.0 °C":    {Kind: temperature, Status: v1.SensorReadStatus_SENSOR_READ_STATUS_OK, Value: new(0.0)},
		invalidNativeText: {
			Kind: temperature, Status: v1.SensorReadStatus_SENSOR_READ_STATUS_OK, Value: new(math.NaN()),
		},
		"1250 RPM": {
			Kind:   v1.SensorKind_SENSOR_KIND_FAN,
			Status: v1.SensorReadStatus_SENSOR_READ_STATUS_OK,
			Value:  new(1250.0),
		},
		"1.032 V": {
			Kind:   v1.SensorKind_SENSOR_KIND_VOLTAGE,
			Status: v1.SensorReadStatus_SENSOR_READ_STATUS_OK,
			Value:  new(1.032),
		},
	}
	for want, sensor := range cases {
		if got := sensorValue(sensor); got != want {
			t.Errorf("sensorValue = %q, want %q", got, want)
		}
	}
	quiet := &v1.Sensor{Alarm: new(false)}
	if got := alarmText(quiet); got != "none" {
		t.Errorf("reported clear alarm = %q", got)
	}
	if got := alarmText(&v1.Sensor{}); got != noValueCell {
		t.Errorf("alarm the driver does not provide = %q", got)
	}
	if got := alarmText(&v1.Sensor{Fault: new(true), MaximumAlarm: new(true)}); got != "FAULT MAX" {
		t.Errorf("raised alarms = %q", got)
	}
}

func TestZFSPoolStateKeepsAnUnknownWord(t *testing.T) {
	t.Parallel()
	if got := poolState(&v1.ZfsPool{StateText: "RESILVERING"}); got != "RESILVERING?" {
		t.Errorf("unknown state word = %q", got)
	}
	if got := poolState(&v1.ZfsPool{}); got != unknownText {
		t.Errorf("dropped state word = %q", got)
	}
	if got := poolState(&v1.ZfsPool{State: v1.ZfsPoolState_ZFS_POOL_STATE_DEGRADED}); got != "degraded" {
		t.Errorf("degraded = %q", got)
	}
	arc := &v1.ZfsArc{
		SizeBytes: new(uint64(8 << 30)), MinBytes: new(uint64(1 << 30)), MaxBytes: new(uint64(16 << 30)),
		EvictableBytes: new(uint64(3 << 30)), PageCachePercent: new(uint32(0)),
	}
	if got := reclaimable(arc); !strings.HasPrefix(got, "3.0 GiB") {
		t.Errorf("reclaimable = %q", got)
	}
	arc.PageCachePercent = new(uint32(5))
	if got := reclaimable(arc); !strings.Contains(got, "unknown") {
		t.Errorf("reclaimable with a page cache share = %q", got)
	}
}

const shelf = "enclosure/5003048001c0ffee"

func driveFixture(read v1.EnclosureRead) []*v1.Record {
	slot := func(id string, number uint32, occupancy v1.SlotOccupancy, key string) *v1.Record {
		value := &v1.DriveSlot{EnclosureId: shelf, SlotNumber: &number, Occupancy: occupancy}
		if key != "" {
			value.DriveKey, value.Join = &key, v1.SlotJoin_SLOT_JOIN_KERNEL_LINK_AND_FIRMWARE_BAY
		}
		return &v1.Record{Id: "slot" + shelf[len("enclosure"):] + id, Value: &v1.Record_DriveSlot{DriveSlot: value}}
	}
	return []*v1.Record{
		{Id: shelf, Value: &v1.Record_Enclosure{Enclosure: &v1.Enclosure{
			Vendor: new("EXAMPLE"), Product: new("SHELF-4SLOT"), SlotCount: 2,
			Processors: []*v1.EnclosureProcessor{{ScsiAddress: "6:0:24:0", Read: read}},
		}}},
		slot("/b1", 1, v1.SlotOccupancy_SLOT_OCCUPANCY_UNSPECIFIED, ""),
		slot("/b0", 0, v1.SlotOccupancy_SLOT_OCCUPANCY_OCCUPIED, "wwn:naa.5000c500a1b2c3e1"),
		{Id: "drive/wwn:naa.5000c500a1b2c3e1", Value: &v1.Record_PhysicalDrive{PhysicalDrive: &v1.PhysicalDrive{
			Drive: &v1.DriveRef{
				Key: "wwn:naa.5000c500a1b2c3e1", Model: new("ST12000NM0027"),
				Strength: v1.DriveIdentityStrength_DRIVE_IDENTITY_STRENGTH_WWN,
			},
			Paths: []*v1.DrivePath{{BlockDevice: "sdb"}},
		}}},
	}
}

func detailOf(model *Model, row int) string {
	model.table.SetIndex(row, &model.rows)
	model.details = true
	model.Resize(model.width, model.height)
	return ansi.Strip(model.View().Content)
}

// Without the enclosure query grant a slot has no SES status; the console says why instead of a status.
func TestDriveSlotsSayWhyStatusIsMissing(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		want string
		read v1.EnclosureRead
	}{
		{"not granted", v1.EnclosureRead_ENCLOSURE_READ_NOT_GRANTED},
		{"reset on SES", v1.EnclosureRead_ENCLOSURE_READ_REFUSED_KNOWN_RISK},
	} {
		read, want := test.read, test.want
		model := PresentForTest(pane.Overview, 6, driveFixture(read), &v1.Batch{Metadata: &v1.Metadata{}})
		model.Resize(160, 40)
		list := ansi.Strip(model.View().Content)
		enclosure := strings.Index(list, "SHELF-4SLOT")
		first, second := strings.Index(list, "slot 0"), strings.Index(list, "slot 1")
		if enclosure < 0 || first < enclosure || second < first || !strings.Contains(list, "sdb · ST12000NM0027") {
			t.Fatalf("drive order or slot naming:\n%s", list)
		}
		if !strings.Contains(list, "passive: sysfs only") {
			t.Fatalf("the default collection policy is not stated:\n%s", list)
		}
		if detail := strings.Join(strings.Fields(detailOf(model, 2)), " "); !strings.Contains(detail, want) {
			t.Errorf("%v: slot detail does not say %q:\n%s", read, want, detail)
		}
	}
}

// An older broker that does not know a probe is a stated state, not an error badge or an empty table.
func TestUnknownProbeIsNotSupportedRatherThanAnError(t *testing.T) {
	t.Parallel()
	for active := range destinationViews(pane.Overview) {
		model := PresentForTest(pane.Overview, active, nil, nil)
		model.bound = true
		model.acceptOpen(openedMsg{stamp: model.stamp(), err: &client.Error{
			Code: v1.Code_NOT_FOUND, Message: "unknown probe", Reason: extension.ReasonUnknownProbe,
		}})
		view := ansi.Strip(model.View().Content)
		if !strings.Contains(view, "Not supported by this broker") || strings.Contains(view, "ERROR") {
			t.Errorf("%s: %q", model.current().name, view)
		}
		if model.observationTone() == detailDanger {
			t.Errorf("%s: an older broker is shown as a failure", model.current().name)
		}
	}
	model := PresentForTest(pane.Overview, 7, nil, nil)
	model.bound = true
	model.acceptOpen(openedMsg{stamp: model.stamp(), err: &client.Error{
		Code: v1.Code_NOT_FOUND, Message: "ZFS kernel statistics are absent; the zfs module is not loaded",
	}})
	if view := ansi.Strip(model.View().Content); !strings.Contains(view, "Not available on this host") {
		t.Errorf("host without ZFS: %q", view)
	}
	drives := PresentForTest(pane.Overview, 6, nil, nil)
	drives.bound = true
	drives.acceptDrives(&drivesMsg{stamp: drives.stamp(), err: &client.Error{
		Code: v1.Code_UNSUPPORTED, Message: "broker does not support drive topology",
	}})
	if view := ansi.Strip(drives.View().Content); !strings.Contains(view, "Not supported by this broker") {
		t.Errorf("drive topology on an older broker: %q", view)
	}
}

// A narrow terminal shows a window of tabs that always holds the active one, and every line fits.
func TestTabsAndNodeViewsFitNarrowTerminals(t *testing.T) {
	t.Parallel()
	views := destinationViews(pane.Overview)
	for width := compactTabsMinimumWidth; width <= 120; width++ {
		for active := range views {
			model := New(ui.NewTheme(true, true), pane.Overview)
			model.active, model.width = active, width
			tabs := ansi.Strip(model.tabs())
			if !strings.Contains(tabs, views[active].name) || ansi.StringWidth(tabs) > width {
				t.Fatalf("width %d active %s: %q", width, views[active].name, tabs)
			}
		}
	}
	for _, size := range [][2]int{{80, 24}, {60, 20}, {44, 12}} {
		model := PresentForTest(pane.Overview, 6, driveFixture(v1.EnclosureRead_ENCLOSURE_READ_NOT_GRANTED),
			&v1.Batch{Metadata: &v1.Metadata{}})
		for _, details := range []bool{false, true} {
			model.details = details
			model.Resize(size[0], size[1])
			for line := range strings.SplitSeq(model.View().Content, "\n") {
				if ansi.StringWidth(line) > size[0] {
					t.Fatalf("%dx%d details=%v: line wider than the terminal: %q", size[0], size[1], details, line)
				}
			}
		}
	}
}

// An empty physical drive record must render in every form without a panic.
func TestEmptyPhysicalDriveRendersEverywhere(t *testing.T) {
	t.Parallel()
	records := []*v1.Record{
		{Id: "drive/x", Value: &v1.Record_PhysicalDrive{PhysicalDrive: &v1.PhysicalDrive{}}},
		{Id: "slot/s/b0", Value: &v1.Record_DriveSlot{DriveSlot: &v1.DriveSlot{DriveKey: new("x")}}},
	}
	model := PresentForTest(pane.Overview, 6, records, &v1.Batch{Metadata: &v1.Metadata{}})
	for _, mode := range [][2]bool{{false, false}, {true, false}, {true, true}} {
		model.details, model.detailDiagnostics = mode[0], mode[1]
		for row := range model.rows.Len() {
			model.table.SetIndex(row, &model.rows)
			model.Resize(120, 40)
			_ = model.View()
		}
	}
}

func diskDetailText(disk *v1.Disk, health *healthRates) string {
	text := detailText{width: 400}
	diskHealthDetails(&text, disk, health)
	var out strings.Builder
	for _, line := range text.lines {
		out.WriteString(line.label + " " + line.value + "\n")
	}
	return out.String()
}

// A counter the kernel does not report reads differently from a counter that went back.
func TestAbsentCounterIsNotReportedRatherThanNoRate(t *testing.T) {
	t.Parallel()
	health := &healthRates{sampled: true}
	health.Disks = []observation.DiskHealthRate{{Name: "sr0"}}
	absent := diskDetailText(&v1.Disk{Name: "sr0"}, health)
	if !strings.Contains(absent, "Flush/s not reported by this kernel") || strings.Contains(absent, "Flush/s no rate") {
		t.Errorf("absent flush counter:\n%s", absent)
	}
	if !strings.Contains(absent, "Queue avg not reported by this kernel") {
		t.Errorf("absent weighted I/O time:\n%s", absent)
	}
	reset := diskDetailText(&v1.Disk{Name: "sr0", Flushes: new(uint64(3)), FlushTimeNs: new(uint64(9))}, health)
	if !strings.Contains(reset, "Flush/s "+noRateText) {
		t.Errorf("present counter without a rate:\n%s", reset)
	}
	host := &v1.Host{Vmstat: &v1.HostVmstat{PageSizeBytes: 4096}}
	if got := metricText(t, "Major faults", host, health); !strings.HasPrefix(got, notByKernelText) {
		t.Errorf("absent major faults = %q", got)
	}
	if got := metricText(t, "Swap in rate", host, health); got != notByKernelText {
		t.Errorf("absent swap-in counter = %q", got)
	}
}

// An ARC whose hits and misses did not change between two collections had no lookups; that is not "no rate".
func TestUnchangedArcCountersMeanNoLookups(t *testing.T) {
	t.Parallel()
	model := New(nil, pane.Overview)
	model.active = 7 // ZFS
	arc := func(start uint64) *v1.Batch {
		return &v1.Batch{
			InstanceId: "broker", Metadata: &v1.Metadata{HostId: "host", BootId: "boot", Namespace: "ns"},
			CollectionStartMonotonicNs: start, CollectionEndMonotonicNs: start + 1_000_000,
			Records: []*v1.Record{{Id: "zfs-arc", Value: &v1.Record_ZfsArc{ZfsArc: &v1.ZfsArc{
				Hits: new(uint64(50)), Misses: new(uint64(5)),
			}}}},
		}
	}
	for _, batch := range []*v1.Batch{arc(1_000_000_000), arc(3_000_000_000)} {
		model.updateHealth(batch.GetRecords(), batch)
	}
	if got := hitRatio(&model.health.rates, ratioOverall); got != "no lookups in the interval" {
		t.Errorf("unchanged ARC = %q", got)
	}
}

// Two processors of one shelf that contradict each other can hide an alarm, so the list flags the slot and
// says what contradicts.
func TestConflictingSlotIsFlaggedInTheList(t *testing.T) {
	t.Parallel()
	records := driveFixture(v1.EnclosureRead_ENCLOSURE_READ_COMPLETE)
	const conflict = "processors report different element status"
	records[1].GetDriveSlot().Conflicts = []string{conflict}
	model := PresentForTest(pane.Overview, 6, records, &v1.Batch{Metadata: &v1.Metadata{}})
	model.Resize(160, 40)
	if list := ansi.Strip(model.View().Content); !strings.Contains(list, "conflict: "+conflict) {
		t.Errorf("list does not name the conflict:\n%s", list)
	}
	flagged := 0
	for index := range model.rows.Len() {
		if model.rows.Danger(index) {
			flagged++
		}
	}
	if flagged != 1 {
		t.Errorf("%d rows flagged, want the slot only", flagged)
	}
}

// A failed slot and the drive it names are flagged in the list itself, in the danger colour, before anyone
// opens the detail of the slot.
func TestFailedSlotsAndTheirDrivesAreFlaggedInTheList(t *testing.T) {
	t.Parallel()
	records := driveFixture(v1.EnclosureRead_ENCLOSURE_READ_COMPLETE)
	named := records[2].GetDriveSlot()
	named.Status, named.PredictedFailure = v1.ElementStatus_ELEMENT_STATUS_OK, new(true)
	pulled := records[1].GetDriveSlot()
	pulled.Occupancy, pulled.Status = v1.SlotOccupancy_SLOT_OCCUPANCY_NO_OS_DEVICE, v1.ElementStatus_ELEMENT_STATUS_CRITICAL
	pulled.FaultSensed = new(true)
	model := PresentForTest(pane.Overview, 6, records, &v1.Batch{Metadata: &v1.Metadata{}})
	model.Resize(160, 40)
	list := ansi.Strip(model.View().Content)
	for _, want := range []string{
		"critical · fault sensed · no OS device", "predicted failure · occupied",
		"predicted failure · sdb",
	} {
		if !strings.Contains(list, want) {
			t.Errorf("list does not say %q:\n%s", want, list)
		}
	}
	flagged := map[string]bool{}
	for index := range model.rows.Len() {
		if model.rows.Danger(index) {
			flagged[model.rows.at(index).record.GetId()] = true
		}
	}
	if len(flagged) != 3 || !flagged["drive/wwn:naa.5000c500a1b2c3e1"] || flagged[shelf] {
		t.Errorf("danger rows = %v", flagged)
	}
}

// Rates name the interval they average over, so a value after a pause of the machine is read as such.
func TestRatesNameTheirInterval(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		want string
		span time.Duration
	}{
		{"2.5 s", 2500 * time.Millisecond},
		{"5 s", 5 * time.Second},
		{"59 s", 59 * time.Second},
		{"10 min", 10 * time.Minute},
		{"2 h 5 min", 2*time.Hour + 5*time.Minute},
	} {
		if got := spanText(test.span); got != test.want {
			t.Errorf("spanText(%v) = %q, want %q", test.span, got, test.want)
		}
	}
	model := New(nil, pane.Overview)
	model.active = 2
	first, second := hostBatch(1_000_000_000, 1_001_000_000, 100), hostBatch(601_000_000_000, 601_001_000_000, 160)
	model.updateHealth(first.GetRecords(), first)
	model.updateHealth(second.GetRecords(), second)
	model.rebuild(second.GetRecords())
	for index := range model.rows.items {
		row := &model.rows.items[index]
		if row.metric == "Major faults" {
			if got := model.rows.hostValue(row).text; !strings.HasSuffix(got, "over 10 min") {
				t.Errorf("major faults after a 10 min gap = %q", got)
			}
		}
		if row.metric == "Free" && strings.Contains(model.rows.hostValue(row).text, "over") {
			t.Error("a gauge names an interval")
		}
	}
	disk := diskDetailText(&v1.Disk{Name: "sda", WeightedIoTimeNs: new(uint64(1))},
		&healthRates{sampled: true, interval: 5 * time.Second, Disks: []observation.DiskHealthRate{{Name: "sda"}}})
	if !strings.Contains(disk, "over 5 s") {
		t.Errorf("disk rates without their interval:\n%s", disk)
	}
}
