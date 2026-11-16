package files

import (
	"bytes"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	endOfDataLabel         = "EOF"
	inspectorLabelWidth    = 10
	inspectorLabelPadding  = "            "
	inspectorMetadataLines = 5
	inspectorUnknown       = "—"
)

// View renders only the current table window and visible preview lines.
// Native names and file bytes never become terminal controls.
func (model *Model) View() tea.View {
	if model.width == 0 || model.height == 0 {
		return tea.View{}
	}
	if model.width < minimumPaneWidth || model.height < minimumPaneHeight {
		return tea.View{Content: ui.Frame(model.theme, "Files", "Resize to browse", model.width, model.height)}
	}
	if model.picker {
		return tea.View{Content: model.rootsView()}
	}
	return tea.View{Content: model.directoryView()}
}

func (model *Model) rootsView() string {
	layout := model.dimensions()
	content := model.table.View(model.theme, &model.roots)
	if model.roots.Len() == 0 {
		content = "No roots granted"
		switch {
		case model.loading:
			content = "Loading roots…"
		case model.restart:
			content = "Discovery failed"
		case model.api == nil:
			content = "Connect to browse"
		}
	}
	return strings.Join([]string{
		model.headerLine("Locations", strconv.Itoa(model.roots.Len())+" roots"),
		model.panesView(layout, "Roots", content, model.rootDetails(layout)),
		model.footerLine(),
	}, "\n")
}

func (model *Model) directoryView() string {
	layout := model.dimensions()
	state := model.coverage()
	stateWidth := ansi.StringWidth(ui.Clip(state, model.width/toolbarStateWidthDivisor))
	pathWidth := max(0, model.width-stateWidth-toolbarSectionGap)
	content := model.table.View(model.theme, &model.rows)
	if model.rows.Len() == 0 {
		content = "No entries loaded"
		switch {
		case model.live && model.liveStopped:
			content = "Live stopped · W restart / S Native"
		case model.live && model.liveEpoch == 0:
			content = "SYNCING · bounded directory names…"
		case model.loading:
			content = "Loading directory…"
			if !model.nativeOrder {
				content = "Indexing directory names… · S for Native"
			}
		case model.restart:
			content = "Directory unavailable"
			if !model.nativeOrder {
				content = "Name index unavailable · S for Native"
			}
		case model.filter != "":
			content = "No loaded matches"
		case model.target == nil:
			content = "Choose a root"
		case model.eof:
			content = "Empty directory"
		}
	}
	return strings.Join([]string{
		model.headerLine(model.breadcrumb(pathWidth), state),
		model.panesView(layout, "Directory", content, model.selectionDetails(layout)),
		model.footerLine(),
	}, "\n")
}

func (model *Model) panesView(layout paneLayout, title, listing, details string) string {
	list := ui.Frame(model.theme, title, listing, layout.listWidth, layout.listHeight)
	if layout.detailWidth == 0 {
		return list
	}
	detailTitle := "Selection"
	if model.showDetails {
		detailTitle = "Details"
	} else if !model.picker && (model.preview != nil || model.previewBusy || model.previewErr != nil) {
		detailTitle = "Preview"
	}
	detail := ui.Frame(model.theme, detailTitle, details, layout.detailWidth, layout.detailHeight)
	if layout.detailWidth == model.width {
		return lipgloss.JoinVertical(lipgloss.Left, list, detail)
	}
	if layout.navigator == 0 {
		return lipgloss.JoinHorizontal(lipgloss.Top, list, " ", detail)
	}
	navigator := ui.Frame(model.theme, "Locations", model.navigatorLines(layout),
		layout.navigator, layout.bodyHeight)
	return lipgloss.JoinHorizontal(lipgloss.Top, navigator, " ", list, " ", detail)
}

func (model *Model) headerLine(label, state string) string {
	state = ui.Clip(ui.Safe(state), model.width/toolbarStateWidthDivisor)
	remaining := max(0, model.width-ansi.StringWidth(state)-toolbarSectionGap)
	label = ui.Clip(label, remaining)
	gap := max(0, model.width-ansi.StringWidth(label)-ansi.StringWidth(state))
	return model.theme.Heading.Render(label) + strings.Repeat(" ", gap) + model.theme.Dim.Render(state)
}

