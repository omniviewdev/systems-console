package logs

import (
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/pane"
	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	frameCells         = 2
	detailFrameHeight  = 6
	detailMinimumTotal = 16
	severityWidth      = 5
	identifierWidth    = 18
	minimumUsefulWidth = 24
	unknownTime        = "--:--:--"
	reasonUnavailable  = "no reason reported"
	helpGroup          = "Logs"
	sourcesTitle       = "Native log sources"
)

type sourceRows struct{ sources []*v1.LogSource }

func (rows *sourceRows) reset(sources []*v1.LogSource) {
	rows.sources = rows.sources[:0]
	for _, source := range sources {
		if source != nil && source.GetId() != "" {
			rows.sources = append(rows.sources, source)
		}
	}
}

func (rows *sourceRows) Len() int { return len(rows.sources) }

func (rows *sourceRows) Key(index int) string { return rows.sources[index].GetId() }

func (rows *sourceRows) Cells(index int, cells []string) {
	source := rows.sources[index]
	cells[0] = label(source)
	cells[1] = kindName(source.GetKind())
	cells[2] = availability(source.GetStatus())
	cells[3] = "live"
	if tail := source.GetInitialTailEntries(); tail > 0 {
		cells[3] = strconv.FormatUint(uint64(tail), 10)
	}
}

func label(source *v1.LogSource) string {
	if source.GetLabel() != "" {
		return ui.Safe(source.GetLabel())
	}
	return ui.Safe(source.GetId())
}

func kindName(kind v1.LogSourceKind) string {
	return strings.ToLower(strings.TrimPrefix(kind.String(), "LOG_SOURCE_KIND_"))
}

func availability(status v1.CapabilityStatus) string {
	if status == v1.CapabilityStatus_AVAILABLE {
		return "available"
	}
	return strings.ToLower(status.String())
}

func safeReason(source *v1.LogSource) string {
	if source.GetReason() == "" {
		return reasonUnavailable
	}
	return ui.Safe(source.GetReason())
}

// View renders pane content only.
func (model *Model) View() tea.View {
	if model.width < frameCells+1 || model.height < frameCells+1 {
		return tea.NewView("")
	}
	switch {
	case !model.granted:
		return tea.NewView(model.notGranted())
	case model.phase == phaseFollowing || model.phase == phaseHistory:
		return tea.NewView(model.entryView())
	case model.phase == phaseSources:
		return tea.NewView(model.sourceView())
	}
	text := model.theme.Warning.Render(ui.Safe(model.status))
	if model.failure != "" {
		text = model.theme.Danger.Render(ui.Safe(model.failure)) + "\n" +
			model.theme.Dim.Render("r retries discovery")
	}
	return tea.NewView(ui.Frame(model.theme, "Logs", text, model.width, model.height))
}

func (model *Model) notGranted() string {
	lines := []string{
		ui.DescriptionWarning(model.theme, "State", "Native logs are not granted for this session"),
		ui.Description(
			model.theme,
			"Why",
			"Log messages can contain secrets, so the grant is explicit and off by default.",
		),
		ui.Description(model.theme, "Enable", "Saved profile: \"logs\": true. Local: restart with --local --logs."),
		ui.Description(
			model.theme,
			"Scope",
			"Runs as the broker's own OS identity; no sources are read until granted.",
		),
		ui.Description(model.theme, "Note", "A grant applies to the whole session. Reconnect to change it."),
	}
	return ui.Frame(model.theme, "Logs · not granted", strings.Join(lines, "\n"), model.width, model.height)
}

func (model *Model) sourceView() string {
	title := sourcesTitle
	if model.rows.Len() > 0 {
		title += " · " + strconv.Itoa(model.table.Index()+1) + "/" + strconv.Itoa(model.rows.Len())
	}
	if model.incomplete {
		title += " · PARTIAL discovery"
	}
	content := model.table.View(model.theme, &model.rows)
	if model.rows.Len() == 0 {
		content = model.theme.Warning.Render("No visible log sources; discovery is not proof that none exist")
	}
	if model.failure != "" {
		content = model.theme.Danger.Render(ui.Safe(model.failure)) + "\n" + content
	} else if model.status != sourcesTitle {
		content = model.theme.Warning.Render(ui.Safe(model.status)) + "\n" + content
	}
	if model.height < detailMinimumTotal {
		return ui.Frame(model.theme, title, content, model.width, model.height)
	}
	list := ui.Frame(model.theme, title, content, model.width, model.height-detailFrameHeight)
	return list + "\n" + ui.Frame(model.theme, "Selected source", model.sourceDetail(), model.width, detailFrameHeight)
}

