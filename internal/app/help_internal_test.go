package app

import (
	"strings"
	"testing"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/omniviewdev/systems-console/internal/config"
	"github.com/omniviewdev/systems-console/internal/pane"
	"github.com/omniviewdev/systems-console/internal/session"
	"github.com/omniviewdev/systems-console/internal/sshauth"
)

func TestHelpModalLayoutAllDestinations(t *testing.T) {
	t.Parallel()
	for destination := range pane.Count {
		t.Run(destination.String(), func(t *testing.T) {
			t.Parallel()
			model := testRoot(t)
			model.active = destination
			// Only connection presence matters here; no session command runs.
			model.connection = new(session.Session)
			helper, ok := model.panes[destination].(interface{ Help() []pane.HelpBinding })
			if !ok || len(helper.Help()) == 0 {
				t.Fatal("destination lacks structured local help")
			}
			assertHelpBindings(t, helper.Help())
			for _, size := range [][2]int{{60, 18}, {80, 24}, {120, 40}, {240, 60}, {32, 12}, {12, 5}, {8, 4}, {1, 1}, {0, 0}} {
				assertHelpDestinationLayout(t, model, destination, size)
			}
		})
	}
}

func TestHelpModalKeepsApplicationChromeVisible(t *testing.T) {
	t.Parallel()
	model := testRoot(t)
	model.hosts = []hostChoice{{server: &config.Server{ID: "fixture", Name: "Configured server"}}}
	model.hostTable.Sync(hostRows(model.hosts))
	for _, size := range [][2]int{{60, 18}, {80, 24}, {120, 40}, {240, 60}} {
		model.resize(size[0], size[1])
		before := strings.Split(model.View().Content, "\n")
		model.key(tea.KeyPressMsg{Code: '?'})
		content := model.View().Content
		after := strings.Split(content, "\n")
		assertHelpBounds(t, content, size[0], size[1])
		if before[0] != after[0] || before[1] != after[1] || before[len(before)-1] != after[len(after)-1] {
			t.Fatal("help replaced application chrome instead of overlaying the body")
		}
		model.key(tea.KeyPressMsg{Code: tea.KeyEscape})
		if model.screen != screenHosts {
			t.Fatal("help did not restore the host picker")
		}
	}
}

func TestHelpModalScrollAndResizeAllDestinations(t *testing.T) {
	t.Parallel()
	for destination := range pane.Count {
		t.Run(destination.String(), func(t *testing.T) {
			t.Parallel()
			model := testRoot(t)
			model.active, model.screen = destination, screenPane
			model.connection = new(session.Session)
			model.resize(60, 18)
			model.key(tea.KeyPressMsg{Code: '?'})
			area := model.helpArea()
			layout := model.layoutHelp(area.width, area.height)
			assertHelpScrollKeys(t, model, layout)
			assertHelpResize(t, model)
		})
	}
}

func TestHelpModalConsumesInputAndRestoresAllPaneViews(t *testing.T) {
	t.Parallel()
	for destination := range pane.Count {
		t.Run(destination.String(), func(t *testing.T) {
			t.Parallel()
			model := testRoot(t)
			model.active, model.screen = destination, screenPane
			model.connection = new(session.Session)
			before := model.panes[destination].View().Content
			captured := model.panes[destination].CapturesInput()
			for _, dismiss := range []tea.KeyPressMsg{{Code: tea.KeyEscape}, {Code: '?', Text: "?"}} {
				assertHelpInputRestoration(t, model, destination, dismiss, before, captured)
			}
		})
	}
}

