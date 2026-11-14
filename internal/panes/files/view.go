package files

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/ui"
)

// View renders only the current bounded table window and visible preview lines.
// Native names, identity bytes, and file bytes never become terminal controls.
func (model *Model) View() tea.View {
	if model.width == 0 || model.height == 0 {
		return tea.View{}
	}
	if model.width < minimumPaneWidth || model.height < minimumPaneHeight {
		return tea.View{
			Content: ui.Clip("Files needs at least 64 columns × 17 rows. Resize to browse safely.", model.width),
		}
	}
	if model.picker {
		return tea.View{Content: model.rootsView()}
	}
	return tea.View{Content: model.directoryView()}
}

func (model *Model) rootsView() string {
	lines := make([]string, 0, model.height)
	lines = append(lines,
		model.theme.Heading.Render(ui.Clip("Files · explicitly granted roots", model.width)),
		model.statusLine(),
		model.safeLine(model.rootNote()),
		model.safeLine(fmt.Sprintf("Effective page ≤%d names; preview ≤%s. No local-path inference.",
			model.pageLimit, ui.Bytes(uint64(model.readBound)))),
	)
	for line := range strings.SplitSeq(model.table.View(model.theme, &model.roots), "\n") {
		lines = append(lines, line)
	}
	lines = append(lines,
		model.safeLine("↑↓/j/k rows · Enter browse · r discover grants · Esc return to prior target"),
		model.safeLine("No default roots. No symlink traversal, watches, edits, or external tools."),
	)
	return strings.Join(lines[:min(len(lines), model.height)], "\n")
}

func (model *Model) directoryView() string {
	lines := make([]string, 0, model.height)
	title := "Files · native order"
	if model.target != nil {
		title += " · " + contentPolicy(model.target.root)
		if model.target.root.GetNameEncoding() == v1.FilesystemNameEncoding_FILESYSTEM_NAME_ENCODING_WINDOWS_UTF16LE {
			title += " · EXPERIMENTAL Windows"
		}
	}
	lines = append(lines,
		model.theme.Heading.Render(ui.Clip(title, model.width)),
		breadcrumb(model.target, model.width),
		model.statusLine(),
		model.safeLine(model.coverage()),
	)
	filter := "Loaded-row name filter (/): " + ui.Safe(model.filter)
	if model.editingFilter {
		filter += "▏ [Enter accept · Esc restore · Ctrl+u clear]"
	} else {
		filter += " [only loaded names; never global search/sort]"
	}
	lines = append(lines, ui.Clip(filter, model.width))
	for line := range strings.SplitSeq(model.table.View(model.theme, &model.rows), "\n") {
		lines = append(lines, line)
	}
	metadata := model.metadataLines()
	if model.height < expandedPaneHeight {
		metadata = metadata[:min(1, len(metadata))]
	}
	for _, line := range metadata {
		lines = append(lines, model.safeLine(line))
	}
	for _, line := range model.previewLines() {
		lines = append(lines, ui.Clip(line, model.width))
	}
	lines = append(lines,
		model.safeLine("Enter open · Backspace/u parent · o roots · n next page · r restart"),
		model.safeLine("↑↓ rows · [/] history · / loaded filter · x text/hex · <> range · Ctrl+↑↓ preview"),
	)
	return strings.Join(lines[:min(len(lines), model.height)], "\n")
}

func (model *Model) safeLine(value string) string { return ui.Clip(ui.Safe(value), model.width) }

func (model *Model) statusLine() string {
	status := model.status
	if model.loading {
		status = "Loading… " + status
	}
	if model.cleanupErr != nil {
		status = "Iterator cleanup failed: " + describeError(model.cleanupErr)
		return model.theme.Warning.Render(model.safeLine(status))
	}
	return model.theme.Dim.Render(model.safeLine(status))
}

func (model *Model) rootNote() string {
	if model.roots.Len() == 0 {
		return "No native root selected. Browsing requires an explicit broker launch grant."
	}
	root := model.roots.roots[model.table.Index()]
	note := fmt.Sprintf("Content grant: %t · native support: %t", root.GetContentReadAllowed(),
		root.GetContentReadSupported())
	if root.GetNameEncoding() == v1.FilesystemNameEncoding_FILESYSTEM_NAME_ENCODING_WINDOWS_UTF16LE {
		note = "EXPERIMENTAL Windows; native runtime acceptance pending. " + note
	}
	if root.GetContentReadReason() != "" {
		note += ". " + root.GetContentReadReason()
	}
	return note
}

func (model *Model) coverage() string {
	state := "MORE (n)"
	if model.eof {
		state = "iterator EOF; not a snapshot"
	}
	if model.restart {
		state = "RESTART REQUIRED (r)"
	}
	pages := "none"
	if len(model.rows.pages) > 0 {
		pages = strconv.FormatUint(model.rows.pages[0].number, 10) + "–" +
			strconv.FormatUint(model.rows.pages[len(model.rows.pages)-1].number, 10)
	}
	return fmt.Sprintf("Loaded %d/%d shown · pages %s · seen %d · %s", model.rows.Len(),
		model.rows.loaded, pages, model.observed, state)
}

func (model *Model) metadataLines() []string {
	if model.selectedRow() == nil {
		return []string{"Selected metadata: no loaded row selected.", "", ""}
	}
	if model.metadataBusy {
		return []string{"Selected metadata: inspecting exact native name…", "", ""}
	}
	if model.metadataErr != nil {
		return []string{
			"Selected metadata: " + describeError(model.metadataErr),
			"Inspection failed; this is not an empty file or a permission grant.", "",
		}
	}
	if model.metadata == nil {
		return []string{"Selected metadata unavailable; Enter explicitly inspects before opening.", "", ""}
	}
	metadata := model.metadata.GetMetadata()
	first := entryType(model.metadata.GetType()) + " · " + metadataSize(metadata) + " · " + permissions(metadata)
	if metadata != nil && metadata.Uid != nil && metadata.Gid != nil {
		first += fmt.Sprintf(" · uid:gid %d:%d", metadata.GetUid(), metadata.GetGid())
	}
	second := "Opaque native ID " + shortEvidence(metadata.GetIdentity()) + " · weak revision " +
		shortEvidence(metadata.GetRevision()) + " (not a hash, snapshot, or authority)"
	third := "Modified " + timestamp(metadata.GetModified()) + " · status changed " + timestamp(metadata.GetChanged())
	return []string{first, second, third}
}

func timestamp(value *v1.FilesystemTimestamp) string {
	if value == nil {
		return "unavailable"
	}
	return time.Unix(value.GetSeconds(), int64(value.GetNanos())).UTC().Format(time.RFC3339Nano)
}

func breadcrumb(target *location, width int) string {
	if target == nil {
		return "No native directory selected."
	}
	root := ui.Clip("root:"+ui.Safe(target.root.GetReference().GetId()), width)
	if len(target.components) == 0 {
		return root + " (grant root)"
	}
	const separator = " › "
	remaining := max(0, width-ansi.StringWidth(root)-ansi.StringWidth(separator))
	parts := make([]string, 0, len(target.components))
	for index := range slices.Backward(target.components) {
		if remaining <= 0 {
			break
		}
		label := ui.Clip(ui.Safe(target.components[index].display), remaining)
		parts = append(parts, label)
		remaining -= ansi.StringWidth(label) + ansi.StringWidth(separator)
		if index > 0 && remaining <= 1 {
			parts = append(parts, "…")
			break
		}
	}
	slices.Reverse(parts)
	return ui.Clip(root+separator+strings.Join(parts, separator), width)
}
