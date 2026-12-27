package observations

import (
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"

	"github.com/omniviewdev/systems-console/internal/brokertest"
	"github.com/omniviewdev/systems-console/internal/config"
	"github.com/omniviewdev/systems-console/internal/pane"
	"github.com/omniviewdev/systems-console/internal/session"
	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	policiesView      = 3
	policyRecordsView = 4
	commandWait       = 20 * time.Second
)

// drive runs a command and every command its messages return, feeding the messages to the model,
// until done reports true. A live watch never ends, so done must become true.
func drive(t *testing.T, model *Model, command tea.Cmd, done func() bool) {
	t.Helper()
	pending := []tea.Cmd{command}
	for steps := 0; len(pending) != 0 && !done(); steps++ {
		if steps > 64 {
			t.Fatalf("the model did not settle; status %q", model.status)
		}
		next := pending[0]
		pending = pending[1:]
		if next == nil {
			continue
		}
		result := make(chan tea.Msg, 1)
		go func() { result <- next() }()
		var message tea.Msg
		select {
		case message = <-result:
		case <-time.After(commandWait):
			t.Fatalf("a command did not return; status %q", model.status)
		}
		if batch, ok := message.(tea.BatchMsg); ok {
			pending = append(pending, batch...)
			continue
		}
		_, follow := model.Update(message)
		pending = append(pending, follow)
	}
	if !done() {
		t.Fatalf("the model stopped before the expected state; status %q; report %q", model.status,
			model.policies.report)
	}
}

// typeLine types text into the open prompt and presses Enter, returning the command Enter starts.
func typeLine(model *Model, text string) tea.Cmd {
	code, _ := utf8.DecodeRuneInString(text)
	model.Update(tea.KeyPressMsg{Code: code, Text: text})
	_, command := model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	return command
}

func screen(model *Model) string { return ansi.Strip(model.View().Content) }

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// policyFiles are the grants file and two policy files over one guest state file.
type policyFiles struct{ grants, valid, invalid string }

// policyFixture writes a guest state file, a grant for its directory, a valid file policy over it and
// an invalid one. The state file names one guest with a hostile node name and one without values.
func policyFixture(t *testing.T) policyFiles {
	t.Helper()
	account, err := user.Current()
	if err != nil {
		t.Skip("no current user name")
	}
	directory := t.TempDir()
	writeFile(t, filepath.Join(directory, "state.json"),
		`{"ids":{"101":{"node":"n1\u001b[2J\u0007","mem":1048576,"type":"qemu"},"102":{"type":"lxc"}}}`)
	grants := filepath.Join(directory, "grants.yaml")
	writeFile(t, grants, "sources:\n  - kind: file\n    path_globs: ['"+directory+"/{name:name}.json']\n"+
		"    owners: ['"+account.Username+"']\n    data_classes: [read]\n")
	policy := `apiVersion: broker.omniview.dev/v1alpha1
kind: CollectionPolicy
metadata: {name: guests, version: 1.0.0}
spec:
  platforms: [linux]
  interval: {default: 10s, min: 5s}
  sources:
    - {name: state, kind: file, instances: [{glob: ` + directory + `/state.json}], owners: ['` +
		account.Username + `'], timeouts: {request: 1s}, max_response_bytes: 64KiB, data_class: [read]}
  requests:
    - {name: state, source: state}
  records:
    - type: Guest
      description: One guest from the state file.
      foreach: {request: state, path: '.ids.{vmid}'}
      identity: [vmid]
      fields:
        - {name: vmid, id: 1, type: uint64, from: {bind: vmid}, display: {column: 1, label: VMID}}
        - {name: node, id: 2, type: string, max_length: 64, from: {path: .node}, display: {column: 2}}
        - {name: memory, id: 3, type: uint64, kind: gauge, unit: bytes, from: {path: .mem}, display: {column: 3, label: Memory}}
        - {name: type, id: 4, type: enum, values: [qemu, lxc], from: {path: .type}, display: {column: 4}}
        - {name: owner, id: 5, type: string, max_length: 64, sensitive: true, from: {path: .node}, display: {column: 5}}
`
	valid := filepath.Join(directory, "guests.yaml")
	writeFile(t, valid, policy)
	invalid := filepath.Join(directory, "broken.yaml")
	writeFile(
		t,
		invalid,
		strings.Replace(policy, "      identity: [vmid]\n", "      identity: [vmid]\n      colour: red\n", 1),
	)
	return policyFiles{grants: grants, valid: valid, invalid: invalid}
}

