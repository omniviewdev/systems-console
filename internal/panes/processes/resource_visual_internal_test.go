package processes

import (
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/ui"
)

func TestSelectedResourceHistoryBoundsAndDeduplicates(t *testing.T) {
	t.Parallel()
	model := resourceVisualFixture()
	base := model.lastReceived
	for sequence := uint64(2); sequence <= 68; sequence++ {
		process := resourceVisualProcess(42, 7)
		process.CpuCores = new(float64(sequence) / percentPerCore)
		process.RssBytes = new(sequence * 1024)
		commitResourceVisual(model, process, sequence, base.Add(time.Duration(sequence-1)*time.Second))
		model.observeSelectedResources()
	}
	if model.history.count != maxResourceSamples || model.history.sequence != 68 {
		t.Fatalf(
			"history count/sequence = %d/%d, want %d/68",
			model.history.count,
			model.history.sequence,
			maxResourceSamples,
		)
	}
	first, last := model.history.sample(0), model.history.sample(maxResourceSamples-1)
	if math.Abs(first.cpuPercent-9) > 1e-9 || first.rssBytes != 9*1024 || last.rssBytes != 68*1024 {
		t.Fatalf("bounded history retained wrong samples: first=%+v last=%+v", first, last)
	}
	for range 3 {
		model.Resize(120, 40)
		model.View()
		model.scrollDetail(1)
		model.observeSelectedResources()
	}
	if model.history.count != maxResourceSamples || model.history.sample(0).rssBytes != 9*1024 {
		t.Fatal("resize, repaint, scrolling, or a duplicate hook appended a sample")
	}
}

func TestSelectedResourceHistoryStoresNumbersAndResetsOnSelection(t *testing.T) {
	t.Parallel()
	model := resourceVisualFixture()
	old := model.selectedRow().Record.GetProcess()
	process := resourceVisualProcess(42, 7)
	commitResourceVisual(model, process, 2, model.lastReceived.Add(time.Second))
	*old.CpuCores, *old.RssBytes = 999, 1
	if sample := model.history.sample(0); sample.cpuPercent != 275 || sample.rssBytes != 8<<20 {
		t.Fatal("history retained mutable optional-field pointers")
	}
	other := resourceVisualProcess(43, 9)
	other.CpuCores = new(0.5)
	model.installForest([]*v1.Record{resourceVisualRecord(process), resourceVisualRecord(other)})
	model.table.SetIndex(1, &model.rows)
	model.observeSelectedResources()
	if model.history.count != 1 || model.history.sample(0).cpuPercent != 50 ||
		model.history.key != model.table.Selected() {
		t.Fatal("selection retained a previous process history")
	}
	model.table.SetIndex(0, &model.rows)
	model.observeSelectedResources()
	if model.history.count != 1 || model.history.sample(0).cpuPercent != 275 {
		t.Fatal("returning to a process restored an unselected history")
	}
}

func TestSelectedResourceHistoryResetsAcrossIdentityAndContinuityChanges(t *testing.T) {
	t.Parallel()
	cases := []struct {
		change   func(*Model, *v1.Process)
		name     string
		elapsed  time.Duration
		sequence uint64
	}{
		{name: "pid-reuse", change: func(_ *Model, process *v1.Process) { process.Ref.StartToken++ }},
		{name: "host", change: func(_ *Model, process *v1.Process) { process.Ref.HostId = "other-host" }},
		{name: "boot", change: func(_ *Model, process *v1.Process) { process.Ref.BootId = "other-boot" }},
		{name: "namespace", change: func(_ *Model, process *v1.Process) { process.Ref.Namespace = "other-namespace" }},
		{
			name:   "native-source",
			change: func(model *Model, _ *v1.Process) { model.metadata.Source = "other-native-source" },
		},
		{name: "known-loss", change: func(model *Model, _ *v1.Process) { model.lost++ }},
		{name: "sequence-rewind", sequence: 1},
		{name: "receive-clock-rewind", elapsed: -time.Second},
		{name: "long-watch-gap", elapsed: time.Minute},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			model := resourceVisualFixture()
			commitResourceVisual(model, resourceVisualProcess(42, 7), 2, model.lastReceived.Add(time.Second))
			process := resourceVisualProcess(42, 7)
			if test.change != nil {
				test.change(model, process)
			}
			sequence := test.sequence
			if sequence == 0 {
				sequence = 3
			}
			elapsed := test.elapsed
			if elapsed == 0 {
				elapsed = time.Second
			}
			commitResourceVisual(model, process, sequence, model.lastReceived.Add(elapsed))
			if model.history.count != 1 || model.history.sequence != sequence {
				t.Fatalf(
					"discontinuous history count/sequence = %d/%d, want 1/%d",
					model.history.count,
					model.history.sequence,
					sequence,
				)
			}
		})
	}
}