func (model *Model) footerLine() string {
	rows := model.currentRows()
	selected := 0
	if rows.Len() > 0 {
		selected = model.table.Index() + 1
	}
	status := fmt.Sprintf("%d/%d", selected, rows.Len())
	if model.live {
		status += fmt.Sprintf(" · +%d ~%d −%d · Enter inspect", model.liveAdded, model.liveUpdated, model.liveRemoved)
	}
	if model.preview != nil && !model.picker {
		result := model.preview.Result()
		status += fmt.Sprintf(" · @%d · %s", result.GetOffset(), ui.Bytes(uint64(len(result.GetData()))))
	}
	if model.status != "" {
		status = model.status
	}
	if model.loading {
		status = "Loading…"
		if !model.picker && !model.nativeOrder && model.pageNumber == 0 {
			status = "INDEXING · S Native"
		}
	}
	if model.editingFilter {
		status = "/ " + model.filter + "▏ · loaded names"
	}
	style := model.theme.Dim
	if model.cleanupErr != nil {
		status = "Cleanup failed · " + describeError(model.cleanupErr)
		style = model.theme.Warning
	} else if model.restart {
		style = model.theme.Warning
	}
	line := ui.Clip(ui.Safe(status), model.width)
	return style.Render(line) + strings.Repeat(" ", max(0, model.width-ansi.StringWidth(line)))
}

func (model *Model) coverage() string {
	if model.live {
		return model.reconciliationStatus() + " · " + strconv.Itoa(model.rows.loaded) + " names"
	}
	if model.cachedDirectory {
		return model.observationCoverage(
			model.orderName() + " · CACHED · STALE · " + strconv.Itoa(model.rows.loaded) + " names",
		)
	}
	if model.loading && !model.nativeOrder && model.pageNumber == 0 {
		return model.observationCoverage("Name · INDEXING · S Native")
	}
	count := strconv.Itoa(model.rows.loaded) + " loaded"
	if model.filter != "" {
		count = fmt.Sprintf("%d/%d loaded", model.rows.Len(), model.rows.loaded)
	}
	state := "MORE"
	if model.eof {
		state = endOfDataLabel
	}
	if model.rows.evicted {
		state = "GAP · " + state
	}
	if model.restart {
		state = "STALE"
	}
	if !model.nativeOrder {
		count += " / " + strconv.Itoa(model.indexTotal) + " indexed"
	}
	return model.observationCoverage(model.orderName() + " · " + count + " · " + state)
}

func (model *Model) rootDetails(layout paneLayout) string {
	if model.roots.Len() == 0 || layout.detailWidth <= paneBorderLines || layout.detailHeight <= paneBorderLines {
		return ""
	}
	index := model.table.Index()
	root := model.roots.roots[index]
	lines := []string{
		model.detailHeading(rootLabel(root, index)),
		model.detailField("Access", "read-only"),
		model.detailField("Preview", contentPolicy(root)),
		model.detailField("Observe", observationPolicy(root)),
	}
	if (!root.GetContentReadAllowed() || !root.GetContentReadSupported()) && root.GetContentReadReason() != "" {
		lines = append(lines, model.detailWarning("Reason", root.GetContentReadReason()))
	}
	if model.showDetails {
		lines = model.detailSection(lines, "Root evidence")
		lines = append(lines,
			model.detailField("Backend", root.GetSource()),
			model.detailField("ID", root.GetReference().GetId()),
			model.detailField("Generation", root.GetReference().GetGeneration()),
			model.detailField("Encoding", root.GetNameEncoding().String()),
			model.detailField("Page limit", strconv.FormatUint(uint64(model.pageLimit), 10)),
			model.detailField("Read limit", ui.Bytes(uint64(model.readBound))),
		)
	}
	height := max(0, layout.detailHeight-paneBorderLines)
	return model.detailLines(lines[:min(len(lines), height)], max(0, layout.detailWidth-paneBorderLines))
}

