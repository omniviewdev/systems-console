package observations

import (
	"strconv"

	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/observation"

	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	probeHostZFS    = "host.zfs"
	zfsObjectWidth  = 16
	zfsStateWidth   = 14
	zfsCacheName    = "ARC cache"
	hitRatioLabel   = "hit "
	notProvidedText = "not provided"
)

// nodeColumns returns the table of a node health view that lists records rather than metrics.
func nodeColumns(mode rowMode) []ui.Column {
	switch mode {
	case sensorRows:
		return sensorColumns()
	case driveRows:
		return driveColumns()
	case policyRows, policyRecordRows:
		return policyColumns(mode)
	case hostRows, cpuRows, mountRows, diskRows, interfaceRows, routeRows, neighborRows, socketRows,
		identityRows, capabilityRows, schemaRows, metadataRows, diagnosticRows, historyRows, traceAccessRows,
		pressureRows, logRows, groupRows, memoryRows, zfsRows:
	}
	return zfsColumns()
}

// nodeTitle names the selected row of a node health view in the detail frame.
func nodeTitle(row *observationRow) string {
	switch {
	case row.mode == memoryRows:
		return "Memory · " + row.metric
	case row.record.GetZfsArc() != nil:
		return "ZFS cache"
	case row.record.GetZfsPool() != nil:
		return "ZFS pool"
	case row.record.GetSensor() != nil:
		return sensorLabel
	}
	return driveTitle(row.record)
}

func zfsColumns() []ui.Column {
	return []ui.Column{
		{Title: "Object", Width: 0, Min: zfsObjectWidth},
		{Title: "State", Width: zfsStateWidth},
		{Title: detailColumn, Width: 0},
	}
}

func zfsCells(record *v1.Record, health *healthRates, cells []string) {
	if arc := record.GetZfsArc(); arc != nil {
		cells[0] = zfsCacheName
		cells[1] = optionalBytesPresent(arc.SizeBytes != nil, arc.GetSizeBytes())
		cells[2] = "max " + optionalBytesPresent(
			arc.MaxBytes != nil,
			arc.GetMaxBytes(),
		) + " · target " + optionalBytesPresent(
			arc.TargetBytes != nil,
			arc.GetTargetBytes(),
		) + " · " +
			hitRatioLabel + hitRatio(health, ratioOverall)
		return
	}
	pool := record.GetZfsPool()
	cells[0] = known(pool.GetName())
	cells[1] = poolState(pool)
	cells[2] = poolMeaning(pool.GetState())
}

// arcRatio selects the overall ARC hit ratio or the one of demand data reads.
type arcRatio uint8

const (
	ratioOverall arcRatio = iota
	ratioDemandData
)

// hitRatio is hits over lookups in the last interval. Counters that did not move between two collections
// mean no lookups, whatever the interval; any other missing ratio has no rate.
func hitRatio(health *healthRates, which arcRatio) string {
	if health == nil || !health.sampled {
		return samplingText
	}
	value, idle := health.ZfsArcHitRatio, health.arcIdle
	if which == ratioDemandData {
		value, idle = health.ZfsArcDemandDataHitRatio, health.demandIdle
	}
	switch {
	case value != nil:
		return percent(*value * percentScale)
	case idle:
		return "no lookups in the interval"
	}
	return noRateText
}

// unmoved reports two present counter pairs that are equal: nothing happened between the collections.
func unmoved(oldHits, newHits, oldMisses, newMisses *uint64) bool {
	return oldHits != nil && newHits != nil && oldMisses != nil && newMisses != nil &&
		*oldHits == *newHits && *oldMisses == *newMisses
}

// arcOf returns the ARC record of a ZFS cut, or nil.
func arcOf(cut *observation.ProbeCut) *v1.ZfsArc {
	if cut == nil {
		return nil
	}
	for _, record := range cut.Records {
		if arc := record.GetZfsArc(); arc != nil {
			return arc
		}
	}
	return nil
}

// markIdleArc records whether the ARC counters stood still between two ZFS collections.
func (health *healthRates) markIdleArc(previous, current *observation.ProbeCut) {
	before, after := arcOf(previous), arcOf(current)
	if before == nil || after == nil || previous.HostID != current.HostID || previous.BootID != current.BootID {
		return
	}
	health.arcIdle = unmoved(before.Hits, after.Hits, before.Misses, after.Misses)
	health.demandIdle = unmoved(before.DemandDataHits, after.DemandDataHits,
		before.DemandDataMisses, after.DemandDataMisses)
}

