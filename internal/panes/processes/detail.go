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
	maxDetailLines    = 48
	maxDetailBytes    = 16 << 10
	maxDetailArgs     = 24
	maxArgumentBytes  = 256
	maxCgroupLines    = 4
	maxLimitations    = 8
	basicDetailLines  = 5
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
		model.detailStatus = "No selected process lifetime"
		return nil
	}
	if !model.continuous || model.loading {
		model.detailStatus = "Detail disabled: no current baseline; press r to resync"
		return nil
	}
	if !row.Qualified {
		model.detailStatus = "Detail disabled: incomplete native lifetime identity"
		return nil
	}
	model.detailKey, model.detailStamp = row.Key, model.nextStamp()
	model.detailStatus = "Loading explicit executable / arguments / cgroup / I/O detail…"
	ctx, cancel := context.WithTimeout(model.viewContext, requestTimeout)
	model.cancelDetail = cancel
	return detailCommand(ctx, cancel, model.broker, row.Record, row.Key, model.detailStamp)
}

func detailCommand(
	ctx context.Context, cancel context.CancelFunc, broker *client.Client,
	record *v1.Record, key string, stamp messageStamp,
) tea.Cmd {
	id, reference := record.GetId(), copyReference(record.GetProcess().GetRef())
	return func() tea.Msg {
		defer cancel()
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
		return "Detail returned without coverage metadata; field availability unknown"
	}
	if batch.GetMetadata().GetPartial() || batch.GetSyncState() == v1.SyncState_PARTIAL {
		return "PARTIAL detail; missing fields are unavailable, not measured zeroes"
	}
	return "Explicit detail received; bounded preview, never environment collection"
}

func detailPreview(process *v1.Process, metadata *v1.Metadata) []string {
	lines := make([]string, 0, maxDetailLines)
	executable := "unavailable or not returned"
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
		lines = append(lines, "Further native limitations omitted at the eight-message preview bound")
	}
	return boundDetail(lines)
}

func argumentPreview(arguments []string) []string {
	if len(arguments) == 0 {
		return []string{"Arguments: none returned (empty or unavailable)"}
	}
	count := min(len(arguments), maxDetailArgs)
	lines := make([]string, 0, count+argumentNoteLines)
	lines = append(lines, "Arguments (terminal-safe preview; never executed):")
	for index, argument := range arguments[:count] {
		truncated := len(argument) > maxArgumentBytes
		argument = argument[:min(len(argument), maxArgumentBytes)]
		line := "  [" + strconv.Itoa(index) + "] " + ui.Safe(argument)
		if truncated {
			line += "… [256-byte argument preview bound]"
		}
		lines = append(lines, line)
	}
	if count < len(arguments) {
		lines = append(lines, "Further arguments omitted at the 24-argument preview bound")
	}
	return lines
}

func cgroupPreview(value string) []string {
	if value == "" {
		return []string{"Cgroup: none returned (empty or unavailable)"}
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
		lines = append(lines, "Further cgroup lines omitted at the four-line preview bound")
	}
	return lines
}

func boundDetail(lines []string) []string {
	const truncationReserve = 128
	used := 0
	for index, line := range lines {
		if index >= maxDetailLines-1 || len(line) > maxDetailBytes-truncationReserve-used {
			return append(lines[:index], "[Detail truncated at the 16 KiB / 48-line preview bound]")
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
	model.detailLines, model.detailStatus, model.detailOffset = message.lines, message.status, 0
}

func (model *Model) clearDetail() {
	if model.cancelDetail != nil {
		model.cancelDetail()
	}
	model.cancelDetail, model.detailLines = nil, nil
	model.detailKey, model.detailStatus, model.detailStamp, model.detailOffset = "", "", messageStamp{}, 0
}

func copyReference(reference *v1.ProcessRef) *v1.ProcessRef {
	return &v1.ProcessRef{
		HostId: reference.GetHostId(), BootId: reference.GetBootId(), Namespace: reference.GetNamespace(),
		Pid: reference.GetPid(), StartToken: reference.GetStartToken(),
	}
}
