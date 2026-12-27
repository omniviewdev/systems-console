package observations

import (
	"strconv"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	keyEnter            = "enter"
	keyEscape           = "esc"
	notRequestedText    = "not requested"
	probeResourceGroups = "resource-groups"
	defaultGroupRoot    = "."
	groupDepth          = 2
	groupMaximum        = 512
	maxRootBytes        = 1024
	microsPerNano       = 1000
	groupNotGranted     = "Not granted: profile resource_groups (--resource-groups with --local)"
	cpuCoresUnit        = " cores"
)

func groupFields() []string {
	return []string{"cpu", "memory", "memory.events", "pids", "io", "pressure"}
}

// groupSample is the previous cumulative CPU reading of one group lifetime, keyed by object ID.
type groupSample struct{ usageUsec, endNs uint64 }

type groupState struct {
	previous map[uint64]groupSample
	cores    map[uint64]float64
	root     string
	draft    string
	editing  bool
}

func (state *groupState) reset() {
	state.previous, state.cores = nil, nil
}

// groupRoot is the cgroup directory below which groups are listed.
func (model *Model) groupRoot() string {
	if model.groups.root == "" {
		return defaultGroupRoot
	}
	return model.groups.root
}

func (model *Model) groupSelection() *v1.ResourceGroupSelection {
	return &v1.ResourceGroupSelection{Roots: []string{model.groupRoot()}, Depth: groupDepth, MaxGroups: groupMaximum}
}

func (model *Model) groupsGranted() bool {
	server := model.session.Server()
	return server != nil && server.ResourceGroups
}

// validRootText mirrors the broker's rule so a bad root is refused before any request.
func validRootText(root string) bool {
	if root == "." {
		return true
	}
	if root == "" || len(root) > maxRootBytes || !utf8.ValidString(root) || strings.HasPrefix(root, "/") {
		return false
	}
	for component := range strings.SplitSeq(root, "/") {
		if component == "" || component == "." || component == ".." || strings.ContainsFunc(component, isControl) {
			return false
		}
	}
	return true
}

func isControl(character rune) bool { return character < ' ' || character == 0x7f }

func (model *Model) rootKey(event tea.KeyPressMsg) {
	switch event.String() {
	case keyEnter:
		model.groups.editing = false
		if validRootText(model.groups.draft) {
			model.groups.root = model.groups.draft
			model.status = "Reading groups below " + ui.Safe(model.groups.root)
		} else {
			model.status = "Root must be a relative cgroup path such as system.slice, or ."
			return
		}
	case keyEscape:
		model.groups.editing = false
	case "backspace", "ctrl+h":
		if model.groups.draft != "" {
			_, size := utf8.DecodeLastRuneInString(model.groups.draft)
			model.groups.draft = model.groups.draft[:len(model.groups.draft)-size]
		}
	case "ctrl+u":
		model.groups.draft = ""
	default:
		if text := event.Key().Text; text != "" && len(model.groups.draft)+len(text) <= maxRootBytes {
			model.groups.draft += text
		}
	}
}

// updateGroupCPU derives CPU cores per group from cumulative usage over each group's own read window.
// A reset counter, a replaced group (new object ID), or a missing window leaves the rate unknown.
func (model *Model) updateGroupCPU(records []*v1.Record) {
	next := make(map[uint64]groupSample, len(records))
	cores := make(map[uint64]float64, len(records))
	for _, record := range records {
		group := record.GetResourceGroup()
		if group == nil || group.GetCpu().UsageUsec == nil || group.ReadEndMonotonicNs == nil {
			continue
		}
		id := group.GetRef().GetObjectId()
		sample := groupSample{usageUsec: group.GetCpu().GetUsageUsec(), endNs: group.GetReadEndMonotonicNs()}
		next[id] = sample
		before, seen := model.groups.previous[id]
		if seen && sample.usageUsec >= before.usageUsec && sample.endNs > before.endNs {
			cores[id] = float64(sample.usageUsec-before.usageUsec) * microsPerNano / float64(sample.endNs-before.endNs)
		}
	}
	model.groups.previous, model.groups.cores = next, cores
}

