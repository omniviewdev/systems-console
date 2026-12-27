package observations

import (
	"strconv"
	"strings"
	"time"

	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/observation"

	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	notInReportText = "not reported (Linux only; an older broker omits it)"
	noRateText      = "no rate (counter reset, another boot, or an uncertain interval)"
	notByKernelText = "not reported by this kernel"
	clockLabel      = "Clock"
	perSecond       = "/s"
	ratePrecision   = 1
	ppmPrecision    = 3
)

// healthMetric is one row of the node health tables: a label, its meaning, and a value read from the
// host record and the SDK's rates. An absent native value is never shown as zero.
type healthMetric struct {
	value   func(host *v1.Host, health *healthRates) string
	label   string
	meaning string
	// rate marks a value measured between two collections; it names the interval it averages over.
	rate bool
}

// healthRates holds the SDK's rates between the last two collections, and whether a previous
// collection exists at all: without one a rate is still being sampled, not missing.
type healthRates struct {
	observation.NodeHealthRates

	// interval is the time between the midpoints of the two collections; zero when unknown.
	interval time.Duration
	sampled  bool
	// arcIdle and demandIdle mark ARC counters that did not move between the two collections.
	arcIdle, demandIdle bool
}

func memoryMetrics() []healthMetric {
	return append(meminfoMetrics(), vmstatMetrics()...)
}

func meminfoMetrics() []healthMetric {
	detail := func(read func(*v1.HostMemoryDetail) *uint64) func(*v1.Host, *healthRates) string {
		return func(host *v1.Host, _ *healthRates) string {
			if host.GetMemoryDetail() == nil {
				return notInReportText
			}
			return optionalBytes(read(host.GetMemoryDetail()))
		}
	}
	return []healthMetric{
		{
			label: "Free", meaning: "MemFree: memory used for nothing at all; low free memory alone is normal",
			value: detail(func(d *v1.HostMemoryDetail) *uint64 { return d.FreeBytes }),
		},
		{
			label: "Buffers", meaning: "Buffers: block device metadata cache",
			value: detail(func(d *v1.HostMemoryDetail) *uint64 { return d.BuffersBytes }),
		},
		{
			label: "Page cache", meaning: "Cached: file pages, including shared memory and tmpfs; excludes swap cache",
			value: detail(func(d *v1.HostMemoryDetail) *uint64 { return d.CachedBytes }),
		},
		{
			label: "Swap cache", meaning: "SwapCached: swapped-out memory that is also still in memory",
			value: detail(func(d *v1.HostMemoryDetail) *uint64 { return d.SwapCachedBytes }),
		},
		{
			label: "Dirty", meaning: "Dirty: modified file pages waiting to be written",
			value: detail(func(d *v1.HostMemoryDetail) *uint64 { return d.DirtyBytes }),
		},
		{
			label: "Writeback", meaning: "Writeback: pages being written now",
			value: detail(func(d *v1.HostMemoryDetail) *uint64 { return d.WritebackBytes }),
		},
		{
			label: "Anonymous", meaning: "AnonPages: process memory without a file, such as heaps and VM RAM",
			value: detail(func(d *v1.HostMemoryDetail) *uint64 { return d.AnonBytes }),
		},
		{
			label: "Mapped files", meaning: "Mapped: files mapped into process memory",
			value: detail(func(d *v1.HostMemoryDetail) *uint64 { return d.MappedBytes }),
		},
		{
			label: "Shared memory", meaning: "Shmem: shared memory and tmpfs; reclaim can only swap it out",
			value: detail(func(d *v1.HostMemoryDetail) *uint64 { return d.ShmemBytes }),
		},
		{
			label: "Slab reclaimable", meaning: "SReclaimable: kernel slab memory that reclaim can free",
			value: detail(func(d *v1.HostMemoryDetail) *uint64 { return d.SlabReclaimableBytes }),
		},
		{
			label: "Slab unreclaimable", meaning: "SUnreclaim: kernel slab memory that reclaim cannot free",
			value: detail(func(d *v1.HostMemoryDetail) *uint64 { return d.SlabUnreclaimableBytes }),
		},
		{
			label: "Kernel stacks", meaning: "KernelStack: one stack per thread",
			value: detail(func(d *v1.HostMemoryDetail) *uint64 { return d.KernelStackBytes }),
		},
		{
			label: "Page tables", meaning: "PageTables: memory that maps virtual to physical pages",
			value: detail(func(d *v1.HostMemoryDetail) *uint64 { return d.PageTablesBytes }),
		},
		{
			label: "Unevictable", meaning: "Unevictable: memory reclaim cannot evict, such as locked pages",
			value: detail(func(d *v1.HostMemoryDetail) *uint64 { return d.UnevictableBytes }),
		},
		{
			label: "Commit limit", meaning: "CommitLimit: the allocation limit under strict overcommit (mode 2) only",
			value: detail(func(d *v1.HostMemoryDetail) *uint64 { return d.CommitLimitBytes }),
		},
		{
			label: "Committed", meaning: "Committed_AS: memory promised to all processes; above the commit limit " +
				"is normal unless overcommit mode 2 is set",
			value: detail(func(d *v1.HostMemoryDetail) *uint64 { return d.CommittedAsBytes }),
		},
		{
			label: "Transparent huge", meaning: "AnonHugePages: transparent huge pages in anonymous memory",
			value: detail(func(d *v1.HostMemoryDetail) *uint64 { return d.AnonHugePagesBytes }),
		},
		{
			label: "Huge pages", meaning: "Preallocated huge pages of the default size (counts), and their size",
			value: hugePages,
		},
		{
			label: "Hugetlb", meaning: "Hugetlb: memory held by huge pages of all sizes",
			value: detail(func(d *v1.HostMemoryDetail) *uint64 { return d.HugeTlbBytes }),
		},
	}
}

