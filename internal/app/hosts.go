package app

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"

	tea "charm.land/bubbletea/v2"

	"github.com/omniviewdev/systems-console/internal/config"
	"github.com/omniviewdev/systems-console/internal/sshconfig"
)

type hostChoice struct {
	server  *config.Server
	alias   string
	source  string
	warning string
}

type hostRows []hostChoice

func (rows hostRows) Len() int { return len(rows) }

func (rows hostRows) Key(index int) string {
	choice := &rows[index]
	if choice.server != nil {
		return choice.server.ID
	}
	return choice.alias
}

func (rows hostRows) Cells(index int, cells []string) {
	choice := &rows[index]
	if choice.server == nil {
		cells[0], cells[1], cells[2] = choice.alias, "SSH config · resolve on connect", filepath.Base(choice.source)
		return
	}
	server := choice.server
	cells[0] = server.Name
	if server.Local {
		cells[1] = "Local executable"
	} else {
		cells[1] = server.User + "@" + net.JoinHostPort(server.Host, strconv.FormatUint(uint64(server.Port), 10))
	}
	cells[2] = "Saved profile"
	if server.Source != "" {
		cells[2] = filepath.Base(server.Source)
	}
}

type discoveredMsg struct {
	err   error
	hosts []sshconfig.Host
}

type resolvedMsg struct {
	err    error
	server *config.Server
	id     uint64
}

func (model *Model) discover() tea.Cmd {
	ctx, path := model.ctx, model.settings.SSHConfig
	return func() tea.Msg {
		hosts, err := sshconfig.Discover(ctx, path)
		return discoveredMsg{hosts: hosts, err: err}
	}
}

func (model *Model) discovered(message discoveredMsg) tea.Cmd {
	if message.err != nil && !errors.Is(message.err, os.ErrNotExist) {
		model.err = "SSH discovery: " + message.err.Error()
	}
	kept := model.hosts[:0]
	for _, choice := range model.hosts {
		if choice.server != nil {
			kept = append(kept, choice)
		}
	}
	clear(model.hosts[len(kept):])
	model.hosts = kept
	for index := range message.hosts {
		host := &message.hosts[index]
		model.hosts = append(model.hosts, hostChoice{alias: host.Alias, source: host.Source, warning: host.Warning})
	}
	model.hostTable.Sync(hostRows(model.hosts))
	if model.start == "" {
		return nil
	}
	start := model.start
	model.start = ""
	for index := range model.hosts {
		choice := &model.hosts[index]
		if choice.alias == start || choice.server != nil && (choice.server.ID == start || choice.server.Name == start) {
			model.hostTable.SetIndex(index, hostRows(model.hosts))
			return model.chooseHost()
		}
	}
	model.err = "No matching saved profile or literal SSH alias: " + start
	return nil
}

func (model *Model) chooseHost() tea.Cmd {
	if model.connecting || len(model.hosts) == 0 {
		return nil
	}
	choice := &model.hosts[model.hostTable.Index()]
	if choice.server != nil {
		return model.connect(choice.server)
	}
	model.connectID++
	model.connecting, model.status, model.err = true, "Resolving selected SSH configuration", ""
	id, ctx, path, alias := model.connectID, model.ctx, model.settings.SSHConfig, choice.alias
	return func() tea.Msg {
		server, err := sshconfig.Resolve(ctx, path, alias)
		return resolvedMsg{id: id, server: &server, err: err}
	}
}
