package observations

import (
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/pane"
	"github.com/omniviewdev/systems-console/internal/ui"
)

func TestSelectedDescriptionsEscapeNativeText(t *testing.T) {
	t.Parallel()
	attack := "native\x1b[2J\nspoof\t\x1b]52;c;payload\a"
	for _, test := range []struct {
		record      *v1.Record
		name        string
		destination pane.ID
	}{
		{name: "host", destination: pane.Overview, record: &v1.Record{
			Id: attack, Value: &v1.Record_Host{Host: &v1.Host{Hostname: attack}},
		}},
		{name: "network", destination: pane.Network, record: &v1.Record{
			Id: attack, Value: &v1.Record_Interface{Interface: &v1.Interface{
				Name: attack, HardwareAddress: attack, Addresses: []string{attack},
			}},
		}},
		{name: "identity", destination: pane.Identity, record: &v1.Record{
			Id: attack, Value: &v1.Record_Identity{Identity: &v1.Identity{
				Name: attack, DisplayName: attack, Home: attack, MemberIds: []string{attack},
			}},
		}},
		{name: "capabilities", destination: pane.Capabilities, record: &v1.Record{
			Id: attack, Value: &v1.Record_Capability{Capability: &v1.Capability{
				Descriptor_: &v1.Descriptor{Id: attack, Description: attack},
				Status:      v1.CapabilityStatus_DEGRADED,
				Reason:      attack, Source: attack, Remediation: attack, Requirements: []string{attack},
			}},
		}},
		{name: "diagnostics", destination: pane.Diagnostics, record: &v1.Record{
			Id: attack, Value: &v1.Record_Diagnostics{Diagnostics: &v1.Diagnostics{}},
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			model := selectedDescriptionModel(test.destination, 0, test.record)
			model.status = attack
			model.metadata.InstanceId, model.metadata.SourceGeneration = attack, attack
			metadata := model.metadata.GetMetadata()
			metadata.Source, metadata.HostId, metadata.BootId, metadata.Namespace = attack, attack, attack, attack
			metadata.Limitations = []string{attack}
			pressPassiveDescriptionKey(t, model, tea.KeyPressMsg{Code: 'd', Text: "d"})
			escaped := false
			for _, offset := range []int{0, maxSelectedDetailLines} {
				model.detailOffset = offset
				content := model.detailView(120, 200)
				assertAllocation(t, content, 120, 200)
				if strings.ContainsAny(content, "\x1b\a\t") {
					t.Fatalf("untrusted terminal control reached selected descriptions: %q", content)
				}
				escaped = escaped || strings.Contains(content, `\x1b[2J`)
			}
			if !escaped {
				t.Fatal("native text disappeared instead of remaining escaped and inspectable")
			}
		})
	}
}

