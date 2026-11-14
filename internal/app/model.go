package app

import (
	"context"
	"errors"
	"fmt"
	"os"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/omniviewdev/systems-console/internal/config"
	"github.com/omniviewdev/systems-console/internal/pane"
	"github.com/omniviewdev/systems-console/internal/panes/files"
	"github.com/omniviewdev/systems-console/internal/panes/observations"
	"github.com/omniviewdev/systems-console/internal/panes/packages"
	"github.com/omniviewdev/systems-console/internal/panes/processes"
	"github.com/omniviewdev/systems-console/internal/panes/services"
	"github.com/omniviewdev/systems-console/internal/session"
	"github.com/omniviewdev/systems-console/internal/sshauth"
	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	defaultWidth      = 80
	defaultHeight     = 24
	minWidth          = 60
	minHeight         = 18
	maxWidth          = 512
	maxHeight         = 200
	frameLines        = 7
	frameColumns      = 4
	targetColumnWidth = 28
	sourceColumnWidth = 18
	hostIntroLines    = 4
	inputSidePadding  = 10
	formSidePadding   = 12
	titlePrefixWidth  = 22
	authPromptLines   = 4
	formIntroLines    = 5
	formFieldRows     = 3
	formLabelPadding  = 8
	keyEscape         = "esc"
	keyEnter          = "enter"
)

type screen uint8

const (
	screenHosts screen = iota
	screenPane
	screenForm
	screenPrompt
	screenTrust
	screenHelp
	screenPalette
)

// Options contains startup choices; none grants remote authority implicitly.
type Options struct {
	Context    context.Context
	Settings   *config.Settings
	Local      *config.Server
	ConfigPath string
	Connect    string
}

// Model owns terminal state. Native work returns messages instead of mutating it.
type Model struct {
	ctx           context.Context
	cancel        context.CancelFunc
	settings      *config.Settings
	connection    *session.Session
	connectCancel context.CancelFunc
	lastServer    *config.Server
	theme         *ui.Theme
	broker        *promptBroker
	prompt        *promptRequest
	unknown       *sshauth.UnknownHostError
	hostTable     *ui.Table
	panes         [pane.Count]pane.Pane
	hosts         []hostChoice
	form          []textinput.Model
	configPath    string
	start         string
	status        string
	err           string
	input         textinput.Model
	connectID     uint64
	width         int
	height        int
	field         int
	paletteIndex  int
	active        pane.ID
	screen        screen
	overlayOrigin screen
	connecting    bool
	saving        bool
	quitting      bool
	noColor       bool
	waitingPrompt bool
	trusting      bool
}

// New creates the host picker without dialing, probing, or granting filesystem roots.
func New(options *Options) *Model {
	ctx, cancel := context.WithCancel(options.Context)
	noColor := os.Getenv("NO_COLOR") != ""
	theme := ui.NewTheme(options.Settings.Theme != "light", noColor)
	model := &Model{
		ctx:        ctx,
		cancel:     cancel,
		settings:   options.Settings,
		configPath: options.ConfigPath,
		start:      options.Connect,
		theme:      theme,
		noColor:    noColor,
		width:      defaultWidth,
		height:     defaultHeight,
		broker:     newPromptBroker(ctx),
		input:      newInput(noColor),
		hostTable: ui.NewTable(
			ui.Column{Title: "SERVER"},
			ui.Column{Title: "TARGET", Width: targetColumnWidth},
			ui.Column{Title: "SOURCE", Width: sourceColumnWidth},
		),
	}
	model.panes[pane.Processes] = processes.New(theme)
	model.panes[pane.Files] = files.New(theme)
	model.panes[pane.Services] = services.New(theme)
	model.panes[pane.Packages] = packages.New(theme)
	for _, destination := range [...]pane.ID{pane.Overview, pane.Network, pane.Identity, pane.Capabilities, pane.Diagnostics} {
		model.panes[destination] = observations.New(theme, destination)
	}
	for index := range options.Settings.Servers {
		model.hosts = append(model.hosts, hostChoice{server: &options.Settings.Servers[index]})
	}
	if options.Local != nil {
		model.hosts = append(model.hosts, hostChoice{server: options.Local})
		model.start = options.Local.ID
	}
	model.resize(defaultWidth, defaultHeight)
	return model
}

// Init starts only local static discovery and the cancellation-aware auth bridge.
func (model *Model) Init() tea.Cmd {
	return tea.Batch(model.discover(), model.waitPrompt())
}

