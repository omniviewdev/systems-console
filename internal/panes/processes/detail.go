package processes

import (
	"context"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"

	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	maxDetailLines    = 96
	maxDetailBytes    = 16 << 10
	maxDetailArgs     = 24
	maxArgumentBytes  = 256
	maxCgroupLines    = 4
	maxLimitations    = 8
	argumentNoteLines = 2
)

type detailMsg struct {
	key    string
	status string
	lines  []string
	stamp  messageStamp
}

func (model *Model) requestDetail() tea.Cmd {
	model.clearDetail()
	model.detailsOpen = true
	model.layout()
	row := model.selectedRow()
	if row == nil {
		model.detailStatus = noSelectionText
		return nil
	}
	if !model.continuous || model.loading {
		model.detailStatus = noBaselineText
		return nil
	}
	if !row.Qualified {
		model.detailStatus = "Identity unavailable"
		return nil
	}
	model.detailKey, model.detailStamp = row.Key, model.nextStamp()
	model.detailStatus = "Loading detail…"
	ctx, cancel := context.WithTimeout(model.viewContext, requestTimeout)
	model.cancelDetail = cancel
	return detailCommand(ctx, cancel, model.broker, row.Record, row.Key, model.detailStamp, model.profileDetail)
}

func detailCommand(
	ctx context.Context, cancel context.CancelFunc, broker *client.Client,
	record *v1.Record, key string, stamp messageStamp, lifetimeGranted bool,
) tea.Cmd {
	id, reference := record.GetId(), copyReference(record.GetProcess().GetRef())
	return func() tea.Msg {
		defer cancel()
		message := legacyDetail(ctx, broker, id, reference, key, stamp)
		message.lines = boundDetail(append(message.lines, lifetimeDetail(ctx, broker, reference, lifetimeGranted)...))
		return message
	}
}

func legacyDetail(
	ctx context.Context, broker *client.Client, id string, reference *v1.ProcessRef,
	key string, stamp messageStamp,
) detailMsg {
	batch, err := broker.Call(ctx, &v1.Request{
		Probe: processProbeID, Operation: v1.Operation_GET, Id: id,
		Filter: &v1.Filter{Pid: reference.GetPid()}, Limit: 1,
		Fields: []string{"executable", "arguments", "cgroup", "read_bytes", "write_bytes"},
	})
	if err != nil {
		return detailMsg{stamp: stamp, key: key, status: "Detail unavailable: " + errorText(err)}
	}
	if !matchesDetail(batch, id, reference) {
		return detailMsg{stamp: stamp, key: key, status: "STALE_IDENTITY: mismatched detail discarded"}
	}
	return detailMsg{
		stamp: stamp, key: key, lines: detailPreview(batch.GetRecords()[0].GetProcess(), batch.GetMetadata()),
		status: detailCoverage(batch),
	}
}

func matchesDetail(batch *v1.Batch, id string, reference *v1.ProcessRef) bool {
	if len(batch.GetRecords()) != 1 {
		return false
	}
	record := batch.GetRecords()[0]
	return record.GetId() == id && record.GetProcess() != nil &&
		referenceKey(record.GetProcess().GetRef()) == referenceKey(reference)
}

func detailCoverage(batch *v1.Batch) string {
	if batch.GetMetadata() == nil {
		return "Coverage unknown"
	}
	if batch.GetMetadata().GetPartial() || batch.GetSyncState() == v1.SyncState_PARTIAL {
		return "PARTIAL"
	}
	return "Loaded"
}

