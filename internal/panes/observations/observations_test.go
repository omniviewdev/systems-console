package observations_test

import (
	"errors"
	"math"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"

	"github.com/omniviewdev/systems-console/internal/pane"
	"github.com/omniviewdev/systems-console/internal/panes/observations"
)

func TestCPUCounterDiscontinuityIsUnknown(t *testing.T) {
	t.Parallel()
	before := &v1.CPU{Index: 1, UserNs: 100, SystemNs: 100, IdleNs: 300}
	after := &v1.CPU{Index: 1, UserNs: 110, SystemNs: 105, IdleNs: 385, IowaitNs: 50}
	rate, known := observations.CPUFractionForTest(before, after)
	if !known || math.Abs(rate-10) > 0.0001 {
		t.Fatalf("busy fraction = %v, %v; want 10%%", rate, known)
	}
	cases := []struct {
		before *v1.CPU
		after  *v1.CPU
		name   string
	}{
		{name: "missing previous", after: after},
		{name: "unchanged", before: before, after: before},
		{name: "counter reset", before: after, after: before},
		{name: "different CPU", before: before, after: &v1.CPU{Index: 2, UserNs: 1000}},
		{name: "sum overflow", before: &v1.CPU{}, after: &v1.CPU{UserNs: math.MaxUint64, SystemNs: 1}},
	}
	for _, entry := range cases {
		t.Run(entry.name, func(t *testing.T) {
			t.Parallel()
			if value, valid := observations.CPUFractionForTest(entry.before, entry.after); valid {
				t.Fatalf("discontinuous sample became %v%%", value)
			}
		})
	}
}

func TestOptionalZeroIsNotAbsent(t *testing.T) {
	t.Parallel()
	zeroLoad, zeroRSS := float64(0), uint64(0)
	if value := observations.OptionalLoadForTest(&v1.Host{}, "load1"); !strings.Contains(value, "absent") {
		t.Fatalf("absent load became %q", value)
	}
	if value := observations.OptionalLoadForTest(&v1.Host{Load1: &zeroLoad}, "load1"); value != "0.00" {
		t.Fatalf("present zero load became %q", value)
	}
	if value := observations.OptionalRSSForTest(&v1.Diagnostics{}); !strings.Contains(value, "absent") {
		t.Fatalf("absent RSS became %q", value)
	}
	if value := observations.OptionalRSSForTest(&v1.Diagnostics{RssBytes: &zeroRSS}); value != "0 B" {
		t.Fatalf("present zero RSS became %q", value)
	}
}

func TestSnapshotReplacementWaitsForEndAndRejectsOversizedField(t *testing.T) {
	t.Parallel()
	initial := snapshot("old", "first")
	pending := []v1.EventKind{v1.EventKind_SNAPSHOT_START, v1.EventKind_SNAPSHOT}
	batches := append([]*v1.Batch(nil), initial...)
	for _, kind := range pending {
		batch := envelope(kind, "second", 1)
		if kind == v1.EventKind_SNAPSHOT {
			batch.Records = []*v1.Record{hostRecord("new", "new host")}
		}
		batches = append(batches, batch)
	}
	records, err := observations.SnapshotForTest(batches)
	if err != nil || len(records) != 1 || records[0].GetId() != "old" {
		t.Fatalf("uncommitted snapshot replaced old view: %v, %v", records, err)
	}
	batches = append(batches, envelope(v1.EventKind_SNAPSHOT_END, "second", 1))
	records, err = observations.SnapshotForTest(batches)
	if err != nil || len(records) != 1 || records[0].GetId() != "new" {
		t.Fatalf("committed replacement missing: %v, %v", records, err)
	}
	oversized := envelope(v1.EventKind_UPDATE, "second", 2)
	oversized.Records = []*v1.Record{hostRecord("new", strings.Repeat("x", 4097))}
	records, err = observations.SnapshotForTest(append(batches, oversized))
	if err == nil || len(records) != 1 || records[0].GetHost().GetHostname() != "new host" {
		t.Fatalf("oversized field reached displayed state: %v, %v", records, err)
	}
}

func TestViewRejectsSequenceGapWithoutInventingContinuity(t *testing.T) {
	t.Parallel()
	batches := snapshot("old", "source")
	gap := envelope(v1.EventKind_UPDATE, "source", 3)
	gap.Records = []*v1.Record{hostRecord("old", "must not appear")}
	records, err := observations.SnapshotForTest(append(batches, gap))
	if !errors.Is(err, client.ErrResync) {
		t.Fatalf("sequence gap = %v; want ErrResync", err)
	}
	if len(records) != 1 || records[0].GetHost().GetHostname() == "must not appear" {
		t.Fatalf("gapped update changed committed state: %v", records)
	}
}

