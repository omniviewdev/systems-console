package observations

import (
	"strconv"

	v1 "github.com/omniviewdev/systems-broker/api/v1"
)

const (
	unavailableText = "unavailable"
	nanosPerMilli   = 1e6
)

// requestTime keeps a measured zero distinct from an absent per-direction counter.
func requestTime(present bool, nanoseconds uint64) string {
	if !present {
		return absentText
	}
	return strconv.FormatFloat(float64(nanoseconds)/nanosPerMilli, 'f', 1, 64) + " ms cumulative"
}

func timingSource(source v1.DiskTimingSource) string {
	switch source {
	case v1.DiskTimingSource_DISK_TIMING_SOURCE_LINUX_DISKSTATS:
		return "Linux diskstats block-request time"
	case v1.DiskTimingSource_DISK_TIMING_SOURCE_DARWIN_IOKIT:
		return "Darwin IOKit request time"
	case v1.DiskTimingSource_DISK_TIMING_SOURCE_UNSPECIFIED:
		return "no per-direction timing source"
	}
	return unknownText
}

func optionalText(present bool, value string) string {
	if !present {
		return absentText
	}
	return known(value)
}

// healthCount shows an interface counter only when the native counters were read.
func healthCount(network *v1.Interface, present bool, value uint64) string {
	if network.CountersAvailable != nil && !network.GetCountersAvailable() {
		return unavailableText
	}
	if !present {
		return absentText
	}
	return strconv.FormatUint(value, 10)
}

func countersState(network *v1.Interface) string {
	switch {
	case network.CountersAvailable == nil:
		return "not qualified by this broker"
	case network.GetCountersAvailable():
		return "available"
	}
	return unavailableText + " (not read; totals are not zero)"
}

// interfaceHealth lists link state, capacity, and error or drop counters with presence.
func interfaceHealth(text *detailText, network *v1.Interface) {
	text.measurement("Link state", optionalText(network.LinkState != nil, network.GetLinkState()))
	text.measurement(
		"Link speed",
		linkSpeed(network.LinkSpeedBitsPerSecond != nil, network.GetLinkSpeedBitsPerSecond()),
	)
	text.measurement("Counters", countersState(network))
	text.measurement("RX errors", healthCount(network, network.RxErrors != nil, network.GetRxErrors()))
	text.measurement("TX errors", healthCount(network, network.TxErrors != nil, network.GetTxErrors()))
	text.measurement("RX drops", healthCount(network, network.RxDrops != nil, network.GetRxDrops()))
	text.measurement("TX drops", healthCount(network, network.TxDrops != nil, network.GetTxDrops()))
}

const maxDeclarationLines = 12

// operationCapabilityDetails lists the separately assessable operations a probe declares and the
// native log limits of an authorized log capability. A declaration is not proof a read will succeed.
func operationCapabilityDetails(text *detailText, descriptor *v1.Descriptor, capability *v1.Capability) {
	declarations := descriptor.GetOperationCapabilities()
	for _, declaration := range declarations[:min(len(declarations), maxDeclarationLines)] {
		text.add("Declares", known(declaration.GetId())+" · "+declaration.GetOperation().String()+" · "+
			scopeName(declaration.GetScope())+" · "+coverageName(declaration.GetCoverage()))
	}
	if len(declarations) > maxDeclarationLines {
		text.addTone("Declares", "+"+strconv.Itoa(len(declarations)-maxDeclarationLines)+" more not shown",
			detailWarning)
	}
	if limits := capability.GetLogLimits(); limits != nil {
		text.add("Log limits", number(uint64(limits.GetMaxSubscriptions()))+" subscriptions · "+
			number(uint64(limits.GetMaxBatchEntries()))+" entries per batch · "+
			number(uint64(limits.GetMaxMessageBytes()))+" B per message · history "+
			reportedNumber(uint64(limits.GetMaxHistoryEntries()))+" entries")
	}
}

func scopeName(scope v1.CapabilityEvidenceScope) string {
	switch scope {
	case v1.CapabilityEvidenceScope_CAPABILITY_EVIDENCE_SCOPE_STREAM:
		return "stream scope"
	case v1.CapabilityEvidenceScope_CAPABILITY_EVIDENCE_SCOPE_SELECTED_PROCESS:
		return "selected-process scope"
	case v1.CapabilityEvidenceScope_CAPABILITY_EVIDENCE_SCOPE_UNSPECIFIED:
		return "scope unknown"
	}
	return "scope unknown"
}

func coverageName(coverage v1.CapabilityCoverage) string {
	switch coverage {
	case v1.CapabilityCoverage_CAPABILITY_COVERAGE_NATIVE_VISIBLE:
		return "native-visible coverage"
	case v1.CapabilityCoverage_CAPABILITY_COVERAGE_OWN_ONLY:
		return "own resources only"
	case v1.CapabilityCoverage_CAPABILITY_COVERAGE_HOST:
		return "whole host"
	case v1.CapabilityCoverage_CAPABILITY_COVERAGE_UNSPECIFIED:
		return "coverage unknown"
	}
	return "coverage unknown"
}
