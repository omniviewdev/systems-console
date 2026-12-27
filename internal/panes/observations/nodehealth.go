package observations

import (
	"math"
	"strconv"
	"strings"
	"time"

	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/observation"
)

const (
	queueDepthWidth = 7
	halves          = 2
	deviceNameWidth = 10
	linkRoleWidth   = 16
	depthPrecision  = 2
	latencyScale    = 1e3
	noLinkText      = "no link"
	notSampledCell  = "?"
	noValueCell     = "—"
)

// healthState keeps the previous collection of the active probe so the SDK can derive rates.
type healthState struct {
	previous *observation.NodeHealthSample
	rates    healthRates
}

// updateHealth derives the SDK's node health rates from the committed records of a host, disk,
// interface or ZFS watch. Each collection carries its own monotonic window; the SDK refuses
// another boot, a reset counter or an interval its windows make too uncertain.
func (model *Model) updateHealth(records []*v1.Record, batch *v1.Batch) {
	metadata := batch.GetMetadata()
	cut := &observation.ProbeCut{
		Probe: model.current().probe, HostID: metadata.GetHostId(), BootID: metadata.GetBootId(),
		Namespace: metadata.GetNamespace(), CaptureStartNs: batch.GetCollectionStartMonotonicNs(),
		CaptureEndNs: batch.GetCollectionEndMonotonicNs(), ObservedUnixNano: metadata.GetObservedUnixNano(),
		Records: records,
	}
	sample := &observation.NodeHealthSample{Instance: batch.GetInstanceId()}
	switch cut.Probe {
	case probeHostMetrics:
		sample.Host = cut
	case probeHostDisks:
		sample.Disks = cut
	case probeNetworkInterfaces:
		sample.Interfaces = cut
	case probeHostZFS:
		sample.ZFS = cut
	default:
		return
	}
	previous := model.health.previous
	if previous != nil && sameCollection(previous, cut) {
		return
	}
	model.health.rates = healthRates{
		NodeHealthRates: observation.NodeHealthDelta(previous, sample), sampled: previous != nil,
	}
	if previous != nil {
		model.health.rates.markIdleArc(previous.ZFS, sample.ZFS)
		model.health.rates.interval = collectionInterval(previous, cut)
	}
	model.health.previous = sample
}

// collectionInterval is the time between the midpoints of the previous and the current collection of one
// probe, as the SDK measures it; zero when either window is unknown or time did not advance.
func collectionInterval(previous *observation.NodeHealthSample, cut *observation.ProbeCut) time.Duration {
	for _, old := range [...]*observation.ProbeCut{previous.Host, previous.Disks, previous.Interfaces, previous.ZFS} {
		if old == nil || old.Probe != cut.Probe || old.CaptureEndNs == 0 || cut.CaptureEndNs == 0 {
			continue
		}
		before := old.CaptureStartNs/halves + old.CaptureEndNs/halves
		after := cut.CaptureStartNs/halves + cut.CaptureEndNs/halves
		if after <= before {
			return 0
		}
		elapsed := after - before
		if elapsed > math.MaxInt64 {
			return 0
		}
		return time.Duration(elapsed)
	}
	return 0
}

// sameCollection reports a batch that belongs to a collection already sampled.
func sameCollection(previous *observation.NodeHealthSample, cut *observation.ProbeCut) bool {
	for _, old := range [...]*observation.ProbeCut{previous.Host, previous.Disks, previous.Interfaces, previous.ZFS} {
		if old != nil && old.Probe == cut.Probe && old.CaptureEndNs == cut.CaptureEndNs {
			return true
		}
	}
	return false
}

func (health *healthRates) disk(name string) *observation.DiskHealthRate {
	if health == nil {
		return nil
	}
	for index := range health.Disks {
		if health.Disks[index].Name == name {
			return &health.Disks[index]
		}
	}
	return nil
}

func (health *healthRates) link(network *v1.Interface) *observation.LinkHealthRate {
	if health == nil {
		return nil
	}
	for index := range health.Interfaces {
		rate := &health.Interfaces[index]
		if rate.Index == network.GetIndex() && rate.Name == network.GetName() &&
			rate.Namespace == network.GetNamespace() {
			return rate
		}
	}
	return nil
}

