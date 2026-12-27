package services

import (
	"context"
	"errors"
	"math"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"

	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	probeServices       = "services"
	probeServiceUnits   = "service-units"
	auxTimeout          = 10 * time.Second
	maxRelationLines    = 6
	maxMembers          = 40
	notGrantedProcesses = "Service processes not granted (profile service_processes; --service-processes with --local)"
	notGrantedNotice    = "Not granted: service_processes"
	managerSystemd      = "systemd"
	absentValue         = "—"
)

type unitDetailMsg struct {
	err     error
	details *v1.ServiceUnitDetails
	key     string
	stamp   stamp
	id      requestID
}

type processesMsg struct {
	err         error
	snapshot    *v1.ServiceProcessesSnapshot
	key         string
	fingerprint string
	stamp       stamp
	id          requestID
}

// auxState holds explicitly requested facts for the selected service only.
type auxState struct {
	read          time.Time
	fingerprint   string
	processStatus string
	unitStatus    string
	key           string
	processes     []string
	unit          []string
}

func (m *Model) invalidateAux() {
	m.aux = auxState{}
	m.auxID++
}

// toggleUnits switches between the service list and loaded services plus timers.
func (m *Model) toggleUnits() tea.Cmd {
	m.unitMode = !m.unitMode
	m.rows = serviceRows{}
	m.table.Sync(&m.rows)
	m.syncNativeTable()
	m.invalidateInspection()
	status := "Loading services…"
	if m.unitMode {
		status = "Loading service units…"
	}
	return m.startWatch(status)
}

func (m *Model) probe() string {
	if m.unitMode {
		return probeServiceUnits
	}
	return probeServices
}

// requestUnitDetails reads one unit's whitelisted properties. Only a selected GET returns them.
func (m *Model) requestUnitDetails(row *serviceRow) tea.Cmd {
	if row.native.GetManager() != managerSystemd || m.sdk == nil || m.ctx == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(m.ctx, auxTimeout)
	m.aux.unit, m.aux.unitStatus, m.aux.key = nil, "Loading unit properties…", row.key
	id, current, key, sdk, name := m.auxID, m.stamp(), row.key, m.sdk, row.native.GetName()
	return func() tea.Msg {
		defer cancel()
		batch, err := sdk.Call(ctx, &v1.Request{Probe: probeServiceUnits, Operation: v1.Operation_GET, Id: name})
		if err != nil {
			return unitDetailMsg{stamp: current, id: id, key: key, err: err}
		}
		records := batch.GetRecords()
		if len(records) != 1 || records[0].GetId() != name || records[0].GetServiceUnit().GetName() != name {
			return unitDetailMsg{
				stamp: current, id: id, key: key,
				err: errors.New("broker returned a different unit; properties discarded"),
			}
		}
		return unitDetailMsg{stamp: current, id: id, key: key, details: records[0].GetServiceUnit().GetDetails()}
	}
}

func (m *Model) unitDetailArrived(message *unitDetailMsg) {
	if !m.accepts(message.stamp) || message.id != m.auxID || message.key != m.table.Selected() {
		return
	}
	if message.err != nil {
		m.aux.unitStatus = "Unit properties unavailable: " + statusText(message.err)
		return
	}
	if message.details == nil {
		m.aux.unitStatus = "Unit properties absent (the broker returned no details)"
		return
	}
	m.aux.unitStatus, m.aux.unit = "Unit properties", unitPropertyLines(message.details)
}

func unitPropertyLines(details *v1.ServiceUnitDetails) []string {
	lines := []string{
		"Type: " + optionalValue(details.ServiceType != nil, details.GetServiceType()),
		"Result: " + optionalValue(details.Result != nil, details.GetResult()),
		"Main exit: " + exitText(details.ExecMainCode != nil, details.GetExecMainCode(),
			details.ExecMainStatus != nil, details.GetExecMainStatus()),
		"Exited: " + microsText(details.ExecMainExitRealtimeUs != nil, details.GetExecMainExitRealtimeUs()),
		"Active since: " + microsText(details.ActiveEnterRealtimeUs != nil, details.GetActiveEnterRealtimeUs()),
		"State changed: " + microsText(details.StateChangeRealtimeUs != nil, details.GetStateChangeRealtimeUs()),
		"Invocation: " + optionalValue(details.InvocationId != nil, details.GetInvocationId()),
		"Next elapse: " + microsText(details.NextElapseRealtimeUs != nil, details.GetNextElapseRealtimeUs()),
		"Next (estimated): " + microsText(details.NextElapseEstimatedRealtimeUs != nil,
			details.GetNextElapseEstimatedRealtimeUs()) + " · clock changes can invalidate it",
		"Last trigger: " + microsText(details.LastTriggerRealtimeUs != nil, details.GetLastTriggerRealtimeUs()),
		"Main PID: " + observedPIDText(details.MainPid != nil, details.GetMainPid()),
	}
	if details.GetMainProcessRowId() != "" {
		lines = append(lines, "Main process row: "+details.GetMainProcessRowId())
	}
	lines = relationLines(lines, "Triggers", details.GetTriggers())
	lines = relationLines(lines, "Requires", details.GetRequires())
	lines = relationLines(lines, "Wants", details.GetWants())
	for _, limitation := range details.GetLimitations() {
		lines = append(lines, "Unit limit: "+limitation)
	}
	return lines
}

