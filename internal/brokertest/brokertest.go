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

// Binary builds the broker at the version pinned in go.mod, or at its replacement in an active Go
// workspace, into the test's temporary directory and returns its path, for tests that launch it
// through a console session. It skips on short runs and on Windows.
func Binary(t *testing.T) string {
	t.Helper()
	if testing.Short() || runtime.GOOS == "windows" {
		t.Skip("builds and launches the real broker")
	}
	// Locate the broker module the console itself builds against: the version
	// pinned in go.mod, or the replacement of a workspace such as the broker's
	// compatibility job. Forcing GOWORK=off here would name a module that is not
	// in the cache, and test the console against a broker it was not built with.
	listing := exec.CommandContext(t.Context(), "go", "list", "-mod=readonly", "-m", "-f", "{{.Dir}}", brokerModule)
	directory, err := listing.Output()
	if err != nil {
		t.Fatalf("locating the pinned broker module: %v", err)
	}
	source := strings.TrimSpace(string(directory))
	if source == "" {
		t.Fatalf("locating the pinned broker module: %s has no source directory; run go mod download", brokerModule)
	}
	// The broker builds as its own module, with its own go.mod and go.sum.
	environment := append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=readonly", "CGO_ENABLED=0")
	binary := filepath.Join(t.TempDir(), "broker")
	build := exec.CommandContext(t.Context(), "go", "build", "-trimpath", "-o", binary, "./cmd/broker")
	build.Dir, build.Env = source, environment
	if output, buildErr := build.CombinedOutput(); buildErr != nil {
		t.Fatalf("building the pinned broker: %v\n%s", buildErr, output)
	}
	return binary
}