// The whole policy path against the pinned broker: the grant is shown, a broken file is refused with
// its line, a valid one loads, its records are watched with columns from the record type, absent values
// stay absent, host text is made safe, and an unload removes the record type.
func TestPoliciesLoadWatchAndUnloadAgainstTheRealBroker(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "linux" {
		t.Skip("policy sources run on Linux only")
	}
	binary := brokertest.Binary(t)
	files := policyFixture(t)
	server := config.Server{ID: "local", Name: "Local", Local: true, Broker: binary, CollectionGrants: files.grants}
	connection, err := session.Open(t.Context(), &config.Settings{}, &server, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	model := New(ui.NewTheme(true, true), pane.Capabilities)
	model.active = policiesView
	model.resetTable()
	model.Resize(140, 30)
	drive(t, model, model.Bind(connection), func() bool { return model.policies.listed })
	if view := screen(model); !strings.Contains(view, "1 sources · no sensitive data") ||
		!strings.Contains(view, "ends when you disconnect") {
		t.Fatalf("the grant or the session lifetime is not shown: %q", view)
	}

	loadPolicyFiles(t, model, &files)
	watchPolicyRecords(t, model)
	unloadPolicy(t, model)
}

func loadPolicyFiles(t *testing.T, model *Model, files *policyFiles) {
	t.Helper()
	_, _ = model.Update(tea.KeyPressMsg{Code: 'l', Text: "l"})
	drive(t, model, typeLine(model, files.invalid), func() bool { return len(model.policies.problems) != 0 })
	if view := screen(model); !strings.Contains(view, "broken.yaml:16:") || !model.rows.Danger(0) {
		t.Fatalf("the broken policy's line is not shown as a problem: %q", view)
	}

	_, _ = model.Update(tea.KeyPressMsg{Code: 'l', Text: "l"})
	drive(t, model, typeLine(model, files.valid), func() bool { return len(model.policies.loaded) == 1 })
	if view := screen(model); !strings.Contains(view, "guests 1.0.0 · Guest") || strings.Contains(view, "broken") {
		t.Fatalf("the loaded record type is not listed: %q", view)
	}
}

func watchPolicyRecords(t *testing.T, model *Model) {
	t.Helper()
	drive(t, model, model.changeSubview(1), func() bool { return model.rows.Len() == 2 })
	view := screen(model)
	for _, want := range []string{
		"VMID", "Memory", "1.0 MiB", "qemu", "lxc", "not reported", "omitted (sensitive)", "sensitive_omitted",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("the records lack %q: %q", want, view)
		}
	}
	if raw := model.View().Content; strings.Contains(raw, "\x1b[2J") || strings.Contains(raw, "\a") {
		t.Errorf("host text reached the terminal unescaped: %q", view)
	}
	if detail := detailOf(model, 0); !strings.Contains(detail, "omitted (sensitive): the grant") {
		t.Errorf("the detail does not say why a field is omitted: %q", detail)
	}
	if got := limitationCodes(model.policies.limitations[model.policies.probe]); got != "sensitive_omitted" {
		t.Errorf("the collection's limitations were not kept for the Policies list: %q", got)
	}
}

func unloadPolicy(t *testing.T, model *Model) {
	t.Helper()
	drive(t, model, model.changeSubview(-1), func() bool { return model.policies.listed && !model.loading })
	for index := range model.rows.Len() {
		if model.rows.at(index).loaded != nil {
			model.table.SetIndex(index, &model.rows)
		}
	}
	_, _ = model.Update(tea.KeyPressMsg{Code: 'u', Text: "u"})
	if !strings.Contains(screen(model), "guests? Its record views end") {
		t.Fatalf("unload did not ask first: %q", screen(model))
	}
	_, command := model.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
	drive(t, model, command, func() bool { return len(model.policies.loaded) == 0 && !model.loading })
	if model.policies.probe != "" || !strings.Contains(screen(model), "Unloaded guests") {
		t.Fatalf("the unloaded record type is still chosen: %q", screen(model))
	}
}

