package app

import (
	"fmt"
	"os/user"
	"slices"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/textinput"

	tea "charm.land/bubbletea/v2"

	"github.com/omniviewdev/systems-broker/pkg/filesystem"
	"github.com/omniviewdev/systems-broker/pkg/packagecontrol"

	"github.com/omniviewdev/systems-console/internal/config"
)

const (
	fieldName = iota
	fieldConnection
	fieldHost
	fieldUser
	fieldPort
	fieldIdentity
	fieldRoot
	fieldRead
	fieldObserve
	fieldUnit
	fieldActions
	fieldProcess
	fieldPackageOwner
	fieldPackageQueries
	fieldPackageUpgrades
	fieldPackageCatalogue
	formFieldCount
)

const packageFormWarningLines = 3

func formLabel(index int) string {
	switch index {
	case fieldName:
		return "Display name"
	case fieldConnection:
		return "Connection: ssh or local"
	case fieldHost:
		return "SSH hostname / address"
	case fieldUser:
		return "SSH username"
	case fieldPort:
		return "SSH port"
	case fieldIdentity:
		return "Identity file (optional; default agent/keys otherwise)"
	case fieldRoot:
		return "Native filesystem root (optional; no root by default)"
	case fieldRead:
		return "Allow file contents: yes or no"
	case fieldObserve:
		return "Allow metadata observation: yes or no"
	case fieldUnit:
		return "Exact systemd unit (optional; no control by default)"
	case fieldActions:
		return "Granted unit actions, comma-separated (start,stop,restart,reload)"
	case fieldProcess:
		return "Allow lifetime-qualified process actions: yes or no"
	case fieldPackageOwner:
		return "Package owner socket (absolute POSIX path)"
	case fieldPackageQueries:
		return "Allow native package queries: yes or no"
	case fieldPackageUpgrades:
		return "Allow formula upgrades: yes or no"
	case fieldPackageCatalogue:
		return "Allow public package catalogue: yes or no"
	default:
		return ""
	}
}

func (model *Model) openForm() tea.Cmd {
	if model.connecting {
		return nil
	}
	model.form = make([]textinput.Model, formFieldCount)
	for index := range model.form {
		model.form[index] = newInput(model.noColor)
		model.form[index].SetWidth(max(1, model.width-formSidePadding))
	}
	model.form[fieldConnection].SetValue("ssh")
	model.form[fieldPort].SetValue("22")
	model.form[fieldRead].SetValue("no")
	model.form[fieldObserve].SetValue("no")
	model.form[fieldProcess].SetValue("no")
	model.form[fieldPackageQueries].SetValue("no")
	model.form[fieldPackageUpgrades].SetValue("no")
	model.form[fieldPackageCatalogue].SetValue("no")
	if current, err := user.Current(); err == nil {
		model.form[fieldUser].SetValue(loginName(current.Username))
	}
	model.screen, model.field, model.err = screenForm, 0, ""
	return model.form[0].Focus()
}

// loginName is the account name to propose for a remote login. Windows names
// the local account DOMAIN\user, or COMPUTER\user for a local account; a
// remote host knows only user, and the backslash is no valid SSH user name.
func loginName(account string) string {
	return account[strings.LastIndexByte(account, '\\')+1:]
}

func (model *Model) formKey(message tea.KeyPressMsg) tea.Cmd {
	if model.saving {
		return nil
	}
	switch message.String() {
	case keyEscape:
		model.form = nil
		model.screen = screenHosts
		return nil
	case "tab", keyDown, keyEnter:
		if message.String() == keyEnter && model.field == formFieldCount-1 {
			return model.saveForm()
		}
		model.form[model.field].Blur()
		model.field = (model.field + 1) % formFieldCount
		return model.form[model.field].Focus()
	case "shift+tab", "up":
		model.form[model.field].Blur()
		model.field = (model.field + formFieldCount - 1) % formFieldCount
		return model.form[model.field].Focus()
	case "ctrl+s":
		return model.saveForm()
	}
	var command tea.Cmd
	model.form[model.field], command = model.form[model.field].Update(message)
	return command
}

type savedMsg struct {
	settings *config.Settings
	server   *config.Server
	err      error
}