func (model *Model) selectionDetails(layout paneLayout) string {
	width, height := max(0, layout.detailWidth-paneBorderLines), max(0, layout.detailHeight-paneBorderLines)
	if width == 0 || height == 0 {
		return ""
	}
	lines := model.metadataLines()
	switch {
	case model.showDetails:
		lines = model.inspectionLines(lines)
	case model.preview != nil || model.previewBusy || model.previewErr != nil:
		lines = model.previewDetailLines(lines, width, height)
	default:
		lines = model.contentDetailLines(lines, height)
	}
	return model.detailLines(lines[:min(len(lines), height)], width)
}

func (model *Model) inspectionLines(lines []string) []string {
	if model.preview != nil {
		lines = model.readEvidenceLines(lines)
	}
	if model.metadata != nil {
		lines = model.metadataEvidenceLines(lines, model.metadata.GetMetadata())
	}
	lines = model.detailSection(lines, "Directory evidence")
	if model.target != nil {
		lines = append(lines,
			model.detailField("Root ID", model.target.root.GetReference().GetId()),
			model.detailField("Generation", model.target.root.GetReference().GetGeneration()),
		)
	}
	switch {
	case model.live:
		lines = append(
			lines,
			model.detailField(
				"Listing",
				fmt.Sprintf("Live epoch %d · %s", model.liveEpoch, model.reconciliationCounts()),
			),
			model.detailField("Scope", "Names/types · Enter inspects"),
		)
	case model.cachedDirectory:
		lines = append(lines, model.detailField("Listing", "Cached "+model.orderName()+" names · r refresh"))
	default:
		lines = append(
			lines,
			model.detailField("Listing", fmt.Sprintf("Page %d · seen %d", model.pageNumber, model.observed)),
		)
	}
	if state := model.observationStatus(); state != "" {
		var line string
		if model.knownChanged || model.observationStopped {
			line = model.detailWarning("Observe", state)
		} else {
			line = model.detailField("Observe", state)
		}
		lines = append(lines, line)
	}
	if !model.live && !model.cachedDirectory && !model.nativeOrder {
		charged := unknownValue
		if indexBytes := model.indexBytes; indexBytes >= 0 {
			charged = ui.Bytes(uint64(indexBytes))
		}
		lines = append(lines, model.detailField("Name index",
			fmt.Sprintf("%d observations · %s charged", model.indexTotal, charged)))
	}
	return lines
}

func (model *Model) metadataEvidenceLines(lines []string, metadata *v1.FilesystemMetadata) []string {
	lines = model.detailSection(lines, "Native evidence")
	return append(lines,
		model.detailField("Native ID", shortEvidence(metadata.GetIdentity())),
		model.detailField("Weak rev", shortEvidence(metadata.GetRevision())),
		model.detailField("Changed", timestamp(metadata.GetChanged())),
		model.detailField("Created", timestamp(metadata.GetCreated())),
	)
}

func (model *Model) readEvidenceLines(lines []string) []string {
	result := model.preview.Result()
	changed := result.GetSourceChanged() ||
		!bytes.Equal(result.GetBefore().GetRevision(), result.GetAfter().GetRevision()) ||
		!bytes.Equal(result.GetBefore().GetIdentity(), result.GetAfter().GetIdentity())
	var source string
	if changed {
		source = model.detailWarning("Source", "CHANGED")
	} else {
		source = model.detailField("Source", "no change detected")
	}
	coverage := "full range"
	if len(result.GetData()) < int(result.GetRequestedLength()) {
		coverage = "PARTIAL"
	}
	lines = model.detailSection(lines, "Read evidence")
	return append(lines,
		source,
		model.detailField("Coverage", coverage),
		model.detailField("Snapshot", "not immutable"),
		model.detailField("Before rev", shortEvidence(result.GetBefore().GetRevision())),
		model.detailField("After rev", shortEvidence(result.GetAfter().GetRevision())),
	)
}

