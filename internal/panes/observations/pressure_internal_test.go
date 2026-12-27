package observations

import (
	"testing"

	v1 "github.com/omniviewdev/systems-broker/api/v1"
)

// A measured zero, an absent counter, and an unqualified message must stay three different texts.
func TestPressureKeepsAbsentDistinctFromMeasuredZero(t *testing.T) {
	t.Parallel()
	absent, measured := &v1.Host{}, &v1.Host{MemorySomeStallUs: new(uint64), SwapInBytes: new(uint64)}
	for _, metric := range []string{memoryStallSomeLabel, swapInLabel, cpuPressureLabel, memoryPressureLabel} {
		got, ok := pressureMetric(metric, absent)
		if !ok || got.text != absentText {
			t.Errorf("%s absent = %q, want %q", metric, got.text, absentText)
		}
	}
	for _, metric := range []string{memoryStallSomeLabel, swapInLabel} {
		got, _ := pressureMetric(metric, measured)
		if got.text == absentText || got.text == zeroUnknownText {
			t.Errorf("%s measured zero rendered as %q", metric, got.text)
		}
	}
}

func TestInterfaceCountersExplicitlyUnavailableAreNotZero(t *testing.T) {
	t.Parallel()
	unavailable := &v1.Interface{CountersAvailable: new(false)}
	if got := interfaceCounter(unavailable, 0); got != unavailableText {
		t.Errorf("unavailable counters = %q", got)
	}
	if got := healthCount(unavailable, true, 0); got != unavailableText {
		t.Errorf("unavailable errors = %q", got)
	}
	legacy := &v1.Interface{}
	if got := healthCount(legacy, false, 0); got != absentText {
		t.Errorf("absent errors = %q", got)
	}
	if got := healthCount(legacy, true, 0); got != "0" {
		t.Errorf("measured zero errors = %q", got)
	}
}
