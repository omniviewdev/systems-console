package processes

import (
	"strconv"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/ui"
)

func TestProcessDescriptionFieldsPreserveUnknownAndZero(t *testing.T) {
	t.Parallel()
	for _, noColor := range []bool{false, true} {
		for _, known := range []bool{false, true} {
			t.Run("colorless="+strconv.FormatBool(noColor)+"/known="+strconv.FormatBool(known), func(t *testing.T) {
				t.Parallel()
				model := resourceVisualFixture()
				model.theme = ui.NewTheme(true, noColor)
				process := resourceVisualProcess(42, 0)
				process.Threads = nil
				threads, lifetime := "—", "unverified"
				if known {
					process.Threads = new(uint32(0))
					threads, lifetime = "0", "verified"
				} else {
					process.Ref.BootId = ""
				}
				model.installForest([]*v1.Record{resourceVisualRecord(process)})
				assertProcessDescriptionFields(t, strings.Join(model.detailView(), "\n"), map[string]string{
					"PID":      strconv.FormatUint(uint64(process.GetRef().GetPid()), 10),
					"Threads":  threads,
					"Lifetime": lifetime,
				})
			})
		}
	}
}

func TestProcessPresentationEscapesRemoteControlsBeforeStyling(t *testing.T) {
	t.Parallel()
	const remote = "native\x1b]52;c;not-a-clipboard\a\x1b[123m\t\r\n界"
	for _, noColor := range []bool{false, true} {
		t.Run("colorless="+strconv.FormatBool(noColor), func(t *testing.T) {
			t.Parallel()
			model := resourceVisualFixture()
			model.theme = ui.NewTheme(true, noColor)
			process := resourceVisualProcess(42, 0)
			process.Name, process.State = remote, remote
			process.UserId, process.GroupId = remote, remote
			process.Ref.HostId, process.Ref.BootId, process.Ref.Namespace = remote, remote, remote
			process.Executable, process.Arguments, process.Cgroup = new(remote), []string{remote}, remote
			model.metadata.Source, model.metadata.Limitations = remote, []string{remote}
			model.installForest([]*v1.Record{resourceVisualRecord(process)})
			model.detailsOpen, model.detailStatus = true, remote
			model.detailLines = detailPreview(process, model.metadata)
			for _, diagnostics := range []bool{false, true} {
				model.diagnostics = diagnostics
				model.Resize(120, 40)
				assertProcessRemoteTextSafe(t, strings.Join(model.inspectorLines(), "\n"), remote)
				assertProcessPaneBounds(t, model.View().Content, [2]int{120, 40})
			}
			model.actionStatus = remote
			assertProcessRemoteTextSafe(t, model.searchLine(), remote)
			model.actionStatus, model.notice = "", remote
			assertProcessRemoteTextSafe(t, model.searchLine(), remote)
			model.notice, model.watchStatus = "", remote
			assertProcessRemoteTextSafe(t, model.searchLine(), remote)
		})
	}
}

func TestProcessExplicitDetailPreviewBoundsAndEscapesNativeText(t *testing.T) {
	t.Parallel()
	const remote = "界\x1b]52;c;not-a-clipboard\a\x1b[123m\t\r"
	arguments := make([]string, maxDetailArgs+1)
	for index := range arguments {
		arguments[index] = strings.Repeat(remote, maxArgumentBytes)
	}
	process := resourceVisualProcess(42, 0)
	process.Executable = new(strings.Repeat(remote, maxFactBytes))
	process.Arguments = arguments
	process.Cgroup = strings.Repeat(remote+"\n", maxCgroupLines+1)
	metadata := &v1.Metadata{
		Source: strings.Repeat(remote, maxFactBytes),
		Limitations: []string{
			strings.Repeat(remote, maxFactBytes),
		},
	}
	lines := detailPreview(process, metadata)
	if len(lines) > maxDetailLines {
		t.Fatalf("detail preview emitted %d rows, limit %d", len(lines), maxDetailLines)
	}
	used := 0
	for _, line := range lines {
		used += len(line)
		if !utf8.ValidString(line) || strings.ContainsAny(line, "\n\r\t\a\x1b") {
			t.Fatalf("native detail emitted invalid or active terminal text: %q", line)
		}
	}
	if used > maxDetailBytes {
		t.Fatalf("detail preview emitted %d bytes, limit %d", used, maxDetailBytes)
	}
	assertProcessRemoteTextSafe(t, strings.Join(lines, "\n"), remote)
}