func groupStatus(status v1.ResourceGroupFieldStatus) string {
	switch status {
	case v1.ResourceGroupFieldStatus_RESOURCE_GROUP_FIELD_STATUS_CONTROLLER_DISABLED:
		return "controller disabled"
	case v1.ResourceGroupFieldStatus_RESOURCE_GROUP_FIELD_STATUS_PRESSURE_DISABLED:
		return "pressure disabled"
	case v1.ResourceGroupFieldStatus_RESOURCE_GROUP_FIELD_STATUS_MISSING:
		return "missing"
	case v1.ResourceGroupFieldStatus_RESOURCE_GROUP_FIELD_STATUS_PERMISSION_DENIED:
		return "denied"
	case v1.ResourceGroupFieldStatus_RESOURCE_GROUP_FIELD_STATUS_MALFORMED:
		return "malformed"
	case v1.ResourceGroupFieldStatus_RESOURCE_GROUP_FIELD_STATUS_FAILED:
		return "failed"
	case v1.ResourceGroupFieldStatus_RESOURCE_GROUP_FIELD_STATUS_UNSPECIFIED:
		return notRequestedText
	case v1.ResourceGroupFieldStatus_RESOURCE_GROUP_FIELD_STATUS_OK:
		return "ok"
	}
	return unknownText
}

func groupOK(status v1.ResourceGroupFieldStatus) bool {
	return status == v1.ResourceGroupFieldStatus_RESOURCE_GROUP_FIELD_STATUS_OK
}

// groupValue shows a value only with an OK status. Any other status names itself and is never zero.
func groupValue(status v1.ResourceGroupFieldStatus, present bool, text string) string {
	if !groupOK(status) {
		return groupStatus(status)
	}
	if !present {
		return absentText
	}
	return text
}

func groupBytes(status v1.ResourceGroupFieldStatus, present bool, value uint64) string {
	return groupValue(status, present, ui.Bytes(value))
}

func groupCount(status v1.ResourceGroupFieldStatus, present bool, value uint64) string {
	return groupValue(status, present, strconv.FormatUint(value, 10))
}

// limitText separates a finite limit, an explicit "unlimited", and an unavailable limit.
func limitText(limit *v1.ResourceGroupLimit, bytes bool) string {
	if limit == nil {
		return notRequestedText
	}
	if !groupOK(limit.GetStatus()) {
		return groupStatus(limit.GetStatus())
	}
	switch {
	case limit.GetUnlimited():
		return "unlimited"
	case limit.Value == nil:
		return absentText
	case bytes:
		return ui.Bytes(limit.GetValue())
	}
	return strconv.FormatUint(limit.GetValue(), 10)
}

func (model *Model) coresText(group *v1.ResourceGroup) string {
	cpu := group.GetCpu()
	if cpu == nil || !groupOK(cpu.GetStatStatus()) {
		return groupStatus(cpu.GetStatStatus())
	}
	if rate, known := model.groups.cores[group.GetRef().GetObjectId()]; known {
		return strconv.FormatFloat(rate, 'f', 2, 64)
	}
	return samplingText
}

func throttleText(cpu *v1.ResourceGroupCPU) string {
	if cpu == nil || !groupOK(cpu.GetThrottlingStatus()) {
		return groupStatus(cpu.GetThrottlingStatus())
	}
	if cpu.NrThrottled == nil || cpu.NrPeriods == nil {
		return absentText
	}
	return strconv.FormatUint(cpu.GetNrThrottled(), 10) + "/" + strconv.FormatUint(cpu.GetNrPeriods(), 10)
}

func memoryCell(memory *v1.ResourceGroupMemory) string {
	if memory == nil {
		return notRequestedText
	}
	return groupBytes(memory.GetCurrentStatus(), memory.CurrentBytes != nil, memory.GetCurrentBytes()) +
		" / " + limitText(memory.GetMax(), true)
}

func oomCell(memory *v1.ResourceGroupMemory) string {
	events := memory.GetEvents()
	if memory == nil || !groupOK(memory.GetEventsStatus()) {
		return groupStatus(memory.GetEventsStatus())
	}
	if events == nil || events.OomKill == nil {
		return absentText
	}
	return strconv.FormatUint(events.GetOomKill(), 10)
}

func tasksCell(pids *v1.ResourceGroupPids) string {
	if pids == nil {
		return notRequestedText
	}
	return groupCount(pids.GetCurrentStatus(), pids.Current != nil, pids.GetCurrent())
}

func groupCells(group *v1.ResourceGroup, model *Model, cells []string) {
	cells[0] = known(group.GetRef().GetPath())
	cells[1] = model.coresText(group)
	cells[2] = throttleText(group.GetCpu())
	cells[3] = memoryCell(group.GetMemory())
	cells[4] = oomCell(group.GetMemory())
	cells[5] = tasksCell(group.GetPids())
}