func TestHelpModalPreservesCapturedSearch(t *testing.T) {
	t.Parallel()
	model := testRoot(t)
	model.active, model.screen = pane.Services, screenPane
	model.connection = new(session.Session)
	model.key(tea.KeyPressMsg{Code: '/', Text: "/"})
	model.key(tea.KeyPressMsg{Code: 'n', Text: "needle"})
	service := model.panes[pane.Services]
	if !service.CapturesInput() {
		t.Fatal("service search fixture did not capture input")
	}
	before := service.View().Content
	model.key(tea.KeyPressMsg{Code: '?'})
	model.Update(tea.PasteMsg{Content: "not a search term"})
	model.key(tea.KeyPressMsg{Code: '1', Text: "1"})
	model.key(tea.KeyPressMsg{Code: tea.KeyEnter})
	if model.screen != screenHelp || service.View().Content != before || !service.CapturesInput() {
		t.Fatal("help altered captured search")
	}
	model.key(tea.KeyPressMsg{Code: tea.KeyEscape})
	if model.screen != screenPane || !service.CapturesInput() || service.View().Content != before {
		t.Fatal("first escape cancelled search instead of closing only help")
	}
	model.key(tea.KeyPressMsg{Code: '1', Text: "1"})
	if model.active != pane.Services || !strings.Contains(ansi.Strip(service.View().Content), "needle1") {
		t.Fatal("closing help failed to restore search capture")
	}
	model.key(tea.KeyPressMsg{Code: tea.KeyEscape})
	if service.CapturesInput() {
		t.Fatal("second escape did not reach the restored search")
	}
}