func hugePages(host *v1.Host, _ *healthRates) string {
	detail := host.GetMemoryDetail()
	if detail == nil {
		return notInReportText
	}
	return "total " + optionalCount(
		detail.HugePagesTotal != nil,
		detail.GetHugePagesTotal(),
	) + " · free " + optionalCount(
		detail.HugePagesFree != nil,
		detail.GetHugePagesFree(),
	) +
		" · reserved " + optionalCount(
		detail.HugePagesReserved != nil,
		detail.GetHugePagesReserved(),
	) + " · surplus " +
		optionalCount(
			detail.HugePagesSurplus != nil,
			detail.GetHugePagesSurplus(),
		) + " · size " + optionalBytesPresent(
		detail.HugePageSizeBytes != nil,
		detail.GetHugePageSizeBytes(),
	)
}

func vmstatMetrics() []healthMetric {
	return []healthMetric{
		{
			label: "OOM kills",
			rate:  true,
			meaning: "Processes killed by the kernel out-of-memory killer since boot, for host " +
				"memory and for a group's memory.max alike; the change is over the last interval",
			value: oomKills,
		},
		{
			label:   "Major faults",
			rate:    true,
			meaning: "Page faults that needed a read from disk or swap",
			value:   majorFaults,
		},
		{
			label: "Swap in rate", rate: true, meaning: "Bytes read from swap per second over the last interval",
			value: func(host *v1.Host, r *healthRates) string {
				return r.counterBytes(host.SwapInBytes != nil, r.SwapInBytesPerSecond)
			},
		},
		{
			label: "Swap out rate", rate: true, meaning: "Bytes written to swap per second over the last interval",
			value: func(host *v1.Host, r *healthRates) string {
				return r.counterBytes(host.SwapOutBytes != nil, r.SwapOutBytesPerSecond)
			},
		},
		{
			label: "Reclaim background",
			rate:  true,
			meaning: "Pages scanned and freed per second by kswapd, the background " +
				"reclaimer; this is normal under memory use",
			value: func(host *v1.Host, r *healthRates) string {
				vmstat := host.GetVmstat()
				if vmstat == nil {
					return notInReportText
				}
				return "scanned " + r.counter(vmstat.ScannedKswapdPages != nil, r.ScannedKswapdPagesPerSecond,
					" pages") + " · freed " + r.counter(vmstat.ReclaimedKswapdPages != nil,
					r.ReclaimedKswapdPagesPerSecond, " pages")
			},
		},
		{
			label: "Reclaim direct",
			rate:  true,
			meaning: "Pages scanned and freed per second by tasks that had to reclaim " +
				"before an allocation could succeed; these tasks stall",
			value: func(host *v1.Host, r *healthRates) string {
				vmstat := host.GetVmstat()
				if vmstat == nil {
					return notInReportText
				}
				return "scanned " + r.counter(vmstat.ScannedDirectPages != nil, r.ScannedDirectPagesPerSecond,
					" pages") + " · freed " + r.counter(vmstat.ReclaimedDirectPages != nil,
					r.ReclaimedDirectPagesPerSecond, " pages")
			},
		},
		{
			label: "Allocation stalls", rate: true, meaning: "Allocations that entered direct reclaim, per second",
			value: func(host *v1.Host, r *healthRates) string {
				vmstat := host.GetVmstat()
				if vmstat == nil {
					return notInReportText
				}
				return r.counter(vmstat.AllocationStalls != nil, r.AllocationStallsPerSecond, "")
			},
		},
		{
			label: "Refaults", meaning: "Evicted pages needed again since boot; a fast rise means memory is too short",
			value: refaults,
		},
		{label: "Page size", meaning: "Base page size of the page counters", value: pageSize},
	}
}