func TestSelectedResourceHistoryRequiresCurrentVerifiedObservation(t *testing.T) {
	t.Parallel()
	cases := []struct {
		change func(*Model)
		name   string
	}{
		{name: "not-committed", change: func(model *Model) { model.committed = false }},
		{name: "not-continuous", change: func(model *Model) { model.continuous = false }},
		{name: "loading", change: func(model *Model) { model.loading = true }},
		{name: "not-received", change: func(model *Model) { model.lastReceived = time.Time{} }},
		{name: "no-selection", change: func(model *Model) {
			model.rows.items = nil
			model.table.Sync(&model.rows)
		}},
		{name: "unqualified-lifetime", change: func(model *Model) {
			process := resourceVisualProcess(42, 7)
			process.Ref.BootId = ""
			model.installForest([]*v1.Record{resourceVisualRecord(process)})
		}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			model := resourceVisualFixture()
			test.change(model)
			model.observeSelectedResources()
			if model.history.count != 0 || model.history.key != "" {
				t.Fatal("history retained samples without a current verified observation")
			}
		})
	}
}

func TestSelectedResourceHistoryKeepsUnknownMetricsAsGaps(t *testing.T) {
	t.Parallel()
	cases := []struct {
		cpu      *float64
		rss      *uint64
		name     string
		cpuKnown bool
		rssKnown bool
	}{
		{name: "both-unknown"},
		{name: "measured-zero", cpu: new(0.0), rss: new(uint64(0)), cpuKnown: true, rssKnown: true},
		{name: "rss-only", rss: new(uint64(4096)), rssKnown: true},
		{name: "cpu-only", cpu: new(2.75), cpuKnown: true},
		{name: "negative-cpu", cpu: new(-0.1)},
		{name: "nan-cpu", cpu: new(math.NaN())},
		{name: "positive-infinite-cpu", cpu: new(math.Inf(1))},
		{name: "negative-infinite-cpu", cpu: new(math.Inf(-1))},
		{name: "overflowed-percentage", cpu: new(math.MaxFloat64)},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			model := resourceVisualFixture()
			model.history = resourceHistory{}
			process := resourceVisualProcess(42, 7)
			process.CpuCores, process.RssBytes = test.cpu, test.rss
			commitResourceVisual(model, process, 2, model.lastReceived.Add(time.Second))
			sample := model.history.sample(0)
			if model.history.count != 1 || sample.cpuKnown != test.cpuKnown || sample.rssKnown != test.rssKnown {
				t.Fatalf("optional metric presence changed: %+v", sample)
			}
			for _, metric := range []resourceMetric{resourceCPU, resourceRSS} {
				known := test.cpuKnown
				if metric == resourceRSS {
					known = test.rssKnown
				}
				graph := resourceGraph(&model.history, metric, 300, 5, 2)
				if !known && (graph[0] != "     " || graph[1] != "    ·") {
					t.Fatalf("unknown metric fabricated graph activity: %q", graph)
				}
			}
		})
	}
}

func TestResourceGraphUsesOneColumnPerRealSample(t *testing.T) {
	t.Parallel()
	history := resourceHistory{}
	history.append(resourceSample{cpuKnown: true})
	history.append(resourceSample{cpuPercent: 50, cpuKnown: true})
	history.append(resourceSample{})
	history.append(resourceSample{cpuPercent: 200, cpuKnown: true})
	graph := resourceGraph(&history, resourceCPU, 200, 8, 2)
	if graph[0] != "       █" || graph[1] != "    ─▄·█" {
		t.Fatalf("graph duplicated, interpolated, or clamped samples: %q", graph)
	}
	narrow := resourceGraph(&history, resourceCPU, 200, 2, 2)
	if narrow[0] != " █" || narrow[1] != "·█" {
		t.Fatalf("narrow graph did not retain the newest real samples: %q", narrow)
	}
	blank := resourceGraph(nil, resourceCPU, 100, 8, 2)
	if blank[0] != "        " || blank[1] != "        " {
		t.Fatal("empty history fabricated graph samples")
	}
}