func diskCells(disk *v1.Disk, health *healthRates, cells []string) {
	cells[0] = known(disk.GetName())
	cells[1], cells[2] = reportedBytes(disk.GetReadBytes()), reportedBytes(disk.GetWriteBytes())
	cells[3], cells[4] = reportedNumber(disk.GetReads()), reportedNumber(disk.GetWrites())
	cells[5] = notSampledCell
	if health != nil && health.sampled {
		cells[5] = noValueCell
		if rate := health.disk(disk.GetName()); rate != nil && rate.QueueDepth != nil {
			cells[5] = strconv.FormatFloat(*rate.QueueDepth, 'f', depthPrecision, 64)
		}
	}
}

func diskHealthDetails(text *detailText, disk *v1.Disk, health *healthRates) {
	number := absentText
	if disk.Major != nil && disk.Minor != nil {
		number = strconv.FormatUint(uint64(disk.GetMajor()), 10) + ":" + strconv.FormatUint(uint64(disk.GetMinor()), 10)
	}
	text.measurement("Device no.", number)
	text.measurement("Merged", "reads "+optionalCount(disk.ReadsMerged != nil, disk.GetReadsMerged())+" · writes "+
		optionalCount(disk.WritesMerged != nil, disk.GetWritesMerged()))
	text.measurement("Queue time", nanosText(disk.WeightedIoTimeNs, " cumulative, weighted by queue depth"))
	text.measurement(
		"Discards",
		optionalCount(
			disk.Discards != nil,
			disk.GetDiscards(),
		)+" · merged "+optionalCount(
			disk.DiscardsMerged != nil,
			disk.GetDiscardsMerged(),
		)+
			" · "+optionalBytesPresent(
			disk.DiscardBytes != nil,
			disk.GetDiscardBytes(),
		)+" · "+nanosText(
			disk.DiscardTimeNs,
			"",
		),
	)
	text.measurement(
		"Flushes",
		optionalCount(disk.Flushes != nil, disk.GetFlushes())+" · "+nanosText(disk.FlushTimeNs, ""),
	)
	rate := health.disk(disk.GetName())
	if health == nil || !health.sampled {
		text.measurement("Interval", samplingText)
		return
	}
	if rate == nil {
		text.measurement("Interval", noRateText)
		return
	}
	queue := notByKernelText
	if disk.WeightedIoTimeNs != nil {
		queue = floatText(rate.QueueDepth, depthPrecision, " requests in the interval")
	}
	text.measurement("Queue avg", queue+health.over())
	discards := notByKernelText
	if disk.Discards != nil {
		discards = health.rateCount(rate.DiscardsPerSecond, "") + " · " +
			health.counterBytes(disk.DiscardBytes != nil, rate.DiscardBytesPerSecond) + " · " +
			latency(disk.DiscardTimeNs != nil, rate.DiscardsPerSecond, rate.DiscardSeconds)
	}
	text.measurement("Discard/s", discards+health.over())
	flushes := notByKernelText
	if disk.Flushes != nil {
		flushes = health.rateCount(rate.FlushesPerSecond, "") + " · " +
			latency(disk.FlushTimeNs != nil, rate.FlushesPerSecond, rate.FlushSeconds)
	}
	text.measurement("Flush/s", flushes+health.over())
}

func nanosText(value *uint64, suffix string) string {
	if value == nil {
		return absentText
	}
	return seconds(*value) + suffix
}

func floatText(value *float64, precision int, suffix string) string {
	if value == nil {
		return noRateText
	}
	return strconv.FormatFloat(*value, 'f', precision, 64) + suffix
}

// latency is the mean time of the requests completed in the interval. It names why there is none: the
// kernel prints no time counter, no request completed, or the counters have no rate.
func latency(timePresent bool, requests, value *float64) string {
	switch {
	case !timePresent:
		return "time " + notByKernelText
	case value != nil:
		return strconv.FormatFloat(*value*latencyScale, 'f', depthPrecision, 64) + " ms each"
	case requests != nil && *requests == 0:
		return "no request completed"
	}
	return "time: " + noRateText
}

