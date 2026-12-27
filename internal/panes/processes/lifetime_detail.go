package processes

import (
	"context"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"

	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	notGrantedDetail     = "Process detail: not granted (profile process_detail; --process-detail with --local)"
	notGrantedInventory  = "Process inventory: not granted (profile process_inventory; --process-inventory with --local)"
	maxInventoryRows     = 150
	nanosPerSecond       = 1e9
	unlimitedText        = "unlimited"
	absentFact           = "—"
	inventoryHeaderLines = 2
)

// factText explains an absent value from its native status instead of showing zero.
func factText(code v1.Code, present bool, value string) string {
	if present {
		return value
	}
	switch code {
	case v1.Code_PERMISSION_DENIED:
		return "denied by the OS"
	case v1.Code_UNSUPPORTED:
		return "unsupported on this platform"
	case v1.Code_INTERNAL:
		return "unavailable (native error)"
	case v1.Code_OK, v1.Code_INVALID_ARGUMENT, v1.Code_NOT_FOUND, v1.Code_RESOURCE_GONE, v1.Code_STALE_IDENTITY,
		v1.Code_POLICY_DENIED, v1.Code_RESOURCE_EXHAUSTED, v1.Code_DEADLINE_EXCEEDED, v1.Code_CANCELLED,
		v1.Code_TRANSPORT, v1.Code_DATA_GAP, v1.Code_RESYNC_REQUIRED, v1.Code_INCOMPATIBLE_VERSION:
		return "absent (not reported)"
	}
	return "absent (not reported)"
}

func countFact(code v1.Code, present bool, value uint64) string {
	return factText(code, present, strconv.FormatUint(value, 10))
}

func byteFact(code v1.Code, present bool, value uint64) string {
	return factText(code, present, ui.Bytes(value))
}

func cpuFact(code v1.Code, present bool, nanoseconds uint64) string {
	return factText(code, present, strconv.FormatFloat(float64(nanoseconds)/nanosPerSecond, 'f', 2, 64)+" s")
}

// lifetimeDetail reads the independently granted verified-lifetime detail.
// Any failure is reported as its own state; it never becomes an empty success.
func lifetimeDetail(ctx context.Context, broker *client.Client, ref *v1.ProcessRef, granted bool) []string {
	if !granted {
		return []string{notGrantedDetail}
	}
	batch, err := broker.ProcessDetail(ctx, ref)
	if err != nil {
		return []string{"Process detail unavailable: " + errorText(err)}
	}
	detail := batch.GetProcessDetail()
	lines := []string{"Verified-lifetime detail" + partialMark(batch.GetMetadata())}
	lines = append(lines, memoryFacts(detail)...)
	lines = append(lines, usageFacts(detail)...)
	lines = append(lines, namespaceFacts(detail.GetNamespaces())...)
	return append(lines, cgroupFacts(detail.GetCgroup())...)
}

func partialMark(metadata *v1.Metadata) string {
	if metadata.GetPartial() {
		return " · PARTIAL"
	}
	return ""
}

func memoryFacts(detail *v1.ProcessDetail) []string {
	virtual := detail.GetVirtualStatus()
	lines := []string{
		"  Executable: " + factText(
			detail.GetExecutableStatus(),
			detail.Executable != nil,
			knownText(detail.GetExecutable()),
		),
		"  CPU time: user " + cpuFact(detail.GetCpuStatus(), detail.CpuUserNs != nil, detail.GetCpuUserNs()) +
			" · system " + cpuFact(detail.GetCpuStatus(), detail.CpuSystemNs != nil, detail.GetCpuSystemNs()),
		"  Virtual: " + byteFact(virtual, detail.VirtualBytes != nil, detail.GetVirtualBytes()) +
			" · RSS " + byteFact(virtual, detail.RssBytes != nil, detail.GetRssBytes()),
		"  Page faults: " + countFact(virtual, detail.PageFaults != nil, detail.GetPageFaults()),
	}
	if detail.SmapsStatus != nil || detail.PssBytes != nil {
		smaps := detail.GetSmapsStatus()
		lines = append(lines, "  PSS: "+byteFact(smaps, detail.PssBytes != nil, detail.GetPssBytes())+
			" · private resident "+byteFact(smaps, detail.PrivateResidentBytes != nil, detail.GetPrivateResidentBytes()))
	}
	return lines
}