func oomKills(host *v1.Host, rates *healthRates) string {
	vmstat := host.GetVmstat()
	if vmstat == nil {
		return notInReportText
	}
	if vmstat.OomKills == nil {
		return notByKernelText
	}
	text := strconv.FormatUint(vmstat.GetOomKills(), 10) + " since boot"
	switch {
	case !rates.sampled:
		return text + " · " + samplingText
	case rates.OOMKills == nil:
		return text + " · change unknown"
	}
	return text + " · +" + strconv.FormatUint(*rates.OOMKills, 10) + " in the interval"
}

func majorFaults(host *v1.Host, rates *healthRates) string {
	vmstat := host.GetVmstat()
	if vmstat == nil {
		return notInReportText
	}
	if vmstat.MajorFaults == nil {
		return notByKernelText
	}
	return rates.rateCount(rates.MajorFaultsPerSecond, "") + " · " +
		strconv.FormatUint(vmstat.GetMajorFaults(), 10) + " since boot"
}

func refaults(host *v1.Host, _ *healthRates) string {
	vmstat := host.GetVmstat()
	if vmstat == nil {
		return notInReportText
	}
	return "anonymous " + optionalCount(vmstat.RefaultsAnon != nil, vmstat.GetRefaultsAnon()) + " · file " +
		optionalCount(vmstat.RefaultsFile != nil, vmstat.GetRefaultsFile())
}

func pageSize(host *v1.Host, _ *healthRates) string {
	vmstat := host.GetVmstat()
	switch {
	case vmstat == nil:
		return notInReportText
	case vmstat.GetPageSizeBytes() == 0:
		return unknownText
	}
	return ui.Bytes(vmstat.GetPageSizeBytes())
}