func poolState(pool *v1.ZfsPool) string {
	if pool.GetState() == v1.ZfsPoolState_ZFS_POOL_STATE_UNSPECIFIED {
		if pool.GetStateText() == "" {
			return unknownText
		}
		return ui.Safe(pool.GetStateText()) + "?"
	}
	return enumWord(pool.GetState().String(), "ZFS_POOL_STATE_")
}

func poolMeaning(state v1.ZfsPoolState) string {
	switch state {
	case v1.ZfsPoolState_ZFS_POOL_STATE_ONLINE:
		return "every device works"
	case v1.ZfsPoolState_ZFS_POOL_STATE_DEGRADED:
		return "a device failed; redundancy keeps the pool working"
	case v1.ZfsPoolState_ZFS_POOL_STATE_FAULTED:
		return "the pool cannot be used: data or a log is corrupt"
	case v1.ZfsPoolState_ZFS_POOL_STATE_OFFLINE:
		return "the pool's devices are offline"
	case v1.ZfsPoolState_ZFS_POOL_STATE_REMOVED:
		return "a device was removed"
	case v1.ZfsPoolState_ZFS_POOL_STATE_UNAVAIL:
		return "the pool cannot open enough devices"
	case v1.ZfsPoolState_ZFS_POOL_STATE_SPLIT:
		return "the pool was split off another pool"
	case v1.ZfsPoolState_ZFS_POOL_STATE_SUSPENDED:
		return "I/O is suspended after device failures"
	case v1.ZfsPoolState_ZFS_POOL_STATE_TRANSITIONING:
		return "the pool is being imported or exported"
	case v1.ZfsPoolState_ZFS_POOL_STATE_UNKNOWN:
		return "OpenZFS itself reports UNKNOWN"
	case v1.ZfsPoolState_ZFS_POOL_STATE_UNSPECIFIED:
		return "a state word this broker does not know"
	}
	return "a state word this broker does not know"
}

func poolTone(state v1.ZfsPoolState) detailTone {
	switch state {
	case v1.ZfsPoolState_ZFS_POOL_STATE_ONLINE:
		return detailSuccess
	case v1.ZfsPoolState_ZFS_POOL_STATE_DEGRADED, v1.ZfsPoolState_ZFS_POOL_STATE_TRANSITIONING,
		v1.ZfsPoolState_ZFS_POOL_STATE_UNSPECIFIED, v1.ZfsPoolState_ZFS_POOL_STATE_UNKNOWN,
		v1.ZfsPoolState_ZFS_POOL_STATE_SPLIT:
		return detailWarning
	case v1.ZfsPoolState_ZFS_POOL_STATE_FAULTED, v1.ZfsPoolState_ZFS_POOL_STATE_OFFLINE,
		v1.ZfsPoolState_ZFS_POOL_STATE_REMOVED, v1.ZfsPoolState_ZFS_POOL_STATE_UNAVAIL,
		v1.ZfsPoolState_ZFS_POOL_STATE_SUSPENDED:
		return detailDanger
	}
	return detailWarning
}

func zfsDetails(text *detailText, record *v1.Record, health *healthRates) {
	if arc := record.GetZfsArc(); arc != nil {
		arcDetails(text, arc, health)
		return
	}
	pool := record.GetZfsPool()
	text.add("Pool", pool.GetName())
	text.addTone("State", poolState(pool)+" · "+poolMeaning(pool.GetState()), poolTone(pool.GetState()))
	if pool.GetState() == v1.ZfsPoolState_ZFS_POOL_STATE_UNSPECIFIED {
		text.measurement("Native word", optionalText(pool.GetStateText() != "", pool.GetStateText()))
	}
	text.add("Scope", "Kernel pool state only. Configuration and the device tree come from the Proxmox API.")
	if !text.diagnostics() {
		return
	}
	text.add("Record ID", record.GetId())
	text.add("Identity", "With OpenZFS 2.2 and later the ID holds the pool GUID: a pool destroyed and created "+
		"again under the same name is a new record.")
}