func TestResourceScalesAndResidentDeltaStayHonest(t *testing.T) {
	t.Parallel()
	process := resourceVisualProcess(42, 7)
	cpu := resourceCardFacts(process, nil, resourceCPU)
	if !cpu.known || cpu.value != 275 || cpu.scale != 300 || cpu.axis != "0–300%" {
		t.Fatalf(
			"multi-core CPU value/scale = %v/%v, known=%v, axis=%q",
			cpu.value,
			cpu.scale,
			cpu.known,
			cpu.axis,
		)
	}
	rss := resourceCardFacts(process, nil, resourceRSS)
	if !rss.known || rss.value != 8<<20 || rss.scale != 8<<20 || rss.axis != "0–8.0 MiB" ||
		rss.footer != "selected peak" {
		t.Fatalf(
			"resident meter used a fabricated denominator: value=%v scale=%v axis=%q footer=%q",
			rss.value,
			rss.scale,
			rss.axis,
			rss.footer,
		)
	}
	history := resourceHistory{}
	history.append(resourceSample{rssBytes: 4096, rssKnown: true})
	history.append(resourceSample{rssBytes: 8192, rssKnown: true})
	if got := residentDelta(&history); got != "+4.0 KiB" {
		t.Fatalf("resident growth = %q", got)
	}
	history.append(resourceSample{})
	if got := residentDelta(&history); got != "—" {
		t.Fatalf("resident delta bridged a missing sample: %q", got)
	}
	history.append(resourceSample{rssBytes: 2048, rssKnown: true})
	if got := residentDelta(&history); got != "—" {
		t.Fatalf("resident delta inferred a missing baseline: %q", got)
	}
	history.append(resourceSample{rssBytes: 1024, rssKnown: true})
	if got := residentDelta(&history); got != "−1.0 KiB" {
		t.Fatalf("resident decline = %q", got)
	}
}

func TestSelectedResourceInspectorKeepsTechnicalAndSensitiveTextBehindDiagnostics(t *testing.T) {
	t.Parallel()
	model := resourceVisualFixture()
	model.detailsOpen, model.detailOffset = true, 999
	model.detailLines = []string{
		"Executable: /fixture/private",
		"Arguments: secret-argument",
		"Source: detail-native-source",
	}
	content := strings.Join(model.detailView(), "\n")
	for _, want := range []string{"visual-worker", "Running", "CPU", "275.0%", "RSS", "8.0 MiB", "0–300%", "100%=1 logical core", "selected peak", "Detail ready"} {
		if !strings.Contains(content, want) {
			t.Fatalf("visual inspector lost %q:\n%s", want, content)
		}
	}
	process := model.selectedRow().Record.GetProcess()
	assertProcessDescriptionFields(t, content, map[string]string{
		"PID":     strconv.FormatUint(uint64(process.GetRef().GetPid()), 10),
		"Threads": threadText(process),
	})
	for _, hidden := range []string{"fixture-host", "fixture-boot", "fixture-namespace", "fixture-uid", "fixture-gid", "secret-argument", "/fixture/private", "native-source", "Virtual=", "Signals", "Enumeration:"} {
		if strings.Contains(content, hidden) {
			t.Fatalf("default visual inspector exposed %q:\n%s", hidden, content)
		}
	}
	if model.diagnostics {
		t.Fatal("loading sensitive detail implicitly opened diagnostics")
	}
	model.diagnostics, model.detailOffset = true, 0
	technical := strings.Join(model.inspectorLines(), "\n")
	for _, want := range []string{"secret-argument", "/fixture/private", "fixture-host", "fixture-boot", "fixture-namespace", "fixture-uid", "Virtual=", "Enumeration:"} {
		if !strings.Contains(technical, want) {
			t.Fatalf("diagnostics lost %q:\n%s", want, technical)
		}
	}
}