func interfaceCells(network *v1.Interface, role string, cells []string) {
	cells[0], cells[1] = known(network.GetName()), "down"
	if network.GetUp() {
		cells[1] = "up"
		if network.Carrier != nil && !network.GetCarrier() {
			cells[1] = noLinkText
		}
	}
	cells[2] = role
	cells[3] = listPreview(network.GetAddresses(), addressPreviewCount)
	cells[4] = interfaceCounter(network, network.GetRxBytes())
	cells[5] = interfaceCounter(network, network.GetTxBytes())
}

// interfaceName resolves an interface index in the same namespace from the loaded rows.
func (rows *observationRows) interfaceName(namespace string, index uint32) string {
	if rows != nil {
		for item := range rows.items {
			if link := rows.items[item].record.GetInterface(); link != nil &&
				link.GetIndex() == index && link.GetNamespace() == namespace {
				return known(link.GetName())
			}
		}
	}
	return "#" + strconv.FormatUint(uint64(index), 10)
}

// linkRole is the short relation of one link: a VLAN on its parent, a bond or bridge, or a member.
func (rows *observationRows) linkRole(network *v1.Interface) string {
	namespace := network.GetNamespace()
	switch {
	case network.GetVlan() != nil && network.ParentIndex != nil:
		return "vlan " + strconv.FormatUint(uint64(network.GetVlan().GetId()), 10) + " on " +
			rows.interfaceName(namespace, network.GetParentIndex())
	case network.GetVlan() != nil:
		return "vlan " + strconv.FormatUint(uint64(network.GetVlan().GetId()), 10)
	case network.GetBond() != nil:
		return "bond " + bondMode(network.GetBond().GetMode())
	case network.GetBridge() != nil:
		return "bridge"
	case network.MasterIndex != nil:
		return "in " + rows.interfaceName(namespace, network.GetMasterIndex())
	case network.LinkKind != nil:
		return known(network.GetLinkKind())
	case network.Carrier != nil || network.GetErrors() != nil:
		return "device"
	}
	return noValueCell
}

func (rows *observationRows) linkDetails(text *detailText, network *v1.Interface) {
	var health *healthRates
	if rows != nil {
		health = rows.health
	}
	rate := health.link(network)
	text.measurement("Carrier", carrierText(network, health, rate))
	text.measurement("Link kind", optionalText(network.LinkKind != nil,
		network.GetLinkKind())+linkKindNote(network))
	if network.MasterIndex != nil {
		text.add("Member of", rows.interfaceName(network.GetNamespace(), network.GetMasterIndex())+
			" ("+optionalText(network.MemberKind != nil, network.GetMemberKind())+")")
	}
	if network.ParentIndex != nil {
		text.add("Parent", rows.interfaceName(network.GetNamespace(), network.GetParentIndex()))
	}
	text.measurement("Duplex", duplexName(network.GetDuplex()))
	errorDetails(text, network.GetErrors(), health, rate)
	rows.relationDetails(text, network)
}

func linkKindNote(network *v1.Interface) string {
	if network.LinkKind == nil && (network.Carrier != nil || network.GetErrors() != nil) {
		return " · a device without a link type, such as hardware or loopback"
	}
	return ""
}

func carrierText(network *v1.Interface, health *healthRates, rate *observation.LinkHealthRate) string {
	text := absentText
	if network.Carrier != nil {
		text = "down: no physical link"
		if network.GetCarrier() {
			text = "up"
		}
	}
	if network.CarrierChanges != nil {
		text += " · changes " + strconv.FormatUint(uint64(network.GetCarrierChanges()), 10)
		if delta := linkDelta(health, rate, "flaps", func(r *observation.LinkHealthRate) *uint64 {
			return r.CarrierChanges
		}); delta != "" {
			text += " (" + delta + ")"
		}
	}
	if network.CarrierUpCount != nil && network.CarrierDownCount != nil {
		text += " · gained " + strconv.FormatUint(uint64(network.GetCarrierUpCount()), 10) + " · lost " +
			strconv.FormatUint(uint64(network.GetCarrierDownCount()), 10)
	}
	return text
}