func TestSelectedDescriptionsPreserveMeasurementPresence(t *testing.T) {
	t.Parallel()
	zeroLoad, zeroCounter := float64(0), uint64(0)
	for _, test := range []struct {
		record      *v1.Record
		rates       map[uint32]float64
		name        string
		metric      string
		avoid       string
		want        []string
		active      int
		destination pane.ID
	}{
		{
			name: "absent load", destination: pane.Overview, metric: "Load 1m",
			record: &v1.Record{Id: "host", Value: &v1.Record_Host{Host: &v1.Host{}}},
			want:   []string{absentText}, avoid: "0.00",
		},
		{
			name: "present zero load", destination: pane.Overview, metric: "Load 1m",
			record: &v1.Record{Id: "host", Value: &v1.Record_Host{Host: &v1.Host{Load1: &zeroLoad}}},
			want:   []string{"0.00"}, avoid: absentText,
		},
		{
			name: "absent CPU rate", destination: pane.Overview, active: 1,
			record: &v1.Record{Id: "host", Value: &v1.Record_Host{Host: &v1.Host{
				Os: "linux", Cpus: []*v1.CPU{{Index: aggregateCPU}},
			}}},
			want: []string{samplingText}, avoid: "0.0%",
		},
		{
			name: "measured zero CPU rate", destination: pane.Overview, active: 1,
			record: &v1.Record{Id: "host", Value: &v1.Record_Host{Host: &v1.Host{
				Cpus: []*v1.CPU{{Index: aggregateCPU}},
			}}},
			rates: map[uint32]float64{aggregateCPU: 0}, want: []string{"0.0%"}, avoid: samplingText,
		},
		{
			name: "absent RSS", destination: pane.Diagnostics, metric: "RSS",
			record: &v1.Record{Id: "diagnostics", Value: &v1.Record_Diagnostics{Diagnostics: &v1.Diagnostics{}}},
			want:   []string{absentText}, avoid: "0 B",
		},
		{
			name: "present zero RSS", destination: pane.Diagnostics, metric: "RSS",
			record: &v1.Record{Id: "diagnostics", Value: &v1.Record_Diagnostics{Diagnostics: &v1.Diagnostics{
				RssBytes: &zeroCounter,
			}}},
			want: []string{"0 B"}, avoid: absentText,
		},
		{
			name: "absent broker CPU", destination: pane.Diagnostics, metric: "Broker CPU",
			record: &v1.Record{Id: "diagnostics", Value: &v1.Record_Diagnostics{Diagnostics: &v1.Diagnostics{}}},
			want:   []string{absentText}, avoid: "0.00 s",
		},
		{
			name: "present zero broker CPU", destination: pane.Diagnostics, metric: "Broker CPU",
			record: &v1.Record{Id: "diagnostics", Value: &v1.Record_Diagnostics{Diagnostics: &v1.Diagnostics{
				CpuNs: &zeroCounter,
			}}},
			want: []string{"0.00 s"}, avoid: absentText,
		},
		{
			name: "ambiguous network counters", destination: pane.Network,
			record: &v1.Record{Id: "interface", Value: &v1.Record_Interface{Interface: &v1.Interface{Name: "eth0"}}},
			want:   []string{zeroUnknownText}, avoid: "B/s",
		},
		{
			name: "incomplete socket owner scan", destination: pane.Network, active: 3,
			record: &v1.Record{Id: "socket", Value: &v1.Record_Socket{Socket: &v1.Socket{Protocol: "tcp"}}},
			want:   []string{"unknown (partial)"}, avoid: "none in visible scan",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			model := selectedDescriptionModel(test.destination, test.active, test.record)
			model.cpuRates = test.rates
			selectDescriptionMetric(t, model, test.metric)
			assertDescriptionText(t, model.detailView(120, 200), test.want, test.avoid)
		})
	}
}

func TestCPUDiagnosticCountersPreserveScalarUncertainty(t *testing.T) {
	t.Parallel()
	model := selectedDescriptionModel(pane.Overview, 1, &v1.Record{
		Id: "host", Value: &v1.Record_Host{Host: &v1.Host{
			Os: "linux", Cpus: []*v1.CPU{{Index: aggregateCPU}},
		}},
	})
	pressPassiveDescriptionKey(t, model, tea.KeyPressMsg{Code: 'd', Text: "d"})
	assertDescriptionText(t, model.detailView(120, 200), []string{zeroUnknownText}, "0.00 s")
}