func relationLines(lines []string, label string, names []string) []string {
	if len(names) == 0 {
		return append(lines, label+": none reported")
	}
	shown := names[:min(len(names), maxRelationLines)]
	line := label + " (" + strconv.Itoa(len(names)) + "): " + strings.Join(shown, ", ")
	if len(names) > len(shown) {
		line += ", …"
	}
	return append(lines, line)
}

func optionalValue(present bool, value string) string {
	if !present {
		return absentValue
	}
	return knownLabel(value)
}

func observedPIDText(present bool, pid uint32) string {
	if !present {
		return absentValue
	}
	return strconv.FormatUint(uint64(pid), 10) + " (observed association, not a process lifetime)"
}

// microsText formats a native Unix-microsecond instant; absent and zero are not epochs.
func microsText(present bool, micros uint64) string {
	if !present || micros == 0 || micros > math.MaxInt64 {
		return absentValue
	}
	return time.UnixMicro(int64(micros)).UTC().Format(time.RFC3339)
}

func exitText(hasCode bool, code int32, hasStatus bool, status int32) string {
	if !hasCode && !hasStatus {
		return absentValue
	}
	text := "status " + absentValue
	if hasStatus {
		text = "status " + strconv.FormatInt(int64(status), 10)
	}
	if hasCode {
		text += " · wait code " + strconv.FormatInt(int64(code), 10)
	}
	return text + " (status is qualified by the wait code)"
}

// requestProcesses reads the selected service's current process membership.
func (m *Model) requestProcesses() tea.Cmd {
	row := m.selected()
	switch {
	case row == nil:
		m.notice = "No received service selected"
		return nil
	case !m.serviceProcesses:
		// The short notice sits in the toolbar so it is visible without scrolling at 80 x 24.
		m.aux.processStatus, m.aux.processes, m.aux.key = notGrantedProcesses, nil, row.key
		m.notice = notGrantedNotice
		return nil
	case row.native.GetManager() == "" || row.scope == "":
		m.notice = "Unknown manager or scope · membership unavailable"
		return nil
	case m.sdk == nil || m.ctx == nil:
		m.notice = "Disconnected · request membership after reconnecting"
		return nil
	}
	request := &v1.ServiceProcessesRequest{
		Manager: row.native.GetManager(),
		Scope:   row.scope,
		Name:    row.native.GetName(),
	}
	if row.unit != nil {
		// Only the unit inventory carries the generation format this read accepts.
		request.ManagerGeneration = row.unit.GetManagerGeneration()
	}
	if !client.ValidServiceProcessesRequest(request) {
		m.notice = "Service processes need one exact native service"
		return nil
	}
	ctx, cancel := context.WithTimeout(m.ctx, auxTimeout)
	m.aux.processes, m.aux.processStatus, m.aux.key = nil, "Loading service processes…", row.key
	m.details, m.diagnostics, m.detailOffset = true, false, 0
	id, current, key, sdk, fingerprint := m.auxID, m.stamp(), row.key, m.sdk, rowFingerprint(row)
	return func() tea.Msg {
		defer cancel()
		snapshot, err := sdk.ServiceProcesses(ctx, request)
		if err == nil && !client.ValidServiceProcessesSnapshot(request, snapshot) {
			err = errors.New("broker returned membership for a different service; discarded")
		}
		return processesMsg{stamp: current, id: id, key: key, fingerprint: fingerprint, snapshot: snapshot, err: err}
	}
}