// linkDelta names a non-zero change over the last interval; a rising value is a flapping link or bad
// cabling. It is empty for no change or no measurement.
func linkDelta(
	health *healthRates, rate *observation.LinkHealthRate, name string, read func(*observation.LinkHealthRate) *uint64,
) string {
	if health == nil || !health.sampled || rate == nil || read(rate) == nil || *read(rate) == 0 {
		return ""
	}
	return name + " +" + strconv.FormatUint(*read(rate), 10)
}

// errorChanges lists the error classes that rose over the last interval.
func errorChanges(health *healthRates, rate *observation.LinkHealthRate) string {
	switch {
	case health == nil || !health.sampled:
		return samplingText
	case rate == nil:
		return noRateText
	}
	var changes []string
	for _, class := range []struct {
		read func(*observation.LinkHealthRate) *uint64
		name string
	}{
		{func(r *observation.LinkHealthRate) *uint64 { return r.RxCRCErrors }, "CRC"},
		{func(r *observation.LinkHealthRate) *uint64 { return r.RxFrameErrors }, "frame"},
		{func(r *observation.LinkHealthRate) *uint64 { return r.RxLengthErrors }, "length"},
		{func(r *observation.LinkHealthRate) *uint64 { return r.RxMissedErrors }, "missed"},
		{func(r *observation.LinkHealthRate) *uint64 { return r.TxCarrierErrors }, "carrier"},
		{func(r *observation.LinkHealthRate) *uint64 { return r.Collisions }, "collisions"},
	} {
		if delta := linkDelta(health, rate, class.name, class.read); delta != "" {
			changes = append(changes, delta)
		}
	}
	if len(changes) == 0 {
		return "none in the interval"
	}
	return strings.Join(changes, " · ") + " in the interval"
}

func errorDetails(
	text *detailText, counters *v1.InterfaceErrorCounters, health *healthRates, rate *observation.LinkHealthRate,
) {
	if counters == nil {
		text.measurement("Link errs", absentText)
		return
	}
	text.measurement("Link errs", "CRC "+strconv.FormatUint(counters.GetRxCrcErrors(), 10)+
		" · frame "+strconv.FormatUint(counters.GetRxFrameErrors(), 10)+
		" · length "+strconv.FormatUint(counters.GetRxLengthErrors(), 10)+
		" · missed "+strconv.FormatUint(counters.GetRxMissedErrors(), 10)+
		" · carrier "+strconv.FormatUint(counters.GetTxCarrierErrors(), 10)+
		" · collisions "+strconv.FormatUint(counters.GetCollisions(), 10))
	text.measurement("Error Δ", errorChanges(health, rate)+health.over())
	nohandler := absentText
	if counters.RxNohandler != nil {
		nohandler = strconv.FormatUint(counters.GetRxNohandler(), 10)
	}
	text.measurement("Other errs", "overrun "+strconv.FormatUint(counters.GetRxOverErrors(), 10)+
		" · RX FIFO "+strconv.FormatUint(counters.GetRxFifoErrors(), 10)+
		" · TX FIFO "+strconv.FormatUint(counters.GetTxFifoErrors(), 10)+
		" · aborted "+strconv.FormatUint(counters.GetTxAbortedErrors(), 10)+
		" · heartbeat "+strconv.FormatUint(counters.GetTxHeartbeatErrors(), 10)+
		" · late collisions "+strconv.FormatUint(counters.GetTxWindowErrors(), 10)+
		" · no handler "+nohandler)
}

