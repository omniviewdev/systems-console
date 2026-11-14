package processes

import (
	"strings"
	"testing"

	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/ui"
)

func TestNewSessionResetClearsPriorOutcomeAndRejectsLateHostMessage(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		status string
	}{
		{
			name:   "native-accepted",
			status: "Native signal accepted: TERM 41/0 on host A; process exit unverified",
		},
		{
			name:   "unknown-outcome",
			status: "Outcome UNKNOWN; no automatic retry: TERM 41/0 on host A",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			const (
				hostAEpoch = 101
				hostBEpoch = 202
			)
			model := New(ui.NewTheme(false, true))
			model.Resize(120, 30)
			model.active, model.sessionEpoch, model.viewEpoch = true, hostAEpoch, 1
			stampA := model.nextStamp()
			model.actionStamp = stampA
			fromA := signalMsg{stamp: stampA, status: test.status}
			model.Update(fromA)
			if !strings.Contains(model.View().Content, test.status) {
				t.Fatal("active host A's native outcome was not presented")
			}

			model.Close()
			model.sessionEpoch = hostBEpoch
			model.resetData()
			model.active = true
			if strings.Contains(model.View().Content, test.status) {
				t.Fatal("host A's signal outcome was presented under the new host B session")
			}
			model.Update(fromA)
			if strings.Contains(model.View().Content, test.status) {
				t.Fatal("late host A outcome repopulated the new session after reset")
			}

			const statusB = "Native signal accepted: TERM 52/9 on host B; process exit unverified"
			stampB := model.nextStamp()
			model.actionStamp = stampB
			model.Update(signalMsg{stamp: stampB, status: statusB})
			model.Update(fromA)
			content := model.View().Content
			if !strings.Contains(content, statusB) || strings.Contains(content, test.status) {
				t.Fatal("late host A result replaced host B's current native outcome")
			}
		})
	}
}

func TestOptionalProcessMetricsDistinguishUnknownAndMeasuredZero(t *testing.T) {
	t.Parallel()
	zero, resident := uint64(0), uint64(4096)
	cases := []struct {
		read        *uint64
		write       *uint64
		rss         *uint64
		virtual     *uint64
		name        string
		wantRead    string
		wantWrite   string
		wantRSS     string
		wantVirtual string
	}{
		{name: "unknown", wantRead: "—", wantWrite: "—", wantRSS: "—", wantVirtual: "—"},
		{
			name: "measured-zero", read: &zero, write: &zero, rss: &zero, virtual: &zero,
			wantRead: "0 B", wantWrite: "0 B", wantRSS: "0 B", wantVirtual: "0 B",
		},
		{
			name: "independent-presence", read: &zero, rss: &resident,
			wantRead: "0 B", wantWrite: "—", wantRSS: "4.0 KiB", wantVirtual: "—",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			process := &v1.Process{
				Ref:       &v1.ProcessRef{HostId: "host", BootId: "boot", Namespace: "pid:[1]", Pid: 1},
				ReadBytes: test.read, WriteBytes: test.write, RssBytes: test.rss, VirtualBytes: test.virtual,
			}
			record := &v1.Record{Id: "native-metrics", Value: &v1.Record_Process{Process: process}}
			model := New(ui.NewTheme(false, true))
			model.installForest([]*v1.Record{record})
			cells := make([]string, processColumns)
			model.rows.Cells(0, cells)
			if cells[3] != test.wantRSS {
				t.Fatalf("RSS cell = %q, want %q", cells[3], test.wantRSS)
			}
			model.detailLines = detailPreview(process, nil)
			model.detailsOpen = true
			model.Resize(120, 30)
			content := strings.Join(model.detailView(), "\n")
			if !strings.Contains(content, "Cumulative I/O: read="+test.wantRead+" write="+test.wantWrite) ||
				!strings.Contains(content, "Virtual="+test.wantVirtual+" • threads=") {
				t.Fatalf("optional metric presence changed in selected detail:\n%s", content)
			}
		})
	}
}
