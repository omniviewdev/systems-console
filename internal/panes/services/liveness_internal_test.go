package services

import (
	"errors"
	"strings"
	"testing"
	"time"

	v1 "github.com/omniviewdev/systems-broker/api/v1"
)

func unitModel(t *testing.T) *Model {
	t.Helper()
	model, _ := serviceModel(t)
	model.unitMode = true
	model.syncNativeTable()
	model.observed = time.Now().Add(-5 * time.Minute).UnixNano()
	model.echoOK, model.echoAt = time.Now(), time.Now()
	return model
}

func TestQuietUnitStreamIsNotShownAsDead(t *testing.T) {
	t.Parallel()
	model := unitModel(t)
	if toolbar := model.toolbar(); !strings.Contains(toolbar, "LIVE · quiet") {
		t.Fatalf("a quiet stream whose broker answers must say so: %q", toolbar)
	}
}

func TestFrozenUnitStreamShowsNoResponse(t *testing.T) {
	t.Parallel()
	model := unitModel(t)
	model.echoOK = time.Now().Add(-2 * echoStaleAfter)
	toolbar := model.toolbar()
	if !strings.Contains(toolbar, "NO RESPONSE") || strings.Contains(toolbar, "LIVE") {
		t.Fatalf("a frozen stream must not be LIVE: %q", toolbar)
	}
}

func TestEchoFailureDoesNotRefreshLiveness(t *testing.T) {
	t.Parallel()
	model := unitModel(t)
	model.echoAt = time.Now().Add(-time.Hour)
	before := model.echoOK
	if model.echoCommand() == nil || !model.echoPending {
		t.Fatal("an overdue echo was not started")
	}
	model.echoed(&echoMsg{stamp: model.stamp(), watch: model.watch, err: errors.New("timeout")})
	if !model.echoOK.Equal(before) || model.echoPending {
		t.Fatal("a failed echo changed liveness or stayed pending")
	}
}

func TestMembershipIsAgedAndDroppedWhenTheServiceChanges(t *testing.T) {
	t.Parallel()
	model, _ := serviceModel(t)
	model.serviceProcesses = true
	key := model.table.Selected()
	model.aux.key = key
	model.processesArrived(&processesMsg{
		stamp: model.stamp(), id: model.auxID, key: key, fingerprint: rowFingerprint(model.selected()),
		snapshot: &v1.ServiceProcessesSnapshot{Processes: []*v1.ServiceProcessMember{{Name: "worker"}}},
	})
	if lines := strings.Join(
		model.auxLines(),
		"\n",
	); !strings.Contains(lines, "worker") ||
		!strings.Contains(lines, "read ") {
		t.Fatalf("membership must show its age: %q", lines)
	}
	model.dropStaleMembership()
	if len(model.aux.processes) == 0 {
		t.Fatal("unchanged service lost its membership")
	}
	model.rows.records[0].native.MainPid = 99 // the service restarted with a new main process
	model.dropStaleMembership()
	if len(model.aux.processes) != 0 || model.aux.processStatus != "" {
		t.Fatal("membership of a restarted service was kept")
	}
}

func TestMissingServiceProcessesGrantIsVisibleInTheToolbarAt80x24(t *testing.T) {
	t.Parallel()
	model, _ := serviceModel(t)
	model.Resize(78, 21)
	model.serviceProcesses = false
	model.requestProcesses()
	if toolbar := model.toolbar(); !strings.Contains(toolbar, "Not granted: service_processes") {
		t.Fatalf("toolbar = %q", toolbar)
	}
}

func TestMembershipReadDuringAServiceChangeIsDropped(t *testing.T) {
	t.Parallel()
	model, _ := serviceModel(t)
	model.serviceProcesses = true
	key := model.table.Selected()
	model.aux.key = key
	requested := rowFingerprint(model.selected())
	model.rows.records[0].native.MainPid = 99 // the service restarted while the read was in flight
	model.processesArrived(&processesMsg{
		stamp: model.stamp(), id: model.auxID, key: key, fingerprint: requested,
		snapshot: &v1.ServiceProcessesSnapshot{Processes: []*v1.ServiceProcessMember{{Name: "old-worker"}}},
	})
	if strings.Contains(strings.Join(model.auxLines(), "\n"), "old-worker") || len(model.aux.processes) != 0 {
		t.Fatal("membership read before a service change was shown as current")
	}
}
