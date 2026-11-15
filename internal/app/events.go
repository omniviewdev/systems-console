package app

import (
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/omniviewdev/systems-console/internal/pane"
)

func (model *Model) helpMouse(message tea.Msg) {
	wheel, ok := message.(tea.MouseWheelMsg)
	if !ok {
		return
	}
	if wheel.Button == tea.MouseWheelUp {
		model.scrollHelp(-helpWheelRows)
		return
	}
	if wheel.Button == tea.MouseWheelDown {
		model.scrollHelp(helpWheelRows)
	}
}

func (model *Model) mouse(message tea.Msg) tea.Cmd {
	if model.screen == screenHelp {
		model.helpMouse(message)
		return nil
	}
	if model.width < minWidth || model.height < minHeight {
		return nil
	}
	if click, ok := message.(tea.MouseClickMsg); ok && click.Y == 1 {
		if click.Button != tea.MouseLeft || model.screen != screenPane || model.connection == nil ||
			model.panes[model.active].CapturesInput() {
			return nil
		}
		destination, hit := tabAt(click.X-1, model.width-frameColumns)
		if !hit || destination == model.active {
			return nil
		}
		return model.navigate(destination)
	}
	if model.screen == screenPane && model.connection != nil {
		return model.updatePane(model.active, message)
	}
	if model.screen == screenHosts {
		model.hostTable.Update(message, hostRows(model.hosts))
	}
	return nil
}

func (model *Model) resolved(message *resolvedMsg) tea.Cmd {
	if message.id != model.connectID {
		return nil
	}
	if message.err != nil {
		model.connecting = false
		model.err = message.err.Error()
		return nil
	}
	return model.connect(message.server)
}

func (model *Model) prompted(message *promptRequest) tea.Cmd {
	model.waitingPrompt = false
	if message.ctx.Err() != nil {
		return model.waitPrompt()
	}
	model.prompt = message
	model.screen = screenPrompt
	model.resizeInput()
	model.input.Reset()
	model.input.EchoMode = textinput.EchoNormal
	if message.prompt.Secret {
		model.input.EchoMode = textinput.EchoPassword
	}
	return model.input.Focus()
}

func (model *Model) trusted(message *trustedMsg) tea.Cmd {
	if message.id != model.connectID {
		return nil
	}
	model.trusting = false
	if message.err != nil {
		model.err = message.err.Error()
		return nil
	}
	model.unknown = nil
	return model.connect(model.lastServer)
}

func (model *Model) broadcast(message tea.Msg) tea.Cmd {
	if model.screen == screenHelp {
		switch message.(type) {
		case tea.KeyMsg, tea.MouseMsg, tea.PasteMsg:
			return nil
		}
	}
	commands := make([]tea.Cmd, 0, len(model.panes)+1)
	for destination := range model.panes {
		if command := model.updatePane(pane.ID(destination), message); command != nil {
			commands = append(commands, command)
		}
	}
	if model.screen == screenPrompt || model.screen == screenPalette {
		var command tea.Cmd
		model.input, command = model.input.Update(message)
		if _, pasted := message.(tea.PasteMsg); pasted && model.screen == screenPalette {
			model.paletteIndex = 0
		}
		commands = append(commands, command)
	}
	if model.screen == screenForm && len(model.form) != 0 {
		var command tea.Cmd
		model.form[model.field], command = model.form[model.field].Update(message)
		commands = append(commands, command)
	}
	return tea.Batch(commands...)
}