// Close cancels work and waits for owned broker cleanup after terminal restoration.
func (model *Model) Close() error {
	model.cancel()
	if model.connectCancel != nil {
		model.connectCancel()
	}
	model.prompt.respond("", context.Canceled)
	for _, view := range model.panes {
		view.Close()
	}
	if model.connection != nil {
		return model.connection.Close()
	}
	return nil
}

// Update serializes terminal input, connection results, and pane messages.
func (model *Model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	if model.quitting {
		return model, nil
	}
	var command tea.Cmd
	switch event := message.(type) {
	case tea.WindowSizeMsg:
		model.resize(event.Width, event.Height)
	case tea.BackgroundColorMsg:
		if model.settings.Theme == "auto" {
			*model.theme = *ui.NewTheme(event.IsDark(), model.noColor)
		}
	case tea.KeyPressMsg:
		command = model.key(event)
	case tea.MouseClickMsg, tea.MouseWheelMsg:
		command = model.mouse(event)
	case discoveredMsg:
		command = model.discovered(event)
	case resolvedMsg:
		command = model.resolved(&event)
	case connectedMsg:
		command = model.connected(event)
	case promptRequest:
		command = model.prompted(&event)
	case trustedMsg:
		command = model.trusted(&event)
	case savedMsg:
		model.saved(event)
	default:
		command = model.broadcast(event)
	}
	return model, command
}

func (model *Model) resize(width, height int) {
	model.width, model.height = min(max(0, width), maxWidth), min(max(0, height), maxHeight)
	for _, view := range model.panes {
		view.Resize(max(0, model.width-frameColumns), max(0, model.height-frameLines))
	}
	model.hostTable.Resize(max(0, model.width-frameColumns), max(0, model.height-frameLines-hostIntroLines))
	model.input.SetWidth(max(1, model.width-inputSidePadding))
	for index := range model.form {
		model.form[index].SetWidth(max(1, model.width-formSidePadding))
	}
}

func (model *Model) updatePane(destination pane.ID, message tea.Msg) tea.Cmd {
	_, command := model.panes[destination].Update(message)
	return command
}

func (model *Model) navigate(destination pane.ID) tea.Cmd {
	if !destination.Valid() || model.connection == nil {
		return nil
	}
	previous := model.panes[model.active].Close()
	model.active, model.screen = destination, screenPane
	return tea.Batch(previous, model.panes[destination].Bind(model.connection))
}

type connectedMsg struct {
	connection *session.Session
	err        error
	id         uint64
}

type trustedMsg struct {
	err error
	id  uint64
}

func (model *Model) connect(server *config.Server) tea.Cmd {
	if model.connectCancel != nil {
		model.connectCancel()
	}
	model.prompt.respond("", context.Canceled)
	model.prompt = nil
	model.unknown = nil
	model.connectID++
	model.lastServer = server
	model.connecting = true
	model.screen, model.err, model.status = screenHosts, "", "Connecting: authenticate, verify deployment, negotiate"
	ctx, cancel := context.WithCancel(model.ctx)
	model.connectCancel = cancel
	id, settings, broker := model.connectID, model.settings, model.broker
	var previous tea.Cmd
	if model.connection != nil {
		owned := model.connection
		model.connection = nil
		previous = tea.Sequence(model.panes[model.active].Close(), func() tea.Msg {
			_ = owned.Close()
			return nil
		})
	}
	return tea.Sequence(previous, func() tea.Msg {
		connection, err := session.Open(ctx, settings, server, broker)
		return connectedMsg{id: id, connection: connection, err: err}
	})
}

func (model *Model) connected(message connectedMsg) tea.Cmd {
	if message.id != model.connectID || model.ctx.Err() != nil {
		return func() tea.Msg {
			if message.connection != nil {
				_ = message.connection.Close()
			}
			return nil
		}
	}
	model.connecting = false
	model.input.Reset()
	model.prompt.respond("", context.Canceled)
	model.prompt = nil
	if message.err != nil {
		model.err = message.err.Error()
		model.status = "Connection failed; no automatic retry"
		if errors.As(message.err, &model.unknown) {
			model.screen = screenTrust
		} else {
			model.screen = screenHosts
		}
		return model.waitPrompt()
	}
	model.connection, model.screen = message.connection, screenPane
	model.status, model.err = fmt.Sprintf("Connected to %s", model.lastServer.Name), ""
	return tea.Batch(model.waitPrompt(), model.panes[model.active].Bind(message.connection))
}

func newInput(noColor bool) textinput.Model {
	input := textinput.New()
	input.CharLimit = 4096
	input.Prompt = "› "
	if noColor {
		input.SetStyles(textinput.Styles{})
	}
	return input
}