func TestNativeKeyComponentsCannotAlias(t *testing.T) {
	t.Parallel()
	left := observations.RowKeyForTest("network.sockets", "abc:def", "x")
	right := observations.RowKeyForTest("network.sockets", "abc", "def:x")
	if left == right {
		t.Fatal("different native identities share selection key")
	}
	otherProbe := observations.RowKeyForTest("network.routes", "abc:def", "x")
	if left == otherProbe {
		t.Fatal("native IDs from different probes share selection key")
	}
}

func TestSocketUnknownOwnershipAndLoadedSearch(t *testing.T) {
	t.Parallel()
	records := []*v1.Record{
		{Id: "socket-a", Value: &v1.Record_Socket{Socket: &v1.Socket{
			Protocol: "tcp", LocalAddress: "127.0.0.1", LocalPort: 80, State: "LISTEN", OwnershipComplete: false,
		}}},
		{Id: "socket-b", Value: &v1.Record_Socket{Socket: &v1.Socket{
			Protocol: "udp", LocalAddress: "127.0.0.2", LocalPort: 53, OwnershipComplete: true,
		}}},
	}
	model := observations.PresentForTest(pane.Network, 3, records, envelope(v1.EventKind_SNAPSHOT_END, "native", 1))
	if text := model.View().Content; !strings.Contains(text, "unknown (partial)") {
		t.Fatalf("incomplete empty owner scan was not unknown: %s", text)
	}
	model.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	model.Update(tea.KeyPressMsg{Code: 't', Text: "tcp"})
	model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	text := model.View().Content
	if !strings.Contains(text, "127.0.0.1:80") || strings.Contains(text, "127.0.0.2:53") {
		t.Fatalf("loaded search did not filter typed endpoints: %s", text)
	}
	if model.CapturesInput() {
		t.Fatal("search retained global key capture after enter")
	}
}

func TestCancelledSubviewAndOldSessionCannotPublishLateRows(t *testing.T) {
	t.Parallel()
	for _, changeSession := range []bool{false, true} {
		t.Run(strconv.FormatBool(changeSession), func(t *testing.T) {
			t.Parallel()
			current := hostRecord("current", "current host")
			model := observations.PresentForTest(pane.Overview, 0, []*v1.Record{current},
				envelope(v1.EventKind_SNAPSHOT_END, "source", 1))
			late := envelope(v1.EventKind_UPDATE, "source", 2)
			late.Records = []*v1.Record{hostRecord("late", "abandoned host")}
			message := observations.SupersededResultForTest(model, late, changeSession)
			model.Update(message)
			text := model.View().Content
			if !strings.Contains(text, "current host") || strings.Contains(text, "abandoned host") {
				t.Fatalf("obsolete asynchronous result replaced active destination: %s", text)
			}
		})
	}
}

func TestRepeatedSnapshotEnvelopesDoNotMultiplyKnownLoss(t *testing.T) {
	t.Parallel()
	batches := snapshot("host", "source")
	for _, batch := range batches {
		batch.Lost = 7
	}
	batches = append(batches, envelope(v1.EventKind_SNAPSHOT_END, "source", 1))
	gap := envelope(v1.EventKind_GAP, "source", 2)
	gap.Lost = 3
	batches = append(batches, gap, gap)
	end := envelope(v1.EventKind_SNAPSHOT_END, "source", 2)
	end.Lost = 3
	batches = append(batches, end)
	if loss := observations.ObservedLossForTest(batches); loss != 10 {
		t.Fatalf("snapshot chunks or resync boundaries multiplied native loss: %d", loss)
	}
}

func snapshot(id, generation string) []*v1.Batch {
	const sequence = uint64(1)
	start := envelope(v1.EventKind_SNAPSHOT_START, generation, sequence)
	chunk := envelope(v1.EventKind_SNAPSHOT, generation, sequence)
	chunk.Records = []*v1.Record{hostRecord(id, "native host")}
	end := envelope(v1.EventKind_SNAPSHOT_END, generation, sequence)
	return []*v1.Batch{start, chunk, end}
}

func envelope(kind v1.EventKind, generation string, sequence uint64) *v1.Batch {
	return &v1.Batch{
		Kind: kind, InstanceId: "test-instance", SourceGeneration: generation,
		Sequence: sequence, SyncState: v1.SyncState_SYNCHRONIZED,
		Metadata: &v1.Metadata{Source: "typed fixture"},
	}
}

func hostRecord(id, hostname string) *v1.Record {
	return &v1.Record{Id: id, Value: &v1.Record_Host{Host: &v1.Host{Hostname: hostname}}}
}
