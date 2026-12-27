package session_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/omniviewdev/systems-console/internal/config"
	"github.com/omniviewdev/systems-console/internal/session"
)

// A broker that exits before the handshake, as an older broker does for a launch option it does not know,
// must not be reported as a bare EOF: the error names the options and the likely cause.
func TestBrokerThatExitsBeforeTheHandshakeIsNamedAsPossiblyTooOld(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the exiting broker is a POSIX script")
	}
	broker := filepath.Join(t.TempDir(), "broker")
	script := "#!/bin/sh\necho 'flag provided but not defined: -allow-drive-topology' >&2\nexit 2\n"
	if err := os.WriteFile(broker, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	server := config.Server{
		ID: "local", Name: "Local", Local: true, Broker: broker, DriveTopology: true, EnclosureQueries: true,
	}
	var err error
	// A script written while another test forks can fail with "text file busy"; retry that harness race.
	for range launchAttempts {
		var opened *session.Session
		if opened, err = session.Open(t.Context(), &config.Settings{}, &server, nil); opened != nil {
			_ = opened.Close()
			t.Fatal("a broker that exited was opened")
		}
		if err != nil && !strings.Contains(err.Error(), "text file busy") {
			break
		}
	}
	text := err.Error()
	for _, want := range []string{
		"exited before the handshake", "may be older", "--allow-drive-topology",
		"--allow-enclosure-queries",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("error %q does not say %q", text, want)
		}
	}
}