func TestProcessResourceVisualGeometry(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{80, 24}, {120, 40}, {240, 40}, {320, 80}, {512, 200}} {
		t.Run(strconv.Itoa(size[0])+"x"+strconv.Itoa(size[1]), func(t *testing.T) {
			t.Parallel()
			model := resourceVisualFixture()
			model.Resize(size[0], size[1])
			if model.tableWidth == 0 || model.detailWidth < 30 || size[0] >= 240 && model.detailWidth <= 44 {
				t.Fatalf(
					"inspector allocation wastes available width: table=%d inspector=%d",
					model.tableWidth,
					model.detailWidth,
				)
			}
			for _, diagnostics := range []bool{false, true} {
				model.diagnostics = diagnostics
				model.Resize(size[0], size[1])
				assertProcessPaneBounds(t, model.View().Content, size)
			}
			model.diagnostics = false
			for index, line := range model.detailView() {
				if ansi.StringWidth(line) > model.detailWidth-panelBorderCells {
					t.Fatalf("inspector line %d overflowed its allocation", index)
				}
			}
		})
	}
}

func TestProcessTitlesAndHelpDescribeActualOrderingAndActions(t *testing.T) {
	t.Parallel()
	model := resourceVisualFixture()
	for _, test := range []struct {
		title string
		order SortOrder
	}{
		{order: SortOrder{}, title: "Tree · PID↑"},
		{order: SortOrder{Metric: SortCPU, Descending: true, Flat: true}, title: "Processes · CPU%↓"},
		{order: SortOrder{Metric: SortMemory, Descending: true, Flat: true}, title: "Processes · RSS↓"},
		{order: SortOrder{Metric: SortName}, title: "Tree · Name↑"},
	} {
		model.order = test.order
		if got := model.processTableTitle(); got != test.title {
			t.Fatalf("table title = %q, want %q", got, test.title)
		}
		if !strings.Contains(model.summaryLine(), model.orderBadge()) ||
			!strings.Contains(model.footerLine(), model.orderBadge()) {
			t.Fatal("active order missing from summary or footer")
		}
	}
	bindings := make(map[string]bool)
	for _, binding := range model.Help() {
		if binding.Keys == "" || binding.Action == "" || binding.Group == "" {
			t.Fatal("process help contains an unstructured binding")
		}
		bindings[binding.Keys] = true
	}
	for _, key := range []string{"c / m", "p / N", "s", "T", "t / K", "d", "Enter", "Esc", "[ / ]"} {
		if !bindings[key] {
			t.Fatalf("process help lost %q", key)
		}
	}
}

func resourceVisualFixture() *Model {
	model := New(ui.NewTheme(false, true))
	model.active, model.committed, model.continuous = true, true, true
	model.metadata = &v1.Metadata{Source: "fixture-native-source", EnumerationComplete: new(true)}
	model.intervalMS = 1000
	model.watchStatus = ""
	commitResourceVisual(model, resourceVisualProcess(42, 7), 1, time.Unix(100, 0))
	model.Resize(120, 40)
	return model
}

func commitResourceVisual(model *Model, process *v1.Process, sequence uint64, received time.Time) {
	model.sequence, model.lastReceived = sequence, received
	model.installForest([]*v1.Record{resourceVisualRecord(process)})
	model.observeSelectedResources()
}

func resourceVisualProcess(pid uint32, token uint64) *v1.Process {
	return &v1.Process{
		Ref: &v1.ProcessRef{
			HostId: "fixture-host", BootId: "fixture-boot", Namespace: "fixture-namespace", Pid: pid, StartToken: token,
		},
		Name:    "visual-worker",
		State:   "R",
		UserId:  "fixture-uid",
		GroupId: "fixture-gid",
		CpuCores: new(
			2.75,
		),
		RssBytes:     new(uint64(8 << 20)),
		VirtualBytes: new(uint64(64 << 20)),
		Threads:      new(uint32(7)),
	}
}

func resourceVisualRecord(process *v1.Process) *v1.Record {
	return &v1.Record{
		Id:    strconv.FormatUint(uint64(process.GetRef().GetPid()), 10),
		Value: &v1.Record_Process{Process: process},
	}
}