func (m *Model) processesArrived(message *processesMsg) {
	if !m.accepts(message.stamp) || message.id != m.auxID || message.key != m.table.Selected() {
		return
	}
	if message.err != nil {
		m.aux.processStatus = "Service processes unavailable: " + statusText(message.err)
		return
	}
	row := m.selected()
	if row == nil || rowFingerprint(row) != message.fingerprint {
		// The service changed while the read was in flight; its members would be shown as current.
		m.aux.processes, m.aux.processStatus = nil, "Service changed while reading; press p again"
		return
	}
	m.aux.processStatus, m.aux.processes = "Service processes", processLines(message.snapshot)
	m.aux.read, m.aux.fingerprint = time.Now(), message.fingerprint
}

// rowFingerprint changes when the selected service is restarted, stopped, or otherwise changes
// state, so membership read earlier is not shown as current.
func rowFingerprint(row *serviceRow) string {
	native := row.native
	fingerprint := native.GetActiveState() + "\x00" + native.GetSubState() + "\x00" +
		strconv.FormatUint(uint64(native.GetMainPid()), 10)
	if row.unit != nil {
		fingerprint += "\x00" + strconv.FormatUint(
			row.unit.GetRevision(),
			10,
		) + "\x00" + row.unit.GetManagerGeneration()
	}
	return fingerprint
}

// dropStaleMembership clears membership when the selected service changed since it was read.
func (m *Model) dropStaleMembership() {
	row := m.selected()
	if m.aux.read.IsZero() || (row != nil && row.key == m.aux.key && rowFingerprint(row) == m.aux.fingerprint) {
		return
	}
	m.aux.processes, m.aux.processStatus, m.aux.read = nil, "", time.Time{}
}

func sourceText(source v1.ServiceProcessSource) string {
	switch source {
	case v1.ServiceProcessSource_SERVICE_PROCESS_SOURCE_SYSTEMD_CGROUP:
		return "systemd cgroup subtree"
	case v1.ServiceProcessSource_SERVICE_PROCESS_SOURCE_LAUNCHD_MAIN:
		return "launchd main process only"
	case v1.ServiceProcessSource_SERVICE_PROCESS_SOURCE_UNSPECIFIED:
		return "unspecified (not membership evidence)"
	}
	return labelUnknown
}

func processLines(snapshot *v1.ServiceProcessesSnapshot) []string {
	members := snapshot.GetProcesses()
	lines := []string{
		"Membership: " + sourceText(snapshot.GetSource()) + " · " + strconv.Itoa(len(members)) + " processes",
	}
	if snapshot.GetPartial() {
		lines = append(lines, "PARTIAL membership; absent rows are not proof of absence")
	}
	for _, limitation := range snapshot.GetLimitations() {
		lines = append(lines, "Limit: "+limitation)
	}
	if group := snapshot.GetCgroup(); group != nil {
		lines = append(lines, "Cgroup (group charge, not member sums): CPU "+
			cumulativeSeconds(group.CpuTimeNs != nil, group.GetCpuTimeNs())+" · memory "+
			bytesText(group.MemoryCurrentBytes != nil, group.GetMemoryCurrentBytes()))
	}
	for _, member := range members[:min(len(members), maxMembers)] {
		lines = append(lines, "  "+member.GetName()+" · CPU "+
			cumulativeSeconds(member.CpuTimeNs != nil, member.GetCpuTimeNs())+" · RSS "+
			bytesText(member.ResidentBytes != nil, member.GetResidentBytes()))
	}
	if len(members) > maxMembers {
		lines = append(lines, "  … "+strconv.Itoa(len(members)-maxMembers)+" more not shown")
	}
	return lines
}

func cumulativeSeconds(present bool, nanoseconds uint64) string {
	if !present {
		return absentValue
	}
	const nanosPerSecond = 1e9
	return strconv.FormatFloat(float64(nanoseconds)/nanosPerSecond, 'f', 2, 64) + " s cumulative"
}

func bytesText(present bool, value uint64) string {
	if !present {
		return absentValue
	}
	return ui.Bytes(value)
}

// auxLines renders requested unit properties and service membership for the selected row.
// Fact lines are plain text built from remote values; every one is escaped here, the single point
// where they become display lines, so a new field cannot forget it.
func (m *Model) auxLines() []string {
	row := m.selected()
	if row == nil || m.aux.key != row.key {
		return nil
	}
	var lines []string
	if m.aux.unitStatus != "" {
		lines = append(lines, m.theme.Heading.Render(ui.Safe(m.aux.unitStatus)))
		lines = appendSafe(lines, m.aux.unit)
	}
	if m.aux.processStatus != "" {
		status := m.aux.processStatus
		if !m.aux.read.IsZero() {
			status += " · read " + time.Since(m.aux.read).Truncate(time.Second).String() + " ago"
		}
		lines = append(lines, m.theme.Heading.Render(ui.Safe(status)))
		lines = appendSafe(lines, m.aux.processes)
	}
	return lines
}

