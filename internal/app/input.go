package app

import (
	"context"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/omniviewdev/systems-console/internal/pane"
	"github.com/omniviewdev/systems-console/internal/sshauth"
)

const trustTimeout = 5 * time.Second

func (model *Model) key(message tea.KeyPressMsg) tea.Cmd {
	key := message.String()
	if key == "ctrl+c" {
		return model.quit()
	}
	if model.width < minWidth || model.height < minHeight {
		return nil
	}
	if model.screen == screenPane && model.panes[model.active].CapturesInput() {
		return model.updatePane(model.active, message)
	}
	switch model.screen {
	case screenPrompt:
		return model.promptKey(message)
	case screenForm:
		return model.formKey(message)
	case screenTrust:
		return model.trustKey(key)
	case screenHelp:
		model.screen = model.connectedScreen()
		return nil
	case screenPalette:
		return model.paletteKey(message)
	case screenHosts, screenPane:
	}
	switch key {
	case "ctrl+h":
		model.screen, model.err = screenHosts, ""
		if model.connection != nil {
			return model.panes[model.active].Close()
		}
		return nil
	case "ctrl+k":
		model.overlayOrigin = model.screen
		model.screen, model.paletteIndex = screenPalette, 0
		model.input.Reset()
		model.input.EchoMode = textinput.EchoNormal
		return model.input.Focus()
	case "?":
		model.overlayOrigin = model.screen
		model.screen = screenHelp
		return nil
	case "q":
		return model.quit()
	}
	if model.screen == screenHosts {
		return model.hostKey(message)
	}
	if len(key) == 1 && key[0] >= '1' && key[0] <= '9' {
		return model.navigate(pane.ID(key[0] - '1'))
	}
	return model.updatePane(model.active, message)
}

func (model *Model) hostKey(message tea.KeyPressMsg) tea.Cmd {
	switch message.String() {
	case keyEnter:
		return model.chooseHost()
	case "a":
		return model.openForm()
	case keyEscape:
		if model.connecting {
			if model.connectCancel != nil {
				model.connectCancel()
			}
			model.connectID++
			model.connecting = false
			model.status = "Connection cancelled"
			return nil
		}
		if model.connection != nil {
			return model.navigate(model.active)
		}
	case "r":
		model.status = "Reloading static SSH configuration"
		return model.discover()
	}
	model.hostTable.Update(message, hostRows(model.hosts))
	return nil
}

func (model *Model) promptKey(message tea.KeyPressMsg) tea.Cmd {
	switch message.String() {
	case keyEnter:
		model.prompt.respond(model.input.Value(), nil)
		model.prompt = nil
		model.input.Reset()
		model.screen = screenHosts
		return model.waitPrompt()
	case keyEscape:
		model.prompt.respond("", cancelledPrompt())
		model.prompt = nil
		model.input.Reset()
		model.screen = screenHosts
		if model.connectCancel != nil {
			model.connectCancel()
		}
		model.connectID++
		model.connecting = false
		model.status = "Authentication cancelled"
		return model.waitPrompt()
	}
	var command tea.Cmd
	model.input, command = model.input.Update(message)
	return command
}

func (model *Model) trustKey(key string) tea.Cmd {
	if model.trusting {
		return nil
	}
	switch key {
	case "y":
		if model.unknown == nil || model.unknown.KnownHostsPath == "" {
			return nil
		}
		unknown, id, ctx := model.unknown, model.connectID, model.ctx
		model.status = "Saving explicitly accepted host key"
		model.trusting = true
		return func() tea.Msg {
			enrollCtx, cancel := context.WithTimeout(ctx, trustTimeout)
			defer cancel()
			return trustedMsg{id: id, err: sshauth.TrustHost(enrollCtx, unknown)}
		}
	case "n", keyEscape:
		model.unknown = nil
		model.screen = screenHosts
		model.status = "Host key not trusted; no connection opened"
	}
	return nil
}

func (model *Model) paletteIDs() []pane.ID {
	ids := make([]pane.ID, 0, pane.Count)
	query := strings.ToLower(model.input.Value())
	for destination := range pane.Count {
		if strings.Contains(strings.ToLower(destination.String()), query) {
			ids = append(ids, destination)
		}
	}
	return ids
}

func (model *Model) paletteKey(message tea.KeyPressMsg) tea.Cmd {
	ids := model.paletteIDs()
	switch message.String() {
	case keyEscape:
		model.input.Reset()
		model.screen = model.connectedScreen()
		return nil
	case "up", "ctrl+p":
		model.paletteIndex = max(0, model.paletteIndex-1)
		return nil
	case "down", "ctrl+n":
		model.paletteIndex = min(max(0, len(ids)-1), model.paletteIndex+1)
		return nil
	case keyEnter:
		if len(ids) == 0 {
			return nil
		}
		destination := ids[min(model.paletteIndex, len(ids)-1)]
		model.input.Reset()
		return model.navigate(destination)
	}
	var command tea.Cmd
	model.input, command = model.input.Update(message)
	model.paletteIndex = 0
	return command
}

func (model *Model) connectedScreen() screen {
	if model.overlayOrigin == screenPane && model.connection == nil {
		return screenHosts
	}
	return model.overlayOrigin
}

func (model *Model) quit() tea.Cmd {
	model.quitting, model.status = true, "Closing native streams and owned broker session"
	model.cancel()
	model.prompt.respond("", context.Canceled)
	if model.connectCancel != nil {
		model.connectCancel()
	}
	commands := make([]tea.Cmd, 0, len(model.panes))
	for _, view := range model.panes {
		commands = append(commands, view.Close())
	}
	owned := model.connection
	return tea.Sequence(tea.Batch(commands...), func() tea.Msg {
		if owned != nil {
			_ = owned.Close()
		}
		return tea.Quit()
	})
}