func groupColumns() []ui.Column {
	return []ui.Column{
		{Title: "Group", Width: 0},
		{Title: "CPU cores", Width: groupCoresWidth},
		{Title: "Throttled", Width: groupThrottleWidth},
		{Title: "Memory / max", Width: groupMemoryWidth},
		{Title: "OOM kills", Width: groupOOMWidth},
		{Title: "Tasks", Width: groupTasksWidth},
	}
}

const (
	groupCoresWidth    = 12
	groupThrottleWidth = 12
	groupMemoryWidth   = 26
	groupOOMWidth      = 10
	groupTasksWidth    = 8
)

func groupDetails(text *detailText, group *v1.ResourceGroup, model *Model) {
	text.add("Path", group.GetRef().GetPath())
	text.measurement("CPU cores", model.coresText(group))
	events := notRequestedText
	if group.GetEventsStatus() != v1.ResourceGroupFieldStatus_RESOURCE_GROUP_FIELD_STATUS_UNSPECIFIED {
		events = groupValue(group.GetEventsStatus(), group.Populated != nil, groupLifecycle(group))
	}
	text.measurement("State", events)
	cpuDetails2(text, group.GetCpu())
	memoryDetails(text, group.GetMemory())
	pidDetails(text, group.GetPids())
	ioDetails(text, group.GetIo())
	pressureDetails(text, group.GetPressure())
	if !text.diagnostics() {
		return
	}
	ref := group.GetRef()
	text.add("Object ID", number(ref.GetObjectId()))
	text.add("Namespace", ref.GetNamespace())
	text.add("Host ID", ref.GetHostId())
	text.add("Boot ID", ref.GetBootId())
	text.add("Parent", group.GetParent().GetPath())
	text.add("Meaning",
		"Counters are cumulative for the group and its descendants. I/O rows are block I/O submitted by this "+
			"group's tasks, per device: stacked devices each count the same I/O, so rows are not summed, and "+
			"ZFS, network storage and kernel-thread I/O are not counted.")
}

func groupLifecycle(group *v1.ResourceGroup) string {
	state := "empty"
	if group.GetPopulated() {
		state = "populated"
	}
	switch {
	case group.Frozen == nil:
		return state + " · frozen unknown"
	case group.GetFrozen():
		return state + " · frozen"
	}
	return state
}

func cpuDetails2(text *detailText, cpu *v1.ResourceGroupCPU) {
	if cpu == nil {
		text.measurement("CPU", notRequestedText)
		return
	}
	text.measurement("CPU time", groupValue(cpu.GetStatStatus(), cpu.UsageUsec != nil,
		strconv.FormatFloat(float64(cpu.GetUsageUsec())/microsPerSecond, 'f', 2, 64)+" s cumulative"))
	text.measurement("Throttled", throttleText(cpu)+" periods")
	text.measurement("Throttled time", groupValue(cpu.GetThrottlingStatus(), cpu.ThrottledUsec != nil,
		strconv.FormatFloat(float64(cpu.GetThrottledUsec())/microsPerSecond, 'f', 2, 64)+" s summed over CPUs"))
	quota := limitText(cpu.GetMax(), false)
	if groupOK(cpu.GetMax().GetStatus()) && cpu.GetMax().Value != nil && cpu.PeriodUsec != nil {
		quota += " µs per " + strconv.FormatUint(cpu.GetPeriodUsec(), 10) + " µs"
	}
	text.measurement("CPU quota", quota)
}

func memoryDetails(text *detailText, memory *v1.ResourceGroupMemory) {
	if memory == nil {
		text.measurement("Memory", notRequestedText)
		return
	}
	text.measurement(
		"Memory",
		groupBytes(memory.GetCurrentStatus(), memory.CurrentBytes != nil, memory.GetCurrentBytes()),
	)
	text.measurement("Peak", groupBytes(memory.GetPeakStatus(), memory.PeakBytes != nil, memory.GetPeakBytes())+
		" (since creation)")
	for _, limit := range []struct {
		value *v1.ResourceGroupLimit
		label string
	}{
		{memory.GetMax(), "Max"},
		{memory.GetHigh(), "High"},
		{memory.GetLow(), "Low"},
		{memory.GetMin(), "Min"},
		{memory.GetSwapMax(), "Swap max"},
	} {
		text.measurement(limit.label, limitText(limit.value, true))
	}
	text.measurement("Swap", groupBytes(memory.GetSwapCurrentStatus(), memory.SwapCurrentBytes != nil,
		memory.GetSwapCurrentBytes()))
	events := memory.GetEvents()
	status := memory.GetEventsStatus()
	text.measurement("OOM kills", groupCount(status, events.OomKill != nil, events.GetOomKill()))
	text.measurement("OOM events", groupCount(status, events.Oom != nil, events.GetOom()))
	text.measurement("High / max hits", groupCount(status, events.High != nil, events.GetHigh())+" / "+
		groupCount(status, events.Max != nil, events.GetMax()))
}