func detailPreview(process *v1.Process, metadata *v1.Metadata) []string {
	lines := make([]string, 0, maxDetailLines)
	executable := "—"
	if process.Executable != nil {
		executable = knownText(process.GetExecutable())
	}
	lines = append(lines, "Executable: "+executable)
	lines = append(lines, argumentPreview(process.GetArguments())...)
	lines = append(lines,
		"Cumulative I/O: read="+optionalBytes(process.GetReadBytes(), process.ReadBytes != nil)+
			" write="+optionalBytes(process.GetWriteBytes(), process.WriteBytes != nil),
	)
	lines = append(lines, cgroupPreview(process.GetCgroup())...)
	lines = append(lines, "Source: "+knownText(metadata.GetSource()))
	if metadata.GetObservedUnixNano() != 0 {
		lines = append(
			lines,
			"Observed (host clock): "+time.Unix(0, metadata.GetObservedUnixNano()).Format(time.RFC3339),
		)
	}
	limitations := metadata.GetLimitations()
	for _, limitation := range limitations[:min(len(limitations), maxLimitations)] {
		lines = append(lines, "Limitation: "+safeFact(limitation))
	}
	if len(limitations) > maxLimitations {
		lines = append(lines, "Limitations: +"+strconv.Itoa(len(limitations)-maxLimitations)+" omitted")
	}
	return boundDetail(lines)
}

func argumentPreview(arguments []string) []string {
	if len(arguments) == 0 {
		return []string{"Arguments: —"}
	}
	count := min(len(arguments), maxDetailArgs)
	lines := make([]string, 0, count+argumentNoteLines)
	lines = append(lines, "Arguments:")
	for index, argument := range arguments[:count] {
		truncated := len(argument) > maxArgumentBytes
		argument = argument[:min(len(argument), maxArgumentBytes)]
		line := "  [" + strconv.Itoa(index) + "] " + ui.Safe(argument)
		if truncated {
			line += "…"
		}
		lines = append(lines, line)
	}
	if count < len(arguments) {
		lines = append(lines, "Arguments: +"+strconv.Itoa(len(arguments)-count)+" omitted")
	}
	return lines
}

func cgroupPreview(value string) []string {
	if value == "" {
		return []string{"Cgroup: —"}
	}
	lines := make([]string, 0, maxCgroupLines+1)
	for range maxCgroupLines {
		line, rest, found := strings.Cut(value, "\n")
		lines = append(lines, "Cgroup: "+safeFact(line))
		if !found {
			return lines
		}
		value = rest
	}
	if value != "" {
		lines = append(lines, "Cgroup: more lines omitted")
	}
	return lines
}

func boundDetail(lines []string) []string {
	const truncationReserve = 128
	used := 0
	for index, line := range lines {
		if index >= maxDetailLines-1 || len(line) > maxDetailBytes-truncationReserve-used {
			return append(lines[:index], "Detail preview truncated")
		}
		used += len(line)
	}
	return lines
}

func (model *Model) applyDetail(message *detailMsg) {
	if !model.valid(message.stamp) || message.stamp != model.detailStamp ||
		message.key != model.detailKey || message.key != model.table.Selected() {
		return
	}
	model.cancelDetail = nil
	model.detailLines, model.detailStatus, model.detailOffset = safeLines(message.lines), safeFact(message.status), 0
}

// safeLines escapes every line of remote-derived detail where it enters the model, the one place
// all detail and inventory builders pass through, so a new fact cannot reach the terminal raw.
func safeLines(lines []string) []string {
	safe := make([]string, len(lines))
	for index, line := range lines {
		safe[index] = safeFact(line)
	}
	return safe
}

func (model *Model) clearDetail() {
	if model.cancelDetail != nil {
		model.cancelDetail()
	}
	model.cancelDetail, model.detailLines = nil, nil
	model.clearInventory()
	model.detailKey, model.detailStatus, model.detailStamp, model.detailOffset = "", "", messageStamp{}, 0
}

func copyReference(reference *v1.ProcessRef) *v1.ProcessRef {
	return &v1.ProcessRef{
		HostId: reference.GetHostId(), BootId: reference.GetBootId(), Namespace: reference.GetNamespace(),
		Pid: reference.GetPid(), StartToken: reference.GetStartToken(),
	}
}