func appendSafe(lines, plain []string) []string {
	for _, line := range plain {
		lines = append(lines, ui.Safe(line))
	}
	return lines
}

// inspectionFacts shows the fresh native properties from an exact inspection.
func (m *Model) inspectionFacts() []string {
	inspection := m.inspection
	if inspection == nil || m.inspectionKey != m.table.Selected() {
		return nil
	}
	return []string{
		ui.Description(m.theme, "Result", optionalValue(inspection.Result != nil, inspection.GetResult())),
		ui.Description(m.theme, "Exit", exitText(inspection.ExecMainCode != nil, inspection.GetExecMainCode(),
			inspection.ExecMainStatus != nil, inspection.GetExecMainStatus())),
		ui.Description(m.theme, "Active", microsText(inspection.ActiveEnterRealtimeUs != nil,
			inspection.GetActiveEnterRealtimeUs())),
		ui.Description(m.theme, "Changed", microsText(inspection.StateChangeRealtimeUs != nil,
			inspection.GetStateChangeRealtimeUs())),
		ui.Description(
			m.theme,
			"Invocation",
			optionalValue(inspection.InvocationId != nil, inspection.GetInvocationId()),
		),
	}
}

func recoveryText(recovery v1.ServiceControlRecovery) string {
	switch recovery {
	case v1.ServiceControlRecovery_SERVICE_CONTROL_RECOVERY_RUNNING:
		return "an observed new activation was running"
	case v1.ServiceControlRecovery_SERVICE_CONTROL_RECOVERY_FAILED_AGAIN:
		return "failed again"
	case v1.ServiceControlRecovery_SERVICE_CONTROL_RECOVERY_TIMED_OUT:
		return "no decisive observation within the bound"
	case v1.ServiceControlRecovery_SERVICE_CONTROL_RECOVERY_UNAVAILABLE:
		return "native state could not establish recovery"
	case v1.ServiceControlRecovery_SERVICE_CONTROL_RECOVERY_UNSPECIFIED:
		return "not requested or not started"
	}
	return labelUnknown
}

// launchdExit shows the historical launchd native wait status without calling it an exit code.
func launchdExit(native *v1.Service) string {
	if native.LastExitStatus == nil {
		return absentValue
	}
	return strconv.FormatInt(int64(native.GetLastExitStatus()), 10) + " (historical native wait status)"
}

const (
	echoInterval = 10 * time.Second
	echoTimeout  = 5 * time.Second
	// echoStaleAfter is how long a unit stream may go without any broker round trip before it is
	// shown as unresponsive instead of quiet.
	echoStaleAfter = 3 * echoInterval
)

type echoMsg struct {
	err   error
	stamp stamp
	watch watchEpoch
}

// echoCommand makes one cheap capability read on the same connection. The unit stream is event
// driven, so silence alone cannot tell a quiet host from a frozen broker; a round trip can.
func (m *Model) echoCommand() tea.Cmd {
	if !m.unitMode || !m.live || m.echoPending || m.sdk == nil || m.ctx == nil ||
		time.Since(m.echoAt) < echoInterval {
		return nil
	}
	m.echoPending = true
	ctx, cancel := context.WithTimeout(m.ctx, echoTimeout)
	current, generation, sdk := m.stamp(), m.watch, m.sdk
	return func() tea.Msg {
		defer cancel()
		_, err := sdk.Call(ctx, &v1.Request{Probe: "capabilities", Operation: v1.Operation_GET, Id: probeServiceUnits})
		return echoMsg{stamp: current, watch: generation, err: err}
	}
}

func (m *Model) echoed(message *echoMsg) {
	if !m.accepts(message.stamp) || message.watch != m.watch {
		return
	}
	m.echoPending = false
	if message.err == nil {
		m.echoAt, m.echoOK = time.Now(), time.Now()
	} else {
		m.echoAt = time.Now()
	}
}

// unresponsive reports a unit stream whose broker has not answered a round trip recently.
func (m *Model) unresponsive(now time.Time) bool {
	return m.unitMode && !m.echoOK.IsZero() && now.Sub(m.echoOK) > echoStaleAfter
}