func usageFacts(detail *v1.ProcessDetail) []string {
	status := detail.GetRusageStatus()
	lines := []string{
		"  Disk I/O: read " + byteFact(status, detail.DiskReadBytes != nil, detail.GetDiskReadBytes()) +
			" · write " + byteFact(status, detail.DiskWriteBytes != nil, detail.GetDiskWriteBytes()),
	}
	if detail.PhysicalFootprintBytes != nil {
		lines = append(lines, "  Physical footprint: "+ui.Bytes(detail.GetPhysicalFootprintBytes()))
	}
	if detail.PageIns != nil || detail.IdleWakeups != nil || detail.InterruptWakeups != nil {
		lines = append(lines, "  Darwin usage: page-ins "+countFact(status, detail.PageIns != nil, detail.GetPageIns())+
			" · idle wakeups "+countFact(status, detail.IdleWakeups != nil, detail.GetIdleWakeups())+
			" · interrupt wakeups "+countFact(status, detail.InterruptWakeups != nil, detail.GetInterruptWakeups()))
	}
	return lines
}

// namespaceFacts reports Linux namespace identities and ID translations. Each list has its own
// status: a list is shown only with OK, an empty OK map means "unset", and anything else is named.
func namespaceFacts(detail *v1.ProcessNamespaceDetail) []string {
	if detail == nil {
		return nil
	}
	lines := []string{"  Namespaces (Linux)"}
	nested := make([]string, 0, len(detail.GetNestedPids()))
	for _, pid := range detail.GetNestedPids() {
		nested = append(nested, strconv.FormatUint(uint64(pid), 10))
	}
	lines = append(lines, "    Nested PIDs (broker namespace first): "+
		listFact(detail.GetNestedPidsStatus(), nested, "none reported"))
	for _, namespace := range detail.GetNamespaces() {
		lines = append(lines, "    "+safeFact(namespace.GetType())+": "+
			factText(namespace.GetStatus(), namespace.Inode != nil, strconv.FormatUint(namespace.GetInode(), 10)))
	}
	lines = append(lines,
		"    UID map: "+listFact(detail.GetUidMapStatus(), idRanges(detail.GetUidMap()), "unset (identity)"),
		"    GID map: "+listFact(detail.GetGidMapStatus(), idRanges(detail.GetGidMap()), "unset (identity)"))
	return lines
}

func listFact(code v1.Code, values []string, empty string) string {
	if code != v1.Code_OK {
		return factText(code, false, "")
	}
	if len(values) == 0 {
		return empty
	}
	return strings.Join(values, " ")
}

func idRanges(ranges []*v1.ProcessIDMapRange) []string {
	values := make([]string, 0, len(ranges))
	for _, item := range ranges {
		values = append(values, strconv.FormatUint(uint64(item.GetInside()), 10)+"→"+
			strconv.FormatUint(uint64(item.GetOutside()), 10)+"+"+strconv.FormatUint(uint64(item.GetCount()), 10))
	}
	return values
}

// cgroupFacts reports the group's limits, not the process's own usage.
func cgroupFacts(group *v1.ProcessCgroupDetail) []string {
	if group == nil {
		return nil
	}
	lines := []string{"  Cgroup limits (group scope, not process usage)"}
	lines = append(lines, "    Memory "+group.GetMemoryVersion()+": current "+
		byteFact(group.GetMemoryCurrentStatus(), group.MemoryCurrentBytes != nil, group.GetMemoryCurrentBytes())+
		" · max "+limitFact(group.GetMemoryMaxStatus(), group.MemoryMaxBytes != nil, group.GetMemoryMaxBytes(),
		group.GetMemoryUnlimited(), true)+
		" · limit events "+countFact(group.GetMemoryLimitEventsStatus(), group.MemoryLimitEvents != nil,
		group.GetMemoryLimitEvents()),
		"    CPU "+group.GetCpuVersion()+": quota "+
			limitFact(
				group.GetCpuStatus(),
				group.CpuQuotaUs != nil,
				group.GetCpuQuotaUs(),
				group.GetCpuUnlimited(),
				false,
			)+
			" per "+countFact(group.GetCpuStatus(), group.CpuPeriodUs != nil, group.GetCpuPeriodUs())+" µs"+
			" · throttled "+countFact(group.GetCpuPeriodsStatus(), group.CpuThrottledPeriods != nil,
			group.GetCpuThrottledPeriods())+" of "+
			countFact(group.GetCpuPeriodsStatus(), group.CpuPeriods != nil, group.GetCpuPeriods())+" periods")
	return append(lines, "    Tasks "+group.GetTasksVersion()+": current "+
		countFact(group.GetTasksCurrentStatus(), group.TasksCurrent != nil, group.GetTasksCurrent())+" · max "+
		limitFact(
			group.GetTasksMaxStatus(),
			group.TasksMax != nil,
			group.GetTasksMax(),
			group.GetTasksUnlimited(),
			false,
		))
}