func (model *Model) saveForm() tea.Cmd {
	server, err := model.formServer()
	if err != nil {
		model.err = err.Error()
		return nil
	}
	model.saving = true
	settings := *model.settings
	settings.Servers = append(slices.Clone(settings.Servers), *server)
	path := model.configPath
	return func() tea.Msg {
		saveErr := config.Save(path, &settings)
		return savedMsg{settings: &settings, server: server, err: saveErr}
	}
}

func (model *Model) formServer() (*config.Server, error) {
	port, err := strconv.ParseUint(model.form[fieldPort].Value(), 10, 16)
	if err != nil || port == 0 {
		return nil, fmt.Errorf("SSH port must be between 1 and 65535")
	}
	connection := model.form[fieldConnection].Value()
	if connection != "ssh" && connection != "local" {
		return nil, fmt.Errorf("connection must be ssh or local")
	}
	read, err := yesNo(model.form[fieldRead].Value(), "file content")
	if err != nil {
		return nil, err
	}
	observe, err := yesNo(model.form[fieldObserve].Value(), "metadata observation")
	if err != nil {
		return nil, err
	}
	process, err := yesNo(model.form[fieldProcess].Value(), "process actions")
	if err != nil {
		return nil, err
	}
	packagePolicy, err := model.formPackagePolicy()
	if err != nil {
		return nil, err
	}
	id, err := config.NewServerID()
	if err != nil {
		return nil, fmt.Errorf("create profile ID: %w", err)
	}
	server := &config.Server{
		ID: id, Name: model.form[fieldName].Value(), Host: model.form[fieldHost].Value(),
		User: model.form[fieldUser].Value(), Port: uint16(port), Local: connection == "local", ProcessControl: process,
		PackageManagement: packagePolicy,
	}
	if identity := model.form[fieldIdentity].Value(); identity != "" {
		server.IdentityFiles = []string{identity}
	}
	if root := model.form[fieldRoot].Value(); root != "" {
		server.FilesystemRoots = []filesystem.RootGrant{
			{ID: "browse", Path: root, ReadContent: read, ObserveMetadata: observe},
		}
	} else if read {
		return nil, fmt.Errorf("file content permission requires an explicit native root")
	} else if observe {
		return nil, fmt.Errorf("metadata observation permission requires an explicit native root")
	}
	unit, actions := model.form[fieldUnit].Value(), model.form[fieldActions].Value()
	switch {
	case unit != "" && actions != "":
		values := strings.Split(actions, ",")
		for index := range values {
			values[index] = strings.TrimSpace(values[index])
		}
		server.ServiceGrants = []config.ServiceGrant{
			{Manager: "systemd", Scope: "system", Units: []string{unit}, Actions: values},
		}
	case unit != "" || actions != "":
		return nil, fmt.Errorf("service control requires both an exact unit and explicit actions")
	}
	candidate := *model.settings
	candidate.Servers = append(slices.Clone(candidate.Servers), *server)
	if err = config.Validate(&candidate); err != nil {
		return nil, fmt.Errorf("target profile: %w", err)
	}
	return server, nil
}

func (model *Model) formPackagePolicy() (packagecontrol.Policy, error) {
	policy := packagecontrol.Policy{OwnerSocket: model.form[fieldPackageOwner].Value()}
	var err error
	policy.AllowQueries, err = yesNo(model.form[fieldPackageQueries].Value(), "native package query")
	if err != nil {
		return policy, err
	}
	policy.AllowUpgrades, err = yesNo(model.form[fieldPackageUpgrades].Value(), "formula upgrade")
	if err != nil {
		return policy, err
	}
	policy.AllowCatalogue, err = yesNo(model.form[fieldPackageCatalogue].Value(), "public package catalogue")
	if err != nil {
		return policy, err
	}
	if err = packagecontrol.ValidatePolicy(policy); err != nil {
		return policy, fmt.Errorf("package management: %w", err)
	}
	return policy, nil
}

func yesNo(value, label string) (bool, error) {
	switch value {
	case "yes":
		return true, nil
	case "no":
		return false, nil
	default:
		return false, fmt.Errorf("%s permission must be yes or no", label)
	}
}

func (model *Model) saved(message savedMsg) {
	model.saving = false
	if message.err != nil {
		model.err = message.err.Error()
		return
	}
	model.settings = message.settings
	model.hosts = append(model.hosts, hostChoice{server: message.server})
	model.hostTable.Sync(hostRows(model.hosts))
	model.hostTable.SetIndex(len(model.hosts)-1, hostRows(model.hosts))
	model.form = nil
	model.screen, model.err = screenHosts, ""
}