// An older broker answers UNSUPPORTED; the list says so instead of an error or an empty table.
func TestPoliciesOnAnOlderBrokerAreNotSupported(t *testing.T) {
	t.Parallel()
	model := PresentForTest(pane.Capabilities, policiesView, nil, nil)
	model.bound = true
	model.acceptPolicies(&policiesMsg{stamp: model.stamp(), err: &client.Error{
		Code: v1.Code_UNSUPPORTED, Message: "broker does not support collection policies",
	}})
	if view := screen(model); !strings.Contains(view, "Not supported by this broker: collection policies") {
		t.Fatalf("an older broker is not named: %q", view)
	}
}

// Without a grant the view says what is missing, and loading is refused before any file is read.
func TestPoliciesWithoutAGrantSayNotGranted(t *testing.T) {
	t.Parallel()
	model := PresentForTest(pane.Capabilities, policiesView, nil, nil)
	model.bound = true
	model.acceptPolicies(&policiesMsg{stamp: model.stamp()})
	if view := screen(model); !strings.Contains(view, "Not granted: collection_grants (--collection-grants FILE)") {
		t.Fatalf("the missing grant is not named: %q", view)
	}
	_, _ = model.Update(tea.KeyPressMsg{Code: 'l', Text: "l"})
	if command := typeLine(model, "/nonexistent/policy.yaml"); command != nil {
		t.Fatal("a load without a grant was attempted")
	}
	if !strings.Contains(screen(model), "Not granted") {
		t.Fatalf("the refusal does not say why: %q", screen(model))
	}
}

// Policy records without a chosen record type say how to choose one, at any width.
func TestPolicyRecordsWithoutARecordTypeSayHowToChooseOne(t *testing.T) {
	t.Parallel()
	for _, width := range []int{40, 80, 160} {
		model := PresentForTest(pane.Capabilities, policyRecordsView, nil, nil)
		model.bound = true
		model.Resize(width, 20)
		model.startPolicyView(policyRecordRows, nil)
		if view := screen(model); !strings.Contains(strings.Join(strings.Fields(view), " "), "Choose a record") {
			t.Errorf("width %d: %q", width, view)
		}
	}
}

// A record type without records names the limitations that explain it, because the empty view has no header.
func TestEmptyPolicyRecordsNameTheirLimitations(t *testing.T) {
	t.Parallel()
	model := PresentForTest(pane.Capabilities, policyRecordsView, nil, &v1.Batch{Metadata: &v1.Metadata{
		Limitations: []string{"policy: sensitive_omitted request=config count=1"},
	}})
	if view := screen(model); !strings.Contains(view, "limitations: sensitive_omitted") {
		t.Fatalf("the empty record view does not say why: %q", view)
	}
}

// Search finds a record type by the name the list shows, which its snake-case probe ID does not contain.
func TestPolicySearchFindsTheShownRecordTypeName(t *testing.T) {
	t.Parallel()
	capability := &v1.Capability{Descriptor_: &v1.Descriptor{
		Id: "policy.ceph-osd.osd_config_override", RecordType: "policy.ceph_osd.OsdConfigOverride",
		Policy: &v1.PolicyRef{Name: "ceph-osd", Version: "1.0.0", Handle: "h1"},
	}}
	row := observationRow{
		mode:   policyRows,
		loaded: &client.LoadedPolicy{Handle: "h1"},
		record: &v1.Record{
			Id:    capability.GetDescriptor_().GetId(),
			Value: &v1.Record_Capability{Capability: capability},
		},
	}
	if !row.matches("configoverride") {
		t.Fatal("the shown record type name does not match")
	}
}

// A warning the local compile and the broker both report is listed once.
func TestPolicyWarningsAreListedOnce(t *testing.T) {
	t.Parallel()
	local := []policyProblem{{text: "a.yaml:16:7: /spec/sources/0: budget", warning: true}}
	merged := mergeProblems(local, []policyProblem{
		{text: "a.yaml:16:7: /spec/sources/0: budget", warning: true}, {text: "a.yaml:2:1: other", warning: true},
	})
	if len(merged) != 2 {
		t.Fatalf("got %d problems: %+v", len(merged), merged)
	}
}