func TestServiceInspectionModesDoNotTrapRootHelpOrPalette(t *testing.T) {
	t.Parallel()
	for _, mode := range []tea.KeyPressMsg{{Code: tea.KeyEnter}, {Code: tea.KeyTab}, {Code: 'd', Text: "d"}} {
		t.Run(mode.String(), func(t *testing.T) {
			t.Parallel()
			model := testRoot(t)
			model.active, model.screen = pane.Services, screenPane
			model.connection = new(session.Session)
			model.key(mode)
			if model.panes[pane.Services].CapturesInput() {
				t.Fatal("service inspection trapped global navigation")
			}
			before := model.panes[pane.Services].View().Content
			model.key(tea.KeyPressMsg{Code: '?'})
			if model.screen != screenHelp {
				t.Fatal("service inspection trapped global help")
			}
			model.key(tea.KeyPressMsg{Code: tea.KeyEscape})
			if model.panes[pane.Services].View().Content != before {
				t.Fatal("closing help left the prior service inspection mode")
			}
			model.key(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
			if model.screen != screenPalette {
				t.Fatal("service inspection trapped the root command palette")
			}
		})
	}
}

func TestPackageDiagnosticsKeepRootNavigation(t *testing.T) {
	t.Parallel()
	model := testRoot(t)
	model.active, model.screen = pane.Packages, screenPane
	model.connection = new(session.Session)
	model.key(tea.KeyPressMsg{Code: 'd', Text: "d"})
	before := model.panes[pane.Packages].View().Content
	model.key(tea.KeyPressMsg{Code: '?'})
	if model.screen != screenHelp {
		t.Fatal("package diagnostics trapped global help")
	}
	model.key(tea.KeyPressMsg{Code: tea.KeyEscape})
	if model.panes[pane.Packages].View().Content != before {
		t.Fatal("closing help discarded package diagnostic evidence")
	}
	model.key(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	if model.screen != screenPalette {
		t.Fatal("package diagnostics trapped the command palette")
	}
	model.key(tea.KeyPressMsg{Code: tea.KeyEscape})
	model.key(tea.KeyPressMsg{Code: 'h', Mod: tea.ModCtrl})
	if model.screen != screenHosts {
		t.Fatal("package diagnostics trapped global server navigation")
	}
}

func TestHelpLeavesAuthenticationAndAuthorityInputAlone(t *testing.T) {
	t.Parallel()
	model := testRoot(t)
	request := promptRequest{
		ctx: t.Context(), reply: make(chan promptResponse, 1),
		prompt: sshauth.Prompt{Title: "Private prompt", Message: "Private challenge", Secret: true},
	}
	model.prompted(&request)
	model.input.SetValue("private response")
	model.input.CursorEnd()
	model.key(tea.KeyPressMsg{Code: '?', Text: "?"})
	if model.screen != screenPrompt || model.input.Value() != "private response?" ||
		model.input.EchoMode != textinput.EchoPassword {
		t.Fatal("global help stole secret prompt input")
	}
	model.screen = screenTrust
	model.key(tea.KeyPressMsg{Code: '?', Text: "?"})
	if model.screen != screenTrust {
		t.Fatal("help replaced an authority decision")
	}
}

func TestHelpModalUsesWideColumnsAndNarrowWrapping(t *testing.T) {
	t.Parallel()
	for destination := range pane.Count {
		model := testRoot(t)
		model.active, model.overlayOrigin = destination, screenPane
		wide := model.helpLines(100)
		narrow := model.helpLines(24)
		if len(wide) == 0 || !strings.Contains(ansi.Strip(wide[0]), "Global") {
			t.Fatal("wide help did not place global and local groups side by side")
		}
		globalHeading := false
		for _, line := range narrow {
			if ansi.StringWidth(line) > 24 {
				t.Fatal("narrow help exceeded its wrapping allocation")
			}
			if ansi.Strip(line) == "Global" {
				globalHeading = true
			}
		}
		if !globalHeading {
			t.Fatal("narrow help did not stack the global bindings")
		}
	}
}

func TestHelpModalNeverCopiesPromptOrInputValues(t *testing.T) {
	t.Parallel()
	model := testRoot(t)
	model.active, model.overlayOrigin = pane.Services, screenPane
	model.err = "private-error-marker"
	model.input.SetValue("private-input-marker")
	model.prompt = &promptRequest{prompt: sshauth.Prompt{
		Title: "private-prompt-marker", Message: "private-message-marker", Secret: true,
	}}
	card := model.helpCard(model.layoutHelp(100, 30))
	for _, value := range []string{"private-error-marker", "private-input-marker", "private-prompt-marker", "private-message-marker"} {
		if strings.Contains(card, value) {
			t.Fatal("keyboard help copied a private value")
		}
	}
}

func TestHelpModalPreservesEmergencyQuit(t *testing.T) {
	t.Parallel()
	model := testRoot(t)
	model.key(tea.KeyPressMsg{Code: '?'})
	if command := model.key(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}); command == nil || !model.quitting {
		t.Fatal("help trapped the global emergency quit")
	}
}

func assertHelpBindings(t *testing.T, bindings []pane.HelpBinding) {
	t.Helper()
	for _, binding := range bindings {
		if strings.TrimSpace(binding.Keys) == "" || strings.TrimSpace(binding.Action) == "" {
			t.Fatal("local help contains an empty binding")
		}
	}
}

func assertHelpDestinationLayout(t *testing.T, model *Model, destination pane.ID, size [2]int) {
	t.Helper()
	model.screen = screenPane
	model.resize(size[0], size[1])
	background := model.panes[destination].View().Content
	model.key(tea.KeyPressMsg{Code: '?', Text: "?"})
	area := model.helpArea()
	content := model.renderHelp(background, area.width, area.height)
	assertHelpBounds(t, content, area.width, area.height)
	assertHelpBackground(t, model, background, content, area.width, area.height)
	if size[0] >= minWidth && size[1] >= minHeight {
		if !strings.Contains(ansi.Strip(content), "Esc / ? Close") {
			t.Fatal("readable terminal lost the modal dismissal hint")
		}
	}
	model.key(tea.KeyPressMsg{Code: tea.KeyEscape})
	if model.screen != screenPane || model.active != destination {
		t.Fatal("closing help changed its destination")
	}
}

func assertHelpScrollKeys(t *testing.T, model *Model, layout helpLayout) {
	t.Helper()
	maximum := len(layout.lines) - layout.visible
	if maximum <= 0 {
		t.Fatal("small-terminal fixture did not exercise scrolling")
	}
	model.key(tea.KeyPressMsg{Code: tea.KeyPgDown})
	if model.helpOffset != min(layout.visible, maximum) {
		t.Fatal("page down did not use the actual modal viewport")
	}
	model.key(tea.KeyPressMsg{Code: tea.KeyEnd})
	if model.helpOffset != maximum {
		t.Fatal("end did not reveal the last help binding")
	}
	model.key(tea.KeyPressMsg{Code: tea.KeyDown})
	if model.helpOffset != maximum {
		t.Fatal("help scrolled beyond its last binding")
	}
	model.key(tea.KeyPressMsg{Code: tea.KeyPgUp})
	if model.helpOffset != max(0, maximum-layout.visible) {
		t.Fatal("page up skipped the modal viewport size")
	}
}

func assertHelpResize(t *testing.T, model *Model) {
	t.Helper()
	model.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	area := model.helpArea()
	layout := model.layoutHelp(area.width, area.height)
	if model.screen != screenHelp || model.helpOffset > max(0, len(layout.lines)-layout.visible) {
		t.Fatal("resize lost the overlay or retained an invalid scroll offset")
	}
	model.Update(tea.WindowSizeMsg{Width: 8, Height: 3})
	assertHelpBounds(t, model.View().Content, 8, 3)
	model.key(tea.KeyPressMsg{Code: tea.KeyEscape})
	if model.screen != screenPane {
		t.Fatal("escape could not dismiss help below the normal minimum terminal size")
	}
}

func assertHelpInputRestoration(
	t *testing.T,
	model *Model,
	destination pane.ID,
	dismiss tea.KeyPressMsg,
	before string,
	captured bool,
) {
	t.Helper()
	model.key(tea.KeyPressMsg{Code: '?'})
	for _, key := range []tea.KeyPressMsg{
		{Code: '1', Text: "1"},
		{Code: '9', Text: "9"},
		{Code: tea.KeyEnter},
		{Code: tea.KeyTab},
		{Code: 'h', Mod: tea.ModCtrl},
		{Code: 'k', Mod: tea.ModCtrl},
		{Code: 'q', Text: "q"},
		{Code: 'r', Text: "r"},
		{Code: 'd', Text: "d"},
		{Code: 't', Text: "t"},
		{Code: 'K', Text: "K"},
		{Code: 's', Text: "s"},
	} {
		if command := model.key(key); command != nil {
			t.Fatal("help started an underlying command")
		}
	}
	model.Update(tea.PasteMsg{Content: "must stay out of the pane"})
	model.Update(tea.KeyReleaseMsg{Code: 'x', Text: "x"})
	model.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: 2, Y: 1})
	model.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	if model.screen != screenHelp || model.active != destination {
		t.Fatal("modal input escaped into root navigation")
	}
	if command := model.key(dismiss); command != nil {
		t.Fatal("dismissing help started an underlying command")
	}
	if model.screen != screenPane || model.active != destination ||
		model.panes[destination].CapturesInput() != captured || model.panes[destination].View().Content != before {
		t.Fatal("help changed the current pane or its focus when closed")
	}
}