// limitFact keeps an explicit unlimited observation distinct from an absent limit.
func limitFact(code v1.Code, present bool, value uint64, unlimited, bytes bool) string {
	if unlimited {
		return unlimitedText
	}
	if bytes {
		return byteFact(code, present, value)
	}
	return countFact(code, present, value)
}

type inventoryMsg struct {
	key    string
	status string
	lines  []string
	stamp  messageStamp
}

func (model *Model) requestInventory(section v1.ProcessInventorySection, name string) tea.Cmd {
	model.clearInventory()
	model.diagnostics, model.detailsOpen = true, true
	model.detailOffset = 0
	model.layout()
	model.inventoryName = name
	if !model.profileInventory {
		model.inventoryStatus = notGrantedInventory
		return nil
	}
	row := model.selectedRow()
	switch {
	case row == nil:
		model.inventoryStatus = noSelectionText
		return nil
	case !model.continuous || model.loading:
		model.inventoryStatus = noBaselineText
		return nil
	case !row.Qualified:
		model.inventoryStatus = "Identity unavailable"
		return nil
	}
	model.inventoryKey, model.inventoryStamp = row.Key, model.nextStamp()
	model.inventoryStatus = "Loading " + name + "…"
	ctx, cancel := context.WithTimeout(model.viewContext, requestTimeout)
	model.cancelInventory = cancel
	return inventoryCommand(ctx, cancel, model.broker, copyReference(row.Record.GetProcess().GetRef()),
		section, row.Key, model.inventoryStamp)
}

func inventoryCommand(
	ctx context.Context, cancel context.CancelFunc, broker *client.Client, ref *v1.ProcessRef,
	section v1.ProcessInventorySection, key string, stamp messageStamp,
) tea.Cmd {
	return func() tea.Msg {
		defer cancel()
		batch, err := broker.ProcessInventory(ctx, ref, section)
		if err != nil {
			return inventoryMsg{stamp: stamp, key: key, status: "Inventory unavailable: " + errorText(err)}
		}
		result := inventoryLines(batch)
		return inventoryMsg{stamp: stamp, key: key, lines: result.lines, status: result.status}
	}
}

type inventoryRows struct {
	status string
	lines  []string
}

func inventoryLines(batch *v1.Batch) inventoryRows {
	inventory := batch.GetProcessInventory()
	var lines []string
	var total int
	switch inventory.GetSection() {
	case v1.ProcessInventorySection_PROCESS_INVENTORY_SECTION_FILES:
		total, lines = len(inventory.GetFiles()), fileLines(inventory.GetFiles())
	case v1.ProcessInventorySection_PROCESS_INVENTORY_SECTION_CONNECTIONS:
		total, lines = len(inventory.GetConnections()), connectionLines(inventory.GetConnections())
	case v1.ProcessInventorySection_PROCESS_INVENTORY_SECTION_THREADS:
		total, lines = len(inventory.GetThreads()), threadLines(inventory.GetThreads())
	case v1.ProcessInventorySection_PROCESS_INVENTORY_SECTION_UNSPECIFIED:
		return inventoryRows{status: "Inventory response named no section"}
	}
	status := strconv.Itoa(total) + " rows"
	if total > maxInventoryRows {
		status += " (first " + strconv.Itoa(maxInventoryRows) + " shown)"
	}
	if inventory.GetTruncated() {
		status += " · TRUNCATED by the broker"
	}
	if inventory.GetSkipped() != 0 {
		status += " · " + strconv.FormatUint(uint64(inventory.GetSkipped()), 10) + " skipped (vanished or unreadable)"
	}
	if batch.GetMetadata().GetPartial() {
		status += " · PARTIAL visibility"
	}
	if total == 0 {
		lines = []string{"No rows observed; this is not proof that none exist when partial or denied"}
	}
	return inventoryRows{status: status, lines: lines}
}

func fileLines(files []*v1.ProcessFile) []string {
	lines := make([]string, 0, min(len(files), maxInventoryRows))
	for _, file := range files[:min(len(files), maxInventoryRows)] {
		path := absentFact
		if file.Path != nil {
			path = safeFact(file.GetPath())
		}
		lines = append(lines, "  fd "+strconv.FormatUint(uint64(file.GetFd()), 10)+" "+accessMode(file.GetAccessMode())+
			" "+safeFact(file.GetKind())+" "+path+fileExtras(file))
	}
	return lines
}

