package observations

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/observation"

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

// groupState keeps the previous sample for the SDK's rate rules, and the cores it derived per group lifetime.
type groupState struct {
	previous *observation.ResourceGroupSample
	cores    map[uint64]float64
	root     string
	draft    string
	// collection is the start of the newest collection seen on this stream, and completed the start of
	// the last one known to be whole: every batch of a collection carries the same start, so a new
	// start means the older collection has been delivered in full.
	collection, completed uint64
	editing               bool
}

func (state *groupState) reset() {
	*state = groupState{root: state.root, draft: state.draft, editing: state.editing}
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
	default:
		model.groups.draft = editText(model.groups.draft, event, maxRootBytes)
	}
}

// editText applies one editing key to a one-line prompt: backspace, ctrl+u to clear, or typed text
// without control characters that keeps the prompt within limit bytes.
func editText(text string, event tea.KeyPressMsg, limit int) string {
	switch event.String() {
	case "backspace", "ctrl+h":
		_, size := utf8.DecodeLastRuneInString(text)
		return text[:len(text)-size]
	case "ctrl+u":
		return ""
	}
	if typed := event.Key().Text; typed != "" && len(text)+len(typed) <= limit &&
		!strings.ContainsFunc(typed, isControl) {
		return text + typed
	}
	return text
}

// updateGroupCPU derives CPU cores per group with the SDK's rate rules (one group lifetime, each group's own read
// window, no counter reset). A watch resends only groups whose record changed, so a group that was not resent
// although a later whole collection finished used no CPU since its last read: that is 0.00, not a missing rate.
// Without a later whole collection (a stalled stream, a chunk still on the way) a rate stays as it was.
func (model *Model) updateGroupCPU(records []*v1.Record, batch *v1.Batch) {
	state := &model.groups
	if start := batch.GetCollectionStartMonotonicNs(); start > state.collection {
		state.completed, state.collection = state.collection, start
	}
	current := &observation.ResourceGroupSample{Instance: batch.GetInstanceId()}
	for _, record := range records {
		if group := record.GetResourceGroup(); group != nil {
			ref := group.GetRef()
			current.HostID, current.BootID, current.Namespace = ref.GetHostId(), ref.GetBootId(), ref.GetNamespace()
			current.Groups = append(current.Groups, group)
		}
	}
	slices.SortFunc(current.Groups, func(left, right *v1.ResourceGroup) int {
		return cmp.Compare(left.GetRef().GetObjectId(), right.GetRef().GetObjectId())
	})
	cadence := time.Duration(batch.GetIntervalMs()) * time.Millisecond
	rates := observation.ResourceGroupRates(state.previous, current, cadence)
	cores := make(map[uint64]float64, len(rates))
	for index := range rates {
		rate, group := &rates[index], current.Groups[index]
		switch {
		case rate.CPUCores != nil:
			cores[rate.ObjectID] = *rate.CPUCores
		case !state.unchanged(group):
			// A new lifetime, a reset counter or a gap has no rate to carry.
		case state.idleSince(group):
			cores[rate.ObjectID] = 0
		default:
			if carried, known := state.cores[rate.ObjectID]; known {
				cores[rate.ObjectID] = carried
			}
		}
	}
	state.previous, state.cores = current, cores
}

// unchanged reports whether group is the same read as in the previous sample: a watch did not resend it.
func (state *groupState) unchanged(group *v1.ResourceGroup) bool {
	if state.previous == nil || group.ReadEndMonotonicNs == nil {
		return false
	}
	id := group.GetRef().GetObjectId()
	index, found := slices.BinarySearchFunc(state.previous.Groups, id, func(old *v1.ResourceGroup, id uint64) int {
		return cmp.Compare(old.GetRef().GetObjectId(), id)
	})
	return found && state.previous.Groups[index].GetReadEndMonotonicNs() == group.GetReadEndMonotonicNs()
}

// idleSince reports whether a whole collection after group's last read left it unchanged.
func (state *groupState) idleSince(group *v1.ResourceGroup) bool {
	return groupOK(group.GetCpu().GetStatStatus()) && group.GetCpu().UsageUsec != nil &&
		group.GetReadEndMonotonicNs() < state.completed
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
	cells[0] = known(model.relativeGroupPath(group.GetRef().GetPath()))
	cells[1] = model.coresText(group)
	cells[2] = throttleText(group.GetCpu())
	cells[3] = memoryCell(group.GetMemory())
	cells[4] = oomCell(group.GetMemory())
	cells[5] = tasksCell(group.GetPids())
}

func groupColumns() []ui.Column {
	return []ui.Column{
		{Title: "Group", Width: 0, Min: groupNameWidth, Middle: true},
		{Title: "CPU cores", Width: groupCoresWidth},
		{Title: "Throttled", Width: groupThrottleWidth},
		{Title: "Memory / max", Width: groupMemoryWidth},
		{Title: "OOM kills", Width: groupOOMWidth},
		{Title: "Tasks", Width: groupTasksWidth},
	}
}

const (
	groupNameWidth     = 24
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
	groupCPUDetails(text, group.GetCpu())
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

func groupCPUDetails(text *detailText, cpu *v1.ResourceGroupCPU) {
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
	if cpu.GetMax().GetUnlimited() && groupOK(cpu.GetMax().GetStatus()) && cpu.GetNrThrottled() > 0 {
		quota += " (own limit; a parent group can throttle)"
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
	if len(model.rows.items) >= groupMaximum {
		second = ui.Description(model.theme, "Limit", "only "+strconv.Itoa(groupMaximum)+
			" groups are read; more exist below this root. o chooses a narrower root")
	}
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

// relativeGroupPath shows a group's path below the chosen root; the root itself reads as ".".
func (model *Model) relativeGroupPath(path string) string {
	root := model.groupRoot()
	switch {
	case root == defaultGroupRoot || path == "":
		return path
	case path == root:
		return "."
	}
	return strings.TrimPrefix(path, root+"/")
}
