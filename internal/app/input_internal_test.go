package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/omniviewdev/systems-console/internal/config"
	"github.com/omniviewdev/systems-console/internal/session"
	"github.com/omniviewdev/systems-console/internal/sshauth"
)

func testRoot(t *testing.T) *Model {
	t.Helper()
	home := privateTempDir(t)
	settings := config.Default(home)
	model := New(
		&Options{
			Context:    context.Background(),
			Settings:   &settings,
			ConfigPath: filepath.Join(home, "profiles", "config.json"),
		},
	)
	t.Cleanup(model.cancel)
	return model
}

func TestConnectedHostPickerOverlaysReturnToTheirOrigin(t *testing.T) {
	t.Parallel()
	for _, overlay := range []string{"help", "palette"} {
		t.Run(overlay, func(t *testing.T) {
			t.Parallel()
			model := testRoot(t)
			// Modal navigation depends on connection presence, not an RPC.
			model.connection = new(session.Session)
			model.screen = screenHosts
			if overlay == "help" {
				model.key(tea.KeyPressMsg{Code: '?'})
			} else {
				model.key(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
			}
			model.key(tea.KeyPressMsg{Code: tea.KeyEscape})
			if model.screen != screenHosts {
				t.Fatal("overlay resumed a closed native pane instead of its host-picker origin")
			}
		})
	}
}

func TestPaletteAcceptsRealBracketedPaste(t *testing.T) {
	t.Parallel()
	model := testRoot(t)
	model.key(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	model.Update(tea.PasteMsg{Content: "packages"})
	ids := model.paletteIDs()
	if len(ids) != 1 || ids[0].String() != "Packages" {
		t.Fatal("pasted palette query did not select its native destination")
	}
}

func TestInvisibleAuthorityFormCannotPersistTarget(t *testing.T) {
	t.Parallel()
	for _, visible := range []bool{true, false} {
		name := "hidden"
		if visible {
			name = "visible"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			model := testRoot(t)
			model.openForm()
			model.form[fieldName].SetValue("Local proof target")
			model.form[fieldConnection].SetValue("local")
			model.form[fieldProcess].SetValue("yes")
			if !visible {
				model.resize(minWidth-1, defaultHeight)
			}
			command := model.key(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
			if command != nil {
				command()
			}
			_, err := os.Stat(model.configPath)
			switch {
			case visible && err != nil:
				t.Fatalf("visible valid authority form did not save: %v; %s", err, model.err)
			case !visible && !errors.Is(err, os.ErrNotExist):
				t.Fatal("hidden authority form persisted a target without displaying its permissions")
			}
		})
	}
}

func TestCommittedTrustCannotBeReportedAsRejected(t *testing.T) {
	t.Parallel()
	model := testRoot(t)
	model.screen = screenTrust
	unknown := &sshauth.UnknownHostError{KnownHostsPath: filepath.Join(privateTempDir(t), "known_hosts")}
	model.unknown = unknown
	first := model.trustKey("y")
	if first == nil {
		t.Fatal("approval did not enter a committing state")
	}
	model.trustKey("n")
	second := model.trustKey("y")
	if model.screen != screenTrust || model.unknown != unknown || second != nil {
		t.Fatal("pending committed approval was rejected or submitted twice")
	}
}