func assertHelpBounds(t *testing.T, content string, width, height int) {
	t.Helper()
	if width <= 0 || height <= 0 {
		if content != "" {
			t.Fatal("zero-cell terminal rendered help content")
		}
		return
	}
	lines := strings.Split(content, "\n")
	if len(lines) > height {
		t.Fatalf("help height %d exceeded terminal height %d", len(lines), height)
	}
	for _, line := range lines {
		if ansi.StringWidth(line) > width {
			t.Fatalf("help width %d exceeded terminal width %d", ansi.StringWidth(line), width)
		}
	}
}

func assertHelpBackground(t *testing.T, model *Model, background, content string, width, height int) {
	t.Helper()
	if width <= 0 || height <= 0 {
		return
	}
	layout := model.layoutHelp(width, height)
	left, top := (width-layout.width)/2, (height-layout.height)/2
	actual := strings.Split(content, "\n")
	for index := range height {
		line, rest, _ := strings.Cut(background, "\n")
		background = rest
		want := ansi.Strip(helpPad(line, width))
		got := ansi.Strip(actual[index])
		if index < top || index >= top+layout.height {
			if got != want {
				t.Fatal("help replaced an unobscured application row")
			}
			continue
		}
		if ansi.Cut(got, 0, left) != ansi.Cut(want, 0, left) ||
			ansi.Cut(got, left+layout.width, width) != ansi.Cut(want, left+layout.width, width) {
			t.Fatal("help replaced visible application cells beside the card")
		}
	}
}