func clockMetrics() []healthMetric {
	return []healthMetric{
		{label: clockLabel, meaning: "Kernel clock discipline from a read-only adjtimex call; the time daemon " +
			"(chrony, ntpd, timesyncd) sets these values", value: clockState},
		{
			label: "Clock offset", meaning: "Last phase offset the time daemon handed to the kernel",
			value: func(host *v1.Host, _ *healthRates) string {
				return clockValue(host, func(clock *v1.HostClock) string {
					return signedDuration(clock.GetOffsetNs())
				})
			},
		},
		{
			label: "Clock max error", meaning: "Maximum error bound; the kernel grows it by 500 ppm until the " +
				"daemon updates it, and marks the clock unsynchronized at 16 s",
			value: func(host *v1.Host, _ *healthRates) string {
				return clockValue(host, func(clock *v1.HostClock) string {
					return durationText(clock.GetMaximumErrorNs())
				})
			},
		},
		{
			label: "Clock est. error", meaning: "The time daemon's estimated error",
			value: func(host *v1.Host, _ *healthRates) string {
				return clockValue(host, func(clock *v1.HostClock) string {
					return durationText(clock.GetEstimatedErrorNs())
				})
			},
		},
		{
			label: "Clock frequency", meaning: "Total frequency correction in parts per million; positive speeds " +
				"the clock up",
			value: func(host *v1.Host, _ *healthRates) string {
				return clockValue(host, func(clock *v1.HostClock) string {
					return strconv.FormatFloat(clock.GetFrequencyPpm(), 'f', ppmPrecision, 64) + " ppm"
				})
			},
		},
		{
			label: "TAI offset", meaning: "TAI minus UTC as the kernel knows it; zero when never set",
			value: func(host *v1.Host, _ *healthRates) string {
				return clockValue(host, func(clock *v1.HostClock) string {
					if clock.GetTaiOffsetSeconds() == 0 {
						return "0 s (never set)"
					}
					return strconv.FormatInt(int64(clock.GetTaiOffsetSeconds()), 10) + " s"
				})
			},
		},
	}
}

func clockValue(host *v1.Host, format func(*v1.HostClock) string) string {
	if host.GetClock() == nil {
		return "not reported (Linux only; absent when the read failed or an older broker)"
	}
	return format(host.GetClock())
}

func clockState(host *v1.Host, _ *healthRates) string {
	return clockValue(host, func(clock *v1.HostClock) string {
		state := clockStateName(clock.GetState())
		if !clock.GetSynchronized() {
			return "NOT synchronized · " + state
		}
		return "synchronized · " + state
	})
}

func clockStateName(state v1.ClockState) string {
	switch state {
	case v1.ClockState_CLOCK_STATE_OK:
		return "no leap second pending"
	case v1.ClockState_CLOCK_STATE_INSERT_LEAP:
		return "leap second insert at midnight"
	case v1.ClockState_CLOCK_STATE_DELETE_LEAP:
		return "leap second delete at midnight"
	case v1.ClockState_CLOCK_STATE_LEAP_IN_PROGRESS:
		return "leap second in progress"
	case v1.ClockState_CLOCK_STATE_LEAP_OCCURRED:
		return "leap second occurred"
	case v1.ClockState_CLOCK_STATE_ERROR:
		return "clock error state"
	case v1.ClockState_CLOCK_STATE_UNSPECIFIED:
		return "state unknown to this broker"
	}
	return "state unknown to this broker"
}

func signedDuration(nanoseconds int64) string {
	if nanoseconds > 0 {
		return "+" + time.Duration(nanoseconds).String()
	}
	return time.Duration(nanoseconds).String()
}

func durationText(nanoseconds uint64) string {
	if nanoseconds > uint64(1<<63-1) {
		return "more than " + time.Duration(1<<63-1).String()
	}
	return time.Duration(nanoseconds).String()
}

