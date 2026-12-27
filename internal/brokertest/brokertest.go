// Package brokertest builds and starts the real pinned broker for end-to-end tests.
// It is test support: production code must not import it.
package brokertest

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/omniviewdev/systems-broker/pkg/client"
)

const brokerModule = "github.com/omniviewdev/systems-broker"

// Start builds the broker at the version pinned in go.mod, launches it as a local child with the
// given launch options, and closes it when the test ends. It skips on short runs and on Windows.
func Start(t *testing.T, options *client.LocalOptions) *client.Client {
	t.Helper()
	broker, err := client.Local(t.Context(), Binary(t), options)
	if err != nil {
		t.Fatalf("starting the pinned broker: %v", err)
	}
	t.Cleanup(func() { _ = broker.Close() })
	return broker
}

// Binary builds the broker at the version pinned in go.mod into the test's temporary directory and
// returns its path, for tests that launch it through a console session. It skips on short runs and
// on Windows.
func Binary(t *testing.T) string {
	t.Helper()
	if testing.Short() || runtime.GOOS == "windows" {
		t.Skip("builds and launches the real broker")
	}
	environment := append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=readonly", "CGO_ENABLED=0")
	listing := exec.CommandContext(t.Context(), "go", "list", "-m", "-f", "{{.Dir}}", brokerModule)
	listing.Env = environment
	directory, err := listing.Output()
	if err != nil {
		t.Fatalf("locating the pinned broker module: %v", err)
	}
	binary := filepath.Join(t.TempDir(), "broker")
	build := exec.CommandContext(t.Context(), "go", "build", "-trimpath", "-o", binary, "./cmd/broker")
	build.Dir, build.Env = strings.TrimSpace(string(directory)), environment
	if output, buildErr := build.CombinedOutput(); buildErr != nil {
		t.Fatalf("building the pinned broker: %v\n%s", buildErr, output)
	}
	return binary
}