func pidDetails(text *detailText, pids *v1.ResourceGroupPids) {
	if pids == nil {
		text.measurement("Tasks", notRequestedText)
		return
	}
	text.measurement("Tasks", groupCount(pids.GetCurrentStatus(), pids.Current != nil, pids.GetCurrent())+
		" · max "+limitText(pids.GetMax(), false))
	text.measurement("Fork failures", groupCount(pids.GetEventsStatus(), pids.EventsMax != nil, pids.GetEventsMax()))
}

func ioDetails(text *detailText, input *v1.ResourceGroupIO) {
	if input == nil {
		text.measurement("I/O", notRequestedText)
		return
	}
	if !groupOK(input.GetStatus()) {
		text.measurement("I/O", groupStatus(input.GetStatus()))
		return
	}
	if len(input.GetDevices()) == 0 {
		text.measurement("I/O", "no accounted block I/O")
		return
	}
	for _, device := range input.GetDevices() {
		text.measurement("I/O "+strconv.FormatUint(uint64(device.GetMajor()), 10)+":"+
			strconv.FormatUint(uint64(device.GetMinor()), 10),
			"read "+optionalBytesPresent(device.ReadBytes != nil, device.GetReadBytes())+
				" · write "+optionalBytesPresent(device.WriteBytes != nil, device.GetWriteBytes())+
				" · ios "+optionalCount(device.ReadIos != nil, device.GetReadIos())+"/"+
				optionalCount(device.WriteIos != nil, device.GetWriteIos()))
	}
}

func pressureDetails(text *detailText, pressure *v1.ResourceGroupPressure) {
	if pressure == nil {
		text.measurement("Pressure", notRequestedText)
		return
	}
	for _, item := range []struct {
		value  *v1.Pressure
		label  string
		status v1.ResourceGroupFieldStatus
	}{
		{pressure.GetCpu(), "CPU PSI", pressure.GetCpuStatus()},
		{pressure.GetMemory(), "Memory PSI", pressure.GetMemoryStatus()},
		{pressure.GetIo(), "I/O PSI", pressure.GetIoStatus()},
	} {
		if !groupOK(item.status) {
			text.measurement(item.label, groupStatus(item.status))
			continue
		}
		text.measurement(item.label, pressureText(item.value, true))
	}
}

// groupHeader is the two-line header over Groups: the chosen root and how to change it.
func (model *Model) groupHeader(width int) string {
	first := ui.Description(model.theme, "Root", ui.Safe(model.groupRoot())+" · depth "+
		strconv.Itoa(groupDepth)+" · at most "+strconv.Itoa(groupMaximum)+" groups")
	second := ui.Description(model.theme, "Change", "o enters a root such as system.slice or qemu.slice; . is the top")
	if model.groups.editing {
		first = ui.Description(model.theme, "Root ›", ui.Safe(model.groups.draft)+"▏")
		second = ui.Description(model.theme, "Enter", "reads below this root · Esc cancels")
	}
	return ui.Clip(first, width) + "\n" + ui.Clip(second, width)
}

// rootCommand edits the root and restarts the read when Enter accepts a valid one.
func (model *Model) rootCommand(event tea.KeyPressMsg) tea.Cmd {
	model.rootKey(event)
	if !model.groups.editing && validRootText(model.groups.draft) && event.String() == keyEnter {
		return model.start(false)
	}
	return nil
}

// startRootEdit opens the root prompt in Groups; the current root stays visible in the header.
func (model *Model) startRootEdit() {
	if model.current().mode == groupRows {
		model.groups.editing, model.groups.draft = true, ""
	}
}

// inputKey routes a key to whichever text prompt is open.
func (model *Model) inputKey(event tea.KeyPressMsg) tea.Cmd {
	if model.searching {
		model.searchKey(event)
		return nil
	}
	return model.rootCommand(event)
}