func TestSelectedFactsHideTechnicalEnvelopeUntilRequested(t *testing.T) {
	t.Parallel()
	technical := []string{"native-record-token", "native-source-token", "native-transport-token"}
	for _, test := range []struct {
		fact        string
		destination pane.ID
	}{
		{fact: "node", destination: pane.Overview},
		{fact: "eth0", destination: pane.Network},
		{fact: "operator", destination: pane.Identity},
		{fact: v1.CapabilityStatus_AVAILABLE.String(), destination: pane.Capabilities},
		{fact: "Goroutines", destination: pane.Diagnostics},
	} {
		t.Run(test.destination.String(), func(t *testing.T) {
			t.Parallel()
			fixture := presentationModel(test.destination, 0)
			record := fixture.selected().record
			record.Id = technical[0]
			model := selectedDescriptionModel(test.destination, 0, record)
			model.metadata.GetMetadata().Source = technical[1]
			model.status = technical[2]
			pressPassiveDescriptionKey(t, model, tea.KeyPressMsg{Code: tea.KeyEnter})
			compact := model.detailView(120, 200)
			assertDescriptionText(t, compact, []string{test.fact}, "")
			for _, value := range technical {
				assertDescriptionText(t, compact, nil, value)
			}
			pressPassiveDescriptionKey(t, model, tea.KeyPressMsg{Code: 'd', Text: "d"})
			assertDescriptionText(t, model.detailView(120, 200), technical, "")
		})
	}
}

func TestSelectedDetailNavigationStaysPassive(t *testing.T) {
	t.Parallel()
	model := selectedDescriptionModel(pane.Network, 0, &v1.Record{
		Id: "interface", Value: &v1.Record_Interface{Interface: &v1.Interface{Name: "eth0"}},
	})
	for _, step := range []struct {
		key                  tea.KeyPressMsg
		details, diagnostics bool
	}{
		{key: tea.KeyPressMsg{Code: tea.KeyEnter}, details: true},
		{key: tea.KeyPressMsg{Code: 'd', Text: "d"}, details: true, diagnostics: true},
		{key: tea.KeyPressMsg{Code: 'd', Text: "d"}, details: true},
		{key: tea.KeyPressMsg{Code: 'd', Text: "d"}, details: true, diagnostics: true},
		{key: tea.KeyPressMsg{Code: tea.KeyEscape}, details: true},
		{key: tea.KeyPressMsg{Code: tea.KeyEscape}},
		{key: tea.KeyPressMsg{Code: 'd', Text: "d"}, details: true, diagnostics: true},
		{key: tea.KeyPressMsg{Code: tea.KeyEnter}},
		{key: tea.KeyPressMsg{Code: tea.KeyEnter}, details: true},
	} {
		pressPassiveDescriptionKey(t, model, step.key)
		if model.details != step.details || model.detailDiagnostics != step.diagnostics {
			t.Fatalf("%s left detail modes at %t/%t; want %t/%t",
				step.key.String(), model.details, model.detailDiagnostics, step.details, step.diagnostics)
		}
	}
	model.query = "eth"
	model.filter()
	pressPassiveDescriptionKey(t, model, tea.KeyPressMsg{Code: tea.KeyEscape})
	if model.query != "eth" {
		t.Fatal("closing selected facts discarded the loaded-row search")
	}
	pressPassiveDescriptionKey(t, model, tea.KeyPressMsg{Code: tea.KeyEscape})
	if model.query != "" {
		t.Fatal("Escape outside detail did not clear the loaded-row search")
	}
}

func TestSelectedDescriptionsKeepUncertaintyVisibleAndScrollable(t *testing.T) {
	t.Parallel()
	for _, mode := range []struct {
		name          string
		dark, noColor bool
	}{
		{name: "plain", noColor: true},
		{name: "light"},
		{name: "dark", dark: true},
	} {
		for _, size := range [][2]int{{80, 24}, {120, 40}} {
			t.Run(mode.name+"/"+strconv.Itoa(size[0])+"x"+strconv.Itoa(size[1]), func(t *testing.T) {
				t.Parallel()
				model := uncertainDescriptionModel(ui.NewTheme(mode.dark, mode.noColor))
				model.Resize(size[0], size[1])
				content := model.View().Content
				assertAllocation(t, content, size[0], size[1])
				plain := ansi.Strip(content)
				assertDescriptionText(t, plain, []string{"STALE", "COV?", "PARTIAL", "GAP 3"}, "unseen-tail")
				model.detailOffset = maxSelectedDetailLines
				content = model.View().Content
				assertAllocation(t, content, size[0], size[1])
				plain = ansi.Strip(content)
				assertDescriptionText(t, plain, []string{"Detail limit: 256 lines"}, "unseen-tail")
			})
		}
	}
}