func (model *Model) previewDetailLines(lines []string, width, height int) []string {
	previewHeight := model.previewViewportHeight(height)
	separation := 0
	if height >= expandedSelectionHeight {
		separation = 1
	}
	summaryHeight := max(0, height-previewHeight-separation)
	lines = lines[:min(len(lines), summaryHeight)]
	if separation != 0 {
		lines = append(lines, "")
	}
	switch {
	case previewHeight == 0:
		return lines
	case model.previewBusy:
		return append(lines, model.detailField("Content", "Reading…"))
	case model.previewErr != nil:
		return append(lines, model.detailWarning("Content", describeError(model.previewErr)))
	}
	preview := model.previewLines(width, previewHeight)
	headers := min(len(preview), previewHeaderHeight(previewHeight))
	for index := range headers {
		label := "Content"
		if index != 0 {
			label = "Range"
		}
		var line string
		if strings.Contains(preview[index], "STALE") || strings.Contains(preview[index], "CHANGED") {
			line = model.detailWarning(label, preview[index])
		} else {
			line = model.detailField(label, preview[index])
		}
		lines = append(lines, line)
	}
	return append(lines, preview[headers:]...)
}

func (model *Model) previewViewportHeight(height int) int {
	if height < expandedSelectionHeight {
		return max(0, height-1)
	}
	summaryHeight := min(model.metadataSummaryHeight(), max(1, height-minimumExpandedPreviewHeight-1))
	return max(0, height-summaryHeight-1)
}

func (model *Model) contentDetailLines(lines []string, height int) []string {
	row := model.selectedRow()
	if row == nil || row.kind != v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_REGULAR_FILE {
		return lines
	}
	if height <= len(lines)+1 {
		lines = lines[:max(0, height-1)]
	} else {
		lines = append(lines, "")
	}
	return append(lines, model.detailField("Content", model.contentReadState()))
}

func (model *Model) contentReadState() string {
	if model.readBound == 0 || model.target != nil && !model.target.root.GetContentReadAllowed() {
		return "Read disabled"
	}
	if model.target != nil && !model.target.root.GetContentReadSupported() {
		return "Read unsupported"
	}
	return "Content not opened"
}

func (model *Model) detailLines(lines []string, width int) string {
	// Each remote value is escaped before styling; preserve the local ANSI here.
	for index := range lines {
		lines[index] = ui.Clip(lines[index], width)
	}
	return strings.Join(lines, "\n")
}

func (model *Model) detailHeading(value string) string {
	return model.theme.Heading.Render(ui.Safe(value))
}

func (model *Model) detailLabel(label string) string {
	padding := min(inspectorLabelWidth, ansi.StringWidth(label))
	return model.theme.Dim.Render(label + inspectorLabelPadding[padding:])
}

func (model *Model) detailField(label, value string) string {
	return model.detailLabel(label) + model.theme.Text.Render(ui.Safe(value))
}

func (model *Model) detailWarning(label, value string) string {
	return model.detailLabel(label) + model.theme.Warning.Render(ui.Safe(value))
}

func (model *Model) detailSection(lines []string, title string) []string {
	if len(lines) != 0 {
		lines = append(lines, "")
	}
	return append(lines, model.theme.Accent.Render(ui.Safe(title)))
}