func TestProcessPresentationBoundsWithWideNativeFields(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{80, 24}, {120, 40}, {60, 14}, {44, 10}, {24, 6}, {12, 3}, {2, 2}, {1, 1}} {
		for _, noColor := range []bool{false, true} {
			for _, diagnostics := range []bool{false, true} {
				name := strconv.Itoa(
					size[0],
				) + "x" + strconv.Itoa(
					size[1],
				) + "/colorless=" + strconv.FormatBool(
					noColor,
				) + "/diagnostics=" + strconv.FormatBool(
					diagnostics,
				)
				t.Run(name, func(t *testing.T) {
					t.Parallel()
					assertProcessWideNativePresentation(t, size, noColor, diagnostics)
				})
			}
		}
	}
}

func assertProcessWideNativePresentation(t *testing.T, size [2]int, noColor, diagnostics bool) {
	t.Helper()
	model := resourceVisualFixture()
	model.theme = ui.NewTheme(false, noColor)
	process := resourceVisualProcess(42, 0)
	process.Name, process.State = strings.Repeat("界", 100), strings.Repeat("界", 100)
	process.Threads = nil
	model.installForest([]*v1.Record{resourceVisualRecord(process)})
	model.detailsOpen, model.diagnostics = true, diagnostics
	model.detailLines = detailPreview(process, model.metadata)
	model.Resize(size[0], size[1])
	assertProcessPaneBounds(t, model.View().Content, size)
	if !diagnostics && model.detailHeight >= 4 && model.detailWidth >= minInspector {
		assertProcessDescriptionFields(t, strings.Join(model.detailView(), "\n"), map[string]string{
			"PID":      strconv.FormatUint(uint64(process.GetRef().GetPid()), 10),
			"Threads":  "—",
			"Lifetime": "verified",
		})
	}
	for _, line := range model.detailView() {
		if ansi.StringWidth(line) > max(0, model.detailWidth-panelBorderCells) {
			t.Fatalf("inspector row exceeded %d cells: %q", model.detailWidth-panelBorderCells, line)
		}
	}
}

func assertProcessDescriptionFields(t *testing.T, content string, fields map[string]string) {
	t.Helper()
	lines := strings.Split(ansi.Strip(content), "\n")
	valueColumn := -1
	for label, value := range fields {
		found := false
		for _, line := range lines {
			prefix, rest, separated := strings.Cut(line, " ")
			if !separated || prefix != label {
				continue
			}
			rest = strings.TrimLeft(rest, " ")
			words := strings.Fields(rest)
			if len(words) == 0 || words[0] != value {
				t.Fatalf("field %q lost native value %q: %q", label, value, line)
			}
			column := ansi.StringWidth(line) - ansi.StringWidth(rest)
			if valueColumn >= 0 && column != valueColumn {
				t.Fatalf("field %q starts at cell %d, other fields start at %d", label, column, valueColumn)
			}
			valueColumn, found = column, true
			break
		}
		if !found {
			t.Fatalf("inspector omitted field %q", label)
		}
	}
}

func assertProcessRemoteTextSafe(t *testing.T, content, remote string) {
	t.Helper()
	if strings.Contains(content, "\x1b]52;") || strings.Contains(content, "\x1b[123m") {
		t.Fatalf("remote text injected a terminal command: %q", content)
	}
	plain := ansi.Strip(content)
	for _, character := range plain {
		if unicode.IsControl(character) && character != '\n' {
			t.Fatalf("remote text emitted active control %U", character)
		}
	}
	if strings.Contains(remote, "\x1b") && !strings.Contains(plain, "\\x1b") {
		t.Fatal("remote terminal command disappeared instead of becoming visible escaped text")
	}
}