func (rows *observationRows) relationDetails(text *detailText, network *v1.Interface) {
	namespace := network.GetNamespace()
	if bond := network.GetBond(); bond != nil {
		active := "none"
		if bond.ActiveMemberIndex != nil {
			active = rows.interfaceName(namespace, bond.GetActiveMemberIndex())
		}
		text.add("Bond", bondMode(bond.GetMode())+" · active "+active+" · MII "+
			optionalCount(bond.MiiMonitorMs != nil, uint64(bond.GetMiiMonitorMs()))+" ms · min links "+
			optionalCount(bond.MinLinks != nil, uint64(bond.GetMinLinks()))+" · LACP aggregator "+
			optionalCount(bond.LacpAggregatorId != nil, uint64(bond.GetLacpAggregatorId()))+" with "+
			optionalCount(bond.LacpPorts != nil, uint64(bond.GetLacpPorts()))+" ports")
	}
	if member := network.GetBondMember(); member != nil {
		text.add("Bond member", bondMemberState(member.GetState())+" · link "+bondMemberLink(member.GetLink())+
			" · failures "+optionalCount(member.LinkFailures != nil, uint64(member.GetLinkFailures()))+
			" · aggregator "+optionalCount(member.LacpAggregatorId != nil, uint64(member.GetLacpAggregatorId())))
	}
	if bridge := network.GetBridge(); bridge != nil {
		text.add("Bridge", "STP "+onOff(bridge.StpEnabled, bridge.GetStpEnabled())+" · VLAN filtering "+
			onOff(bridge.VlanFiltering, bridge.GetVlanFiltering())+" · default PVID "+
			optionalCount(bridge.DefaultPvid != nil, uint64(bridge.GetDefaultPvid())))
	}
	if port := network.GetBridgePort(); port != nil {
		text.add("Bridge port", "spanning tree "+bridgePortState(port.GetState()))
	}
	if vlan := network.GetVlan(); vlan != nil {
		text.add("VLAN", strconv.FormatUint(uint64(vlan.GetId()), 10)+" · "+
			optionalText(vlan.Protocol != nil, vlan.GetProtocol()))
	}
}

func onOff(present *bool, value bool) string {
	switch {
	case present == nil:
		return unknownText
	case value:
		return "on"
	}
	return "off"
}

func enumWord(name, prefix string) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimPrefix(name, prefix)), "_", "-")
}

func duplexName(duplex v1.InterfaceDuplex) string {
	switch duplex {
	case v1.InterfaceDuplex_INTERFACE_DUPLEX_FULL:
		return "full"
	case v1.InterfaceDuplex_INTERFACE_DUPLEX_HALF:
		return "half"
	case v1.InterfaceDuplex_INTERFACE_DUPLEX_UNSPECIFIED:
		return "not reported (no driver value, link down, or not hardware)"
	}
	return unknownText
}

func bondMode(mode v1.BondMode) string {
	switch mode {
	case v1.BondMode_BOND_MODE_LACP:
		return "802.3ad"
	case v1.BondMode_BOND_MODE_UNSPECIFIED:
		return unknownText
	case v1.BondMode_BOND_MODE_BALANCE_RR, v1.BondMode_BOND_MODE_ACTIVE_BACKUP, v1.BondMode_BOND_MODE_BALANCE_XOR,
		v1.BondMode_BOND_MODE_BROADCAST, v1.BondMode_BOND_MODE_BALANCE_TLB, v1.BondMode_BOND_MODE_BALANCE_ALB:
	}
	return enumWord(mode.String(), "BOND_MODE_")
}

func bondMemberState(state v1.BondMemberState) string {
	if state == v1.BondMemberState_BOND_MEMBER_STATE_UNSPECIFIED {
		return "role unknown"
	}
	return enumWord(state.String(), "BOND_MEMBER_STATE_")
}

func bondMemberLink(link v1.BondMemberLink) string {
	if link == v1.BondMemberLink_BOND_MEMBER_LINK_UNSPECIFIED {
		return unknownText
	}
	return enumWord(link.String(), "BOND_MEMBER_LINK_")
}

func bridgePortState(state v1.BridgePortState) string {
	if state == v1.BridgePortState_BRIDGE_PORT_STATE_UNSPECIFIED {
		return unknownText
	}
	return enumWord(state.String(), "BRIDGE_PORT_STATE_")
}