func arcDetails(text *detailText, arc *v1.ZfsArc, health *healthRates) {
	text.measurement("Size", optionalBytesPresent(arc.SizeBytes != nil, arc.GetSizeBytes()))
	text.measurement("Target", optionalBytesPresent(arc.TargetBytes != nil, arc.GetTargetBytes()))
	text.measurement(
		"Min / max",
		optionalBytesPresent(
			arc.MinBytes != nil,
			arc.GetMinBytes(),
		)+" / "+optionalBytesPresent(
			arc.MaxBytes != nil,
			arc.GetMaxBytes(),
		),
	)
	text.measurement(
		"Data / meta",
		optionalBytesPresent(
			arc.DataBytes != nil,
			arc.GetDataBytes(),
		)+" / "+optionalBytesPresent(
			arc.MetadataBytes != nil,
			arc.GetMetadataBytes(),
		),
	)
	text.measurement("Evictable", optionalBytesPresent(arc.EvictableBytes != nil, arc.GetEvictableBytes()))
	text.measurement("Reclaimable", reclaimable(arc))
	text.measurement("Hit ratio", hitRatio(health, ratioOverall)+health.over())
	text.measurement("Demand data", hitRatio(health, ratioDemandData)+health.over())
	text.measurement(
		"Hits / misses",
		optionalCount(
			arc.Hits != nil,
			arc.GetHits(),
		)+" / "+optionalCount(
			arc.Misses != nil,
			arc.GetMisses(),
		)+" since load",
	)
	text.measurement(
		"L2 cache",
		optionalBytesPresent(
			arc.L2SizeBytes != nil,
			arc.GetL2SizeBytes(),
		)+" · hits "+optionalCount(
			arc.L2Hits != nil,
			arc.GetL2Hits(),
		)+
			" · misses "+optionalCount(
			arc.L2Misses != nil,
			arc.GetL2Misses(),
		),
	)
	text.measurement(
		"Throttles",
		optionalCount(arc.MemoryThrottleCount != nil, arc.GetMemoryThrottleCount())+" writes throttled by low memory",
	)
	growth := absentText
	if arc.NoGrow != nil {
		growth = "may grow"
		if arc.GetNoGrow() {
			growth = "held: memory is short"
		}
	}
	text.measurement("Growth", growth)
	text.add("Meaning", "The ARC lives outside the page cache, so MemAvailable does not count it although "+
		"the kernel can shrink the reclaimable part.")
	if !text.diagnostics() {
		return
	}
	available := absentText
	if arc.MemoryAvailableBytes != nil {
		available = signedBytes(arc.GetMemoryAvailableBytes())
	}
	text.measurement("ZFS free", available+" (OpenZFS's own figure; negative wants to shrink)")
	text.measurement(
		"Demand meta",
		optionalCount(arc.DemandMetadataHits != nil, arc.GetDemandMetadataHits())+" hits / "+
			optionalCount(arc.DemandMetadataMisses != nil, arc.GetDemandMetadataMisses())+" misses",
	)
	text.measurement("Prefetch", "data "+optionalCount(arc.PrefetchDataHits != nil, arc.GetPrefetchDataHits())+"/"+
		optionalCount(
			arc.PrefetchDataMisses != nil,
			arc.GetPrefetchDataMisses(),
		)+" · meta "+optionalCount(arc.PrefetchMetadataHits != nil, arc.GetPrefetchMetadataHits())+"/"+
		optionalCount(arc.PrefetchMetadataMisses != nil, arc.GetPrefetchMetadataMisses())+" hits/misses")
	text.measurement("PC percent", optionalCount(arc.PageCachePercent != nil, uint64(arc.GetPageCachePercent())))
	text.measurement("Module", optionalText(arc.ModuleVersion != nil, arc.GetModuleVersion()))
}

// reclaimable follows OpenZFS: the clean part, never below the floor. With a page cache share
// configured the floor needs host memory detail from another probe, which this view does not read.
func reclaimable(arc *v1.ZfsArc) string {
	if value := observation.ZfsArcReclaimableBytes(arc, nil); value != nil {
		return ui.Bytes(*value) + " the kernel can take back"
	}
	if arc.GetPageCachePercent() != 0 {
		return "unknown here: zfs_arc_pc_percent " + strconv.FormatUint(uint64(arc.GetPageCachePercent()), 10) +
			" ties the floor to the page cache"
	}
	return absentText
}

func signedBytes(value int64) string {
	if value < 0 {
		return "-" + ui.Bytes(uint64(-value))
	}
	return ui.Bytes(uint64(value))
}

// zfsHeader is the two-line header over ZFS: the cache size and what MemAvailable leaves out.
func (model *Model) zfsHeader(width int) string {
	var arc *v1.ZfsArc
	for index := range model.rows.items {
		if value := model.rows.items[index].record.GetZfsArc(); value != nil {
			arc = value
			break
		}
	}
	first := ui.DescriptionWarning(model.theme, "ARC", "no cache record in this collection")
	if arc != nil {
		first = ui.Description(
			model.theme,
			"ARC",
			optionalBytesPresent(arc.SizeBytes != nil, arc.GetSizeBytes())+" of max "+
				optionalBytesPresent(arc.MaxBytes != nil, arc.GetMaxBytes())+" · reclaimable "+reclaimable(arc),
		)
	}
	second := ui.Description(model.theme, "Memory", "the ARC is outside MemAvailable; pools show kernel state only")
	return ui.Clip(first, width) + "\n" + ui.Clip(second, width)
}