func (model *Model) metadataLines() []string {
	row := model.selectedRow()
	if row == nil {
		return []string{model.detailHeading("No item selected")}
	}
	title := model.detailHeading(row.display)
	if model.selectionStale {
		title = model.theme.Warning.Render("STALE") + " " + title
	}
	lines := make([]string, 0, model.metadataSummaryHeight())
	lines = append(lines, title)
	if state := model.metadataStateLine(); state != "" {
		lines = append(lines, state)
	}
	kind, size := row.kind, inspectorUnknown
	var metadata *v1.FilesystemMetadata
	if row.hasSize {
		size = ui.Bytes(row.size)
	}
	if model.metadata != nil && !model.metadataBusy && model.metadataErr == nil {
		metadata = model.metadata.GetMetadata()
		kind, size = model.metadata.GetType(), metadataSize(metadata)
	}
	mode := inspectorUnknown
	if metadata != nil && metadata.UnixMode != nil {
		mode = permissions(metadata)
	}
	lines = append(lines,
		model.detailField("Kind", entryType(kind)),
		model.detailField("Size", size),
		model.detailField("Mode", mode),
		model.detailField("Modified", timestamp(metadata.GetModified())),
	)
	if metadata != nil && (metadata.Uid != nil || metadata.Gid != nil) {
		uid, gid := inspectorUnknown, inspectorUnknown
		if metadata.Uid != nil {
			uid = strconv.FormatUint(uint64(metadata.GetUid()), 10)
		}
		if metadata.Gid != nil {
			gid = strconv.FormatUint(uint64(metadata.GetGid()), 10)
		}
		lines = append(lines, model.detailField("Owner", uid+":"+gid))
	}
	if metadata != nil && metadata.Links != nil {
		lines = append(lines, model.detailField("Links", strconv.FormatUint(metadata.GetLinks(), 10)))
	}
	return lines
}

func (model *Model) metadataStateLine() string {
	switch {
	case model.metadataBusy:
		return model.detailField("Metadata", "Inspecting…")
	case model.metadataErr != nil:
		return model.detailWarning("Metadata", describeError(model.metadataErr))
	case model.metadata != nil:
		return ""
	case model.selectionStale:
		return model.detailWarning("Metadata", model.staleSelectionLabel())
	case model.live:
		return model.detailField("Metadata", "— · Enter inspects")
	default:
		return model.detailField("Metadata", inspectorUnknown)
	}
}

func (model *Model) metadataSummaryHeight() int {
	if model.selectedRow() == nil {
		return 1
	}
	height := inspectorMetadataLines
	if model.metadata == nil || model.metadataBusy || model.metadataErr != nil {
		return height + 1
	}
	metadata := model.metadata.GetMetadata()
	if metadata != nil && (metadata.Uid != nil || metadata.Gid != nil) {
		height++
	}
	if metadata != nil && metadata.Links != nil {
		height++
	}
	return height
}

func timestamp(value *v1.FilesystemTimestamp) string {
	if value == nil {
		return inspectorUnknown
	}
	return time.Unix(value.GetSeconds(), int64(value.GetNanos())).UTC().Format("2006-01-02 15:04Z")
}

func (model *Model) rootIndex(root *v1.FilesystemRoot) int {
	for index, candidate := range model.roots.roots {
		if candidate.GetReference().GetId() == root.GetReference().GetId() &&
			candidate.GetReference().GetGeneration() == root.GetReference().GetGeneration() {
			return index
		}
	}
	return -1
}

func (model *Model) breadcrumb(width int) string {
	if model.target == nil {
		return "Locations"
	}
	root := rootLabel(model.target.root, model.rootIndex(model.target.root))
	if len(model.target.components) == 0 {
		return root + " /"
	}
	const separator = " / "
	remaining := max(0, width-ansi.StringWidth(root)-ansi.StringWidth(separator))
	parts := make([]string, 0, len(model.target.components))
	for index := range slices.Backward(model.target.components) {
		if remaining <= 0 {
			break
		}
		label := ui.Clip(ui.Safe(model.target.components[index].display), remaining)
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

func (model *Model) navigatorLines(layout paneLayout) string {
	height := max(0, layout.bodyHeight-paneBorderLines)
	selected := -1
	if model.target != nil {
		selected = model.rootIndex(model.target.root)
	}
	start := max(0, selected-height+1)
	end := min(model.roots.Len(), start+height)
	lines := make([]string, 0, max(0, end-start))
	for index := start; index < end; index++ {
		label := "  " + rootLabel(model.roots.roots[index], index)
		if index == selected {
			label = "› " + rootLabel(model.roots.roots[index], index)
		}
		label = ui.Clip(label, max(0, layout.navigator-paneBorderLines))
		if index == selected {
			label = model.theme.Selected.Render(label)
		} else {
			label = model.theme.Dim.Render(label)
		}
		lines = append(lines, label)
	}
	return strings.Join(lines, "\n")
}