// fileExtras appends Linux device numbers, the anonymous inode class, and the TUN/TAP interface
// only when the broker reported them; an absent number is never shown as 0:0.
func fileExtras(file *v1.ProcessFile) string {
	var extras string
	if file.DeviceMajor != nil && file.DeviceMinor != nil {
		extras += " dev " + strconv.FormatUint(uint64(file.GetDeviceMajor()), 10) + ":" +
			strconv.FormatUint(uint64(file.GetDeviceMinor()), 10)
	}
	if file.FilesystemDeviceMajor != nil && file.FilesystemDeviceMinor != nil {
		extras += " fs " + strconv.FormatUint(uint64(file.GetFilesystemDeviceMajor()), 10) + ":" +
			strconv.FormatUint(uint64(file.GetFilesystemDeviceMinor()), 10)
	}
	if file.AnonInodeType != nil {
		extras += " anon " + safeFact(file.GetAnonInodeType())
	}
	if file.TunInterface != nil {
		extras += " tun " + safeFact(file.GetTunInterface())
	}
	return extras
}

func accessMode(mode v1.ProcessFileAccessMode) string {
	switch mode {
	case v1.ProcessFileAccessMode_PROCESS_FILE_ACCESS_MODE_READ_ONLY:
		return "r--"
	case v1.ProcessFileAccessMode_PROCESS_FILE_ACCESS_MODE_WRITE_ONLY:
		return "-w-"
	case v1.ProcessFileAccessMode_PROCESS_FILE_ACCESS_MODE_READ_WRITE:
		return "rw-"
	case v1.ProcessFileAccessMode_PROCESS_FILE_ACCESS_MODE_UNSPECIFIED:
		return "???"
	}
	return "???"
}

func connectionLines(connections []*v1.ProcessConnection) []string {
	lines := make([]string, 0, min(len(connections), maxInventoryRows))
	for _, connection := range connections[:min(len(connections), maxInventoryRows)] {
		state := absentFact
		if connection.State != nil {
			state = safeFact(connection.GetState())
		}
		lines = append(lines, "  fd "+strconv.FormatUint(uint64(connection.GetFd()), 10)+" "+
			safeFact(connection.GetProtocol())+"/"+safeFact(connection.GetFamily())+" "+
			socketEndpoint(connection.LocalAddress != nil, connection.GetLocalAddress(), connection.LocalPort != nil,
				connection.GetLocalPort())+" → "+
			socketEndpoint(connection.RemoteAddress != nil, connection.GetRemoteAddress(), connection.RemotePort != nil,
				connection.GetRemotePort())+" "+state)
	}
	return lines
}

func socketEndpoint(hasAddress bool, address string, hasPort bool, port uint32) string {
	host, number := absentFact, absentFact
	if hasAddress {
		host = safeFact(address)
	}
	if hasPort {
		number = strconv.FormatUint(uint64(port), 10)
	}
	return host + ":" + number
}

func threadLines(threads []*v1.ProcessThread) []string {
	lines := make([]string, 0, min(len(threads), maxInventoryRows))
	for _, thread := range threads[:min(len(threads), maxInventoryRows)] {
		name, state := absentFact, absentFact
		if thread.Name != nil {
			name = safeFact(thread.GetName())
		}
		if thread.State != nil {
			state = safeFact(thread.GetState())
		}
		lines = append(lines, "  tid "+strconv.FormatUint(thread.GetThreadId(), 10)+" "+name+" "+state+
			" cpu "+cpuFact(v1.Code_OK, thread.CpuUserNs != nil, thread.GetCpuUserNs())+"/"+
			cpuFact(v1.Code_OK, thread.CpuSystemNs != nil, thread.GetCpuSystemNs())+" prio "+
			priorityFact(thread.CurrentPriority != nil, thread.GetCurrentPriority()))
	}
	return lines
}

func priorityFact(present bool, value int32) string {
	if !present {
		return absentFact
	}
	return strconv.FormatInt(int64(value), 10)
}

func (model *Model) applyInventory(message *inventoryMsg) {
	if !model.valid(message.stamp) || message.stamp != model.inventoryStamp ||
		message.key != model.inventoryKey || message.key != model.table.Selected() {
		return
	}
	model.cancelInventory = nil
	model.inventoryLines, model.inventoryStatus, model.detailOffset = safeLines(
		message.lines,
	), safeFact(
		message.status,
	), 0
}

func (model *Model) clearInventory() {
	if model.cancelInventory != nil {
		model.cancelInventory()
	}
	model.cancelInventory, model.inventoryLines = nil, nil
	model.inventoryKey, model.inventoryStatus, model.inventoryName = "", "", ""
	model.inventoryStamp = messageStamp{}
}

// inventoryBlock renders the selected inventory section below the detail lines.
func (model *Model) inventoryBlock() []string {
	if model.inventoryName == "" {
		return nil
	}
	lines := make([]string, 0, inventoryHeaderLines+len(model.inventoryLines))
	lines = append(lines, model.theme.Heading.Render("Inventory · "+safeFact(model.inventoryName)),
		ui.Description(model.theme, "Result", model.inventoryStatus))
	return append(lines, model.inventoryLines...)
}