func TestSelectedDescriptionsKeepUnavailableAheadOfLongNativeIDs(t *testing.T) {
	t.Parallel()
	for _, status := range []v1.CapabilityStatus{
		v1.CapabilityStatus_UNSUPPORTED_KERNEL,
		v1.CapabilityStatus_CAP_POLICY_DENIED,
		v1.CapabilityStatus_DISABLED,
		v1.CapabilityStatus_DEGRADED,
	} {
		for _, size := range [][2]int{{80, 24}, {120, 40}} {
			t.Run(status.String()+"/"+strconv.Itoa(size[0]), func(t *testing.T) {
				t.Parallel()
				model := selectedDescriptionModel(pane.Capabilities, 0, &v1.Record{
					Id: "capability", Value: &v1.Record_Capability{Capability: &v1.Capability{
						Descriptor_: &v1.Descriptor{Id: strings.Repeat("native.facility.", 300)},
						Status:      status,
					}},
				})
				model.details = true
				model.Resize(size[0], size[1])
				content := model.View().Content
				assertAllocation(t, content, size[0], size[1])
				if !strings.Contains(content, status.String()) {
					t.Fatalf("long native ID hid availability %s:\n%s", status, content)
				}
			})
		}
	}
}

func selectedDescriptionModel(destination pane.ID, active int, record *v1.Record) *Model {
	complete := true
	model := New(ui.NewTheme(true, true), destination)
	model.active = active
	model.metadata = &v1.Batch{
		InstanceId: "fixture-broker", SourceGeneration: "fixture-generation", Sequence: 1,
		SyncState: v1.SyncState_SYNCHRONIZED,
		Metadata:  &v1.Metadata{Source: "fixture-native", EnumerationComplete: &complete},
	}
	model.status = "Committed SYNCHRONIZED"
	model.resetTable()
	model.rebuild([]*v1.Record{record})
	model.Resize(120, 40)
	return model
}

func selectDescriptionMetric(t *testing.T, model *Model, metric string) {
	t.Helper()
	if metric == "" {
		return
	}
	for index := range model.rows.Len() {
		if model.rows.at(index).metric == metric {
			model.table.SetIndex(index, &model.rows)
			return
		}
	}
	t.Fatalf("missing selected metric %q", metric)
}

func assertDescriptionText(t *testing.T, content string, want []string, avoid string) {
	t.Helper()
	for _, value := range want {
		if !strings.Contains(content, value) {
			t.Fatalf("selected description lost %q:\n%s", value, content)
		}
	}
	if avoid != "" && strings.Contains(content, avoid) {
		t.Fatalf("selected description invented %q:\n%s", avoid, content)
	}
}

func uncertainDescriptionModel(theme *ui.Theme) *Model {
	addresses := make([]string, 300)
	for index := range addresses {
		addresses[index] = strings.Repeat("界", 40) + strconv.Itoa(index)
	}
	addresses[len(addresses)-1] = "unseen-tail"
	model := selectedDescriptionModel(pane.Network, 0, &v1.Record{
		Id: "interface", Value: &v1.Record_Interface{Interface: &v1.Interface{
			Name: "eth界", Up: true, Addresses: addresses,
		}},
	})
	model.theme = theme
	model.details, model.stale, model.gap = true, true, true
	model.lost = 3
	model.metadata.SyncState = v1.SyncState_GAP_DETECTED
	metadata := model.metadata.GetMetadata()
	metadata.Partial = true
	metadata.EnumerationComplete = nil
	return model
}

func pressPassiveDescriptionKey(t *testing.T, model *Model, key tea.KeyPressMsg) {
	t.Helper()
	if _, command := model.Update(key); command != nil {
		t.Fatalf("%s started an operation while navigating selected detail", key.String())
	}
	if model.CapturesInput() {
		t.Fatalf("%s made selected detail capture global navigation", key.String())
	}
}