func psiMetrics() []healthMetric {
	return []healthMetric{
		{
			label: "Memory PSI", meaning: "Linux PSI for memory: share of time some or all tasks stalled on memory",
			value: func(host *v1.Host, _ *healthRates) string { return pressureText(host.GetMemoryPressure(), true) },
		},
		{
			label: "I/O PSI", meaning: "Linux PSI for I/O across the host",
			value: func(host *v1.Host, _ *healthRates) string { return pressureText(host.GetIoPressure(), true) },
		},
		{
			label:   "IRQ PSI",
			meaning: "Linux PSI for interrupt handling (Linux 5.18 and later); only the full line exists",
			value:   func(host *v1.Host, _ *healthRates) string { return pressureText(host.GetIrqPressure(), true) },
		},
		{
			label: "Stall in interval",
			rate:  true,
			meaning: "Share of wall time stalled over the last interval, from the " +
				"cumulative PSI totals: CPU some, memory some/full, I/O some/full, IRQ full",
			value: stallShares,
		},
	}
}

func stallShares(_ *v1.Host, rates *healthRates) string {
	share := func(value *float64) string {
		if !rates.sampled {
			return "?"
		}
		if value == nil {
			return "—"
		}
		return percent(*value * percentScale)
	}
	return "CPU " + share(rates.CPUSomeStall) + " · memory " + share(rates.MemorySomeStall) + "/" +
		share(rates.MemoryFullStall) + " · I/O " + share(rates.IOSomeStall) + "/" + share(rates.IOFullStall) +
		" · IRQ " + share(rates.IRQFullStall)
}

func healthMetricByLabel(label string) (healthMetric, bool) {
	for _, list := range [...][]healthMetric{memoryMetrics(), clockMetrics(), psiMetrics()} {
		for _, metric := range list {
			if metric.label == label {
				return metric, true
			}
		}
	}
	return healthMetric{}, false
}

func labels(metrics []healthMetric) []string {
	out := make([]string, 0, len(metrics))
	for _, metric := range metrics {
		out = append(out, metric.label)
	}
	return out
}

// over names the interval a rate averages over, such as " · over 5 s"; empty before a second collection.
func (rates *healthRates) over() string {
	if rates == nil || !rates.sampled || rates.interval <= 0 {
		return ""
	}
	return " · over " + spanText(rates.interval)
}

// spanText is a short duration for people: tenths below ten seconds, then seconds, minutes, hours.
func spanText(span time.Duration) string {
	const shortSpan = 10 * time.Second
	switch {
	case span < shortSpan:
		return strings.TrimSuffix(strconv.FormatFloat(span.Seconds(), 'f', 1, 64), ".0") + " s"
	case span < time.Minute:
		return strconv.Itoa(int(span.Round(time.Second).Seconds())) + " s"
	case span < time.Hour:
		return strconv.Itoa(int(span.Round(time.Minute).Minutes())) + " min"
	}
	rounded := span.Round(time.Minute)
	return strconv.Itoa(int(rounded.Hours())) + " h " + strconv.Itoa(int(rounded%time.Hour/time.Minute)) + " min"
}

// counter formats the rate of a counter only when the kernel reports it; a counter the kernel does not
// print has no rate in any interval, which is not the same as a counter that went back.
func (rates *healthRates) counter(present bool, value *float64, unit string) string {
	if !present {
		return notByKernelText
	}
	return rates.rateCount(value, unit)
}

func (rates *healthRates) counterBytes(present bool, value *float64) string {
	if !present {
		return notByKernelText
	}
	return rates.rateBytes(value)
}

// rateCount formats a per-second rate. Without a previous collection it is still sampling; a nil
// rate after one is a reset or an uncertain interval, never zero.
func (rates *healthRates) rateCount(value *float64, unit string) string {
	switch {
	case !rates.sampled:
		return samplingText
	case value == nil:
		return noRateText
	}
	return strconv.FormatFloat(*value, 'f', ratePrecision, 64) + unit + perSecond
}

func (rates *healthRates) rateBytes(value *float64) string {
	switch {
	case !rates.sampled:
		return samplingText
	case value == nil:
		return noRateText
	case *value < 0:
		return noRateText
	}
	return ui.Bytes(uint64(*value)) + perSecond
}

func optionalBytes(value *uint64) string {
	if value == nil {
		return absentText
	}
	return ui.Bytes(*value)
}
