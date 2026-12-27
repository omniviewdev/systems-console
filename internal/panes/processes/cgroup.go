package processes

import (
	"strconv"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	maxCgroupBytes  = 1024
	cgroupV2Prefix  = "0::"
	filterIgnored   = "Not supported by this broker: it ignored the control group filter · o changes or clears it"
	cgroupHint      = "group such as lxc/201 or qemu.slice/300.scope · empty clears · Enter applies · Esc cancels"
	noCPUValueShort = " without CPU"
)

// cgroupFilter selects processes by Linux cgroup v2 group. The broker filters; the console also checks
// every record, because a broker built before the selector ignores it and returns every process.
type cgroupFilter struct {
	subtree string
	draft   string
	editing bool
	ignored bool
}

// validSubtree mirrors the broker's rule: "." or a clean relative path, refused before any request.
func validSubtree(subtree string) bool {
	if subtree == "." {
		return true
	}
	if subtree == "" || len(subtree) > maxCgroupBytes || !utf8.ValidString(subtree) ||
		strings.HasPrefix(subtree, "/") {
		return false
	}
	for component := range strings.SplitSeq(subtree, "/") {
		if component == "" || component == "." || component == ".." ||
			strings.ContainsFunc(component, func(character rune) bool { return character < ' ' || character == 0x7f }) {
			return false
		}
	}
	return true
}

// inSubtree reports whether the cgroup v2 line of a process's cgroup file is the group or one below it,
// on whole path components, as the broker decides membership. Cgroup v1 lines never match.
func inSubtree(cgroup, subtree string) bool {
	for line := range strings.SplitSeq(cgroup, "\n") {
		path, found := strings.CutPrefix(line, cgroupV2Prefix)
		if !found {
			continue
		}
		if subtree == "." {
			return strings.HasPrefix(path, "/")
		}
		rest, found := strings.CutPrefix(path, "/"+subtree)
		return found && (rest == "" || rest[0] == '/')
	}
	return false
}

// filterIgnoredBy reports a record outside the requested subtree: the broker did not apply the filter.
func (filter *cgroupFilter) filterIgnoredBy(batch *v1.Batch) bool {
	if filter.subtree == "" || batch.GetKind() == v1.EventKind_DELETE {
		return false
	}
	for _, record := range batch.GetRecords() {
		if process := record.GetProcess(); process != nil && !inSubtree(process.GetCgroup(), filter.subtree) {
			return true
		}
	}
	return false
}

func (model *Model) startCgroupEdit() {
	model.cgroup.editing, model.cgroup.draft = true, model.cgroup.subtree
	model.notice = ""
}

// cgroupKey edits the filter text; Enter applies a valid group or clears an empty one and restarts the watch.
func (model *Model) cgroupKey(message tea.KeyPressMsg) tea.Cmd {
	switch message.String() {
	case keyEscape:
		model.cgroup.editing = false
	case keyEnter:
		draft := strings.TrimSpace(model.cgroup.draft)
		if draft != "" && !validSubtree(draft) {
			model.notice = "Control group must be a relative path such as lxc/201, or ."
			return nil
		}
		model.cgroup.editing = false
		model.cgroup.subtree, model.cgroup.ignored = draft, false
		model.resetData()
		return model.refresh()
	case "backspace", "ctrl+h":
		if model.cgroup.draft != "" {
			_, size := utf8.DecodeLastRuneInString(model.cgroup.draft)
			model.cgroup.draft = model.cgroup.draft[:len(model.cgroup.draft)-size]
		}
	case "ctrl+u":
		model.cgroup.draft = ""
	default:
		if text := message.Key().Text; text != "" && len(model.cgroup.draft)+len(text) <= maxCgroupBytes {
			model.cgroup.draft += text
		}
	}
	model.notice = ""
	return nil
}

func (model *Model) cgroupPrompt() string {
	hint := model.theme.Dim.Render(cgroupHint)
	if model.notice != "" {
		hint = model.theme.Warning.Render(ui.Safe(model.notice))
	}
	return model.theme.Accent.Render("cgroup › "+ui.Safe(model.cgroup.draft)+"▏") + " " + hint
}

// cgroupBadge names the active filter in the summary line.
func (model *Model) cgroupBadge() string {
	if model.cgroup.subtree == "" {
		return ""
	}
	return " · cgroup " + ui.Safe(model.cgroup.subtree)
}

// missingCPU counts loaded processes without a CPU value: first samples of their lifetime or reset counters.
func missingCPU(records []*v1.Record) int {
	count := 0
	for _, record := range records {
		if process := record.GetProcess(); process != nil && process.CpuCores == nil {
			count++
		}
	}
	return count
}

func (model *Model) missingCPUText() string {
	if model.cpuMissing == 0 {
		return ""
	}
	return " · " + strconv.Itoa(model.cpuMissing) + noCPUValueShort
}

// cpuValueText explains an absent CPU value instead of showing a zero.
func cpuValueText(process *v1.Process) string {
	if _, known := processCPUCores(process); known {
		return cpuText(process)
	}
	return "— no value yet: the broker measures against an earlier sample of this lifetime, " +
		"250 ms to 30 s old; a first sample or a reset counter has none"
}