func (model *Model) sourceDetail() string {
	source := model.selected()
	if source == nil {
		return model.theme.Dim.Render("No selected source")
	}
	lines := []string{
		ui.Description(model.theme, "Source", label(source)+" · "+kindName(source.GetKind())),
		ui.Description(model.theme, "Native", known(source.GetNativeName())),
	}
	if followable(source) {
		hint := " · Enter follows"
		switch {
		case model.limits == nil:
			hint += " · history limits unknown"
		case model.limits.GetMaxHistoryEntries() > 0:
			hint += " · H 15 min history"
		default:
			hint += " · history not advertised"
		}
		lines = append(lines, ui.Description(model.theme, "Status", availability(source.GetStatus())+hint))
	} else {
		lines = append(lines, ui.DescriptionWarning(model.theme, "Status",
			availability(source.GetStatus())+" · "+safeReason(source)))
	}
	if source.GetRemediation() != "" {
		lines = append(lines, ui.Description(model.theme, "Fix", source.GetRemediation()))
	}
	return strings.Join(lines, "\n")
}

func known(value string) string {
	if value == "" {
		return "—"
	}
	return ui.Safe(value)
}

func (model *Model) entryView() string {
	title := "Logs"
	if model.source != nil {
		title = label(model.source)
	}
	mode := "following"
	if model.phase == phaseHistory {
		mode = "history"
	}
	title += " · " + mode + " · " + strconv.Itoa(len(model.entries)) + " entries"
	if model.truncated {
		title += " · TRUNCATED sample"
	}
	if model.failure != "" {
		title += " · STALE"
	}
	if model.offset > 0 {
		title += " · scrolled back " + strconv.Itoa(model.offset)
	}
	height := model.height - frameCells
	lines := make([]string, 0, height)
	if note := model.entryNote(); note != "" {
		lines = append(lines, note)
	}
	room := max(0, height-len(lines))
	end := len(model.entries) - model.offset
	start := max(0, end-room)
	for _, item := range model.entries[start:max(start, end)] {
		lines = append(lines, model.entryLine(item.line, model.width-frameCells))
	}
	return ui.Frame(model.theme, title, strings.Join(lines, "\n"), model.width, model.height)
}

func (model *Model) entryNote() string {
	switch {
	case model.failure != "":
		return model.theme.Danger.Render(ui.Safe(model.failure))
	case len(model.entries) == 0 && model.phase == phaseFollowing && model.started:
		return model.theme.Dim.Render("Started; no entries yet. Esc stops following.")
	case len(model.entries) == 0 && model.phase == phaseFollowing:
		return model.theme.Warning.Render(ui.Safe(model.status))
	case len(model.entries) == 0:
		return model.theme.Warning.Render(ui.Safe(model.status) + " · empty window is not proof of no events")
	}
	return ""
}

func (model *Model) entryLine(line *v1.LogEntry, width int) string {
	stamp := unknownTime
	if nano := line.GetTimestampUnixNano(); nano > 0 {
		stamp = time.Unix(0, nano).Format(time.TimeOnly)
	}
	text := ui.Safe(clipBytes(line.GetMessage()))
	switch {
	case line.GetMessageOmitted():
		text = "[content could not be represented as text]"
	case line.GetTruncated():
		text += " …[truncated by broker]"
	}
	emitter := line.GetIdentifier()
	if emitter == "" {
		emitter = line.GetUnit()
	}
	if emitter == "" {
		emitter = line.GetSubsystem()
	}
	prefix := model.theme.Dim.Render(stamp) + " " + model.severity(line) + " " +
		model.theme.Accent.Render(ui.Clip(ui.Safe(emitter), identifierWidth)) + " "
	if width < minimumUsefulWidth {
		prefix = model.severity(line) + " "
	}
	return ui.Clip(prefix+text, width)
}

func clipBytes(value string) string {
	if len(value) > maxEntryBytes {
		return value[:maxEntryBytes] + "…"
	}
	return value
}

func (model *Model) severity(line *v1.LogEntry) string {
	name := strings.ToLower(strings.TrimPrefix(line.GetSeverity().String(), "LOG_SEVERITY_"))
	if line.GetSeverity() == v1.LogSeverity_LOG_SEVERITY_UNSPECIFIED {
		name = "?"
		if raw := line.GetRawLevel(); raw != "" {
			name = ui.Safe(raw)
		}
	}
	name = ui.Clip(name, severityWidth)
	name += strings.Repeat(" ", max(0, severityWidth-len(name)))
	switch {
	case line.GetSeverity() >= v1.LogSeverity_LOG_SEVERITY_ERROR:
		return model.theme.Danger.Render(name)
	case line.GetSeverity() == v1.LogSeverity_LOG_SEVERITY_WARNING:
		return model.theme.Warning.Render(name)
	}
	return model.theme.Text.Render(name)
}

// Help lists the view's keys for the root overlay.
func (model *Model) Help() []pane.HelpBinding {
	return []pane.HelpBinding{
		{Keys: "Enter", Action: "Follow the selected native log source", Group: helpGroup},
		{Keys: "H", Action: "Read 15 minutes of bounded history (journal or one unit)", Group: helpGroup},
		{Keys: "r", Action: "Rediscover sources", Group: helpGroup},
		{Keys: "↑↓ / PgUp PgDn", Action: "Scroll entries; End returns to the newest", Group: helpGroup},
		{Keys: "Esc", Action: "Stop following and return to sources", Group: helpGroup},
	}
}
