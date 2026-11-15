package app

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/omniviewdev/systems-broker/pkg/filesystem"
)

func TestNewFormResetsFilesystemObservationConsent(t *testing.T) {
	t.Parallel()
	model := testRoot(t)
	model.openForm()
	if model.form[fieldRead].Value() != "no" || model.form[fieldObserve].Value() != "no" {
		t.Fatal("new form inferred filesystem consent")
	}
	model.form[fieldObserve].SetValue("yes")
	model.formKey(tea.KeyPressMsg{Code: tea.KeyEscape})
	model.openForm()
	if model.form[fieldObserve].Value() != "no" {
		t.Fatal("new form retained abandoned observation consent")
	}
	model.form[fieldName].SetValue("Local fixture")
	model.form[fieldConnection].SetValue("local")
	server, err := model.formServer()
	if err != nil {
		t.Fatal(err)
	}
	if len(server.FilesystemRoots) != 0 {
		t.Fatal("rootless form inferred local filesystem authority")
	}
}

func TestFormFilesystemConsentIsIndependent(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		read    bool
		observe bool
	}{
		{name: "metadata only"},
		{name: "content only", read: true},
		{name: "observation only", observe: true},
		{name: "content and observation", read: true, observe: true},
	}
	for _, connection := range []string{"local", "ssh"} {
		for _, test := range cases {
			t.Run(connection+"/"+test.name, func(t *testing.T) {
				t.Parallel()
				checkFormFilesystemConsent(t, connection, test.read, test.observe)
			})
		}
	}
}

func checkFormFilesystemConsent(t *testing.T, connection string, content, observe bool) {
	t.Helper()
	model := testRoot(t)
	model.openForm()
	model.form[fieldName].SetValue("Explicit consent fixture")
	model.form[fieldConnection].SetValue(connection)
	model.form[fieldHost].SetValue("fixture.invalid")
	root := t.TempDir()
	model.form[fieldRoot].SetValue(root)
	if content {
		model.form[fieldRead].SetValue("yes")
	}
	if observe {
		model.form[fieldObserve].SetValue("yes")
	}
	server, err := model.formServer()
	if err != nil {
		t.Fatal(err)
	}
	if len(server.FilesystemRoots) != 1 {
		t.Fatal("form changed the explicit root set")
	}
	want := filesystem.RootGrant{ID: "browse", Path: root, ReadContent: content, ObserveMetadata: observe}
	if got := server.FilesystemRoots[0]; got != want {
		t.Fatalf("form inferred or lost consent: got %+v, want %+v", got, want)
	}
	if len(model.settings.Servers) != 0 {
		t.Fatal("form projection mutated saved settings")
	}
}

func TestFormObservationRequiresExactConsentAndRoot(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		value string
		want  string
		root  bool
	}{
		{name: "missing root", value: "yes", want: "requires an explicit native root"},
		{name: "empty", root: true, want: "must be yes or no"},
		{name: "boolean spelling", value: "true", root: true, want: "must be yes or no"},
		{name: "uppercase", value: "YES", root: true, want: "must be yes or no"},
		{name: "padded consent", value: "yes ", root: true, want: "must be yes or no"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			model := testRoot(t)
			model.openForm()
			model.form[fieldName].SetValue("Local fixture")
			model.form[fieldConnection].SetValue("local")
			model.form[fieldObserve].SetValue(test.value)
			if test.root {
				model.form[fieldRoot].SetValue(t.TempDir())
			}
			if _, err := model.formServer(); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("form accepted absent or ambiguous observation consent: %v", err)
			}
		})
	}
}

func TestFormObservationConsentIsKeyboardReachableAndVisible(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{60, 18}, {80, 24}, {120, 40}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			t.Parallel()
			model := testRoot(t)
			model.resize(size[0], size[1])
			model.openForm()
			for range fieldObserve {
				model.formKey(tea.KeyPressMsg{Code: tea.KeyTab})
			}
			if model.field != fieldObserve || !model.form[fieldObserve].Focused() {
				t.Fatal("Tab did not reach root observation consent")
			}
			if !strings.Contains(model.formView(), "Allow metadata observation: yes or no") {
				t.Fatal("focused form hid or clipped observation consent")
			}
		})
	}
}
