package session_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/omniviewdev/systems-broker/pkg/bootstrap"

	"github.com/omniviewdev/systems-console/internal/config"
	"github.com/omniviewdev/systems-console/internal/session"
)

func TestMissingArtifactsExplainConfigurationWithoutDialing(t *testing.T) {
	t.Parallel()
	settings := config.Settings{ArtifactDir: filepath.Join(privateTempDir(t), "missing")}
	server := config.Server{Host: "127.0.0.1", User: "test", Port: 1}
	opened, err := session.Open(t.Context(), &settings, &server, nil)
	if opened != nil || !errors.Is(err, os.ErrNotExist) || !strings.Contains(err.Error(), "artifact_dir/manifest") {
		t.Fatalf("missing release must identify configuration, not attempt SSH: session=%v error=%v", opened, err)
	}
}

func TestManifestReadIsBoundedBeforeParsing(t *testing.T) {
	t.Parallel()
	const oversizedManifestBytes = (1 << 20) + 1
	directory := privateTempDir(t)
	manifest, err := os.Create(filepath.Join(directory, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err = manifest.Truncate(oversizedManifestBytes); err != nil {
		t.Fatal(err)
	}
	if err = manifest.Close(); err != nil {
		t.Fatal(err)
	}
	settings := config.Settings{ArtifactDir: directory}
	server := config.Server{Local: true}
	opened, err := session.Open(t.Context(), &settings, &server, nil)
	if opened != nil || err == nil || !strings.Contains(err.Error(), "at most one MiB") {
		t.Fatalf("oversized manifest: session=%v error=%v", opened, err)
	}
}

func TestLocalArtifactIntegrityStopsExecution(t *testing.T) {
	t.Parallel()
	directory := privateTempDir(t)
	artifact := writeRelease(t, directory, []byte("this is not an executable"))
	artifact.SHA256 = strings.Repeat("0", hex.EncodedLen(sha256.Size))
	writeReleaseManifest(t, directory, artifact)
	settings := config.Settings{ArtifactDir: directory}
	server := config.Server{Local: true}
	opened, err := session.Open(t.Context(), &settings, &server, nil)
	if opened != nil || err == nil || !strings.Contains(err.Error(), "SHA256 mismatch") {
		t.Fatalf("corrupt native artifact must not execute: session=%v error=%v", opened, err)
	}
}

func TestNativeArtifactNeverFallsBackToDifferentArchitecture(t *testing.T) {
	t.Parallel()
	directory := privateTempDir(t)
	artifact := writeRelease(t, directory, []byte("other architecture"))
	artifact.Arch = "amd64"
	if runtime.GOARCH == artifact.Arch {
		artifact.Arch = "arm64"
	}
	writeReleaseManifest(t, directory, artifact)
	settings := config.Settings{Manifest: filepath.Join(directory, "manifest.json")}
	server := config.Server{Local: true}
	opened, err := session.Open(t.Context(), &settings, &server, nil)
	if opened != nil || err == nil || !strings.Contains(err.Error(), "no native broker artifact") {
		t.Fatalf("wrong architecture must not execute: session=%v error=%v", opened, err)
	}
}

func TestServerLocalOverrideWinsWithoutConsultingManifest(t *testing.T) {
	t.Parallel()
	directory := privateTempDir(t)
	settings := config.Settings{
		LocalBroker: filepath.Join(directory, "settings-broker"),
		ArtifactDir: filepath.Join(directory, "missing-release"),
	}
	server := config.Server{Local: true, Broker: filepath.Join(directory, "profile-broker")}
	opened, err := session.Open(t.Context(), &settings, &server, nil)
	if opened != nil || !errors.Is(err, os.ErrNotExist) || !strings.Contains(err.Error(), server.Broker) {
		t.Fatalf("explicit profile executable must win: session=%v error=%v", opened, err)
	}
}

func TestServiceActionRequiresExactKnownName(t *testing.T) {
	t.Parallel()
	settings := config.Settings{ArtifactDir: filepath.Join(privateTempDir(t), "missing")}
	server := config.Server{Local: true, ServiceGrants: []config.ServiceGrant{{
		Manager: "systemd", Scope: "system", Units: []string{"example.service"}, Actions: []string{"Restart"},
	}}}
	opened, err := session.Open(t.Context(), &settings, &server, nil)
	if opened != nil || err == nil || !strings.Contains(err.Error(), `unknown service action "Restart"`) {
		t.Fatalf("authority must not normalize or ignore unknown actions: session=%v error=%v", opened, err)
	}
}

func TestCanceledOpenDoesNotReadArtifacts(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	settings := config.Settings{ArtifactDir: filepath.Join(privateTempDir(t), "missing")}
	server := config.Server{Local: true}
	opened, err := session.Open(ctx, &settings, &server, nil)
	if opened != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Open: session=%v error=%v", opened, err)
	}
}

func TestProxyJumpLimitFailsBeforeArtifactsOrAuthentication(t *testing.T) {
	t.Parallel()
	settings := config.Settings{ArtifactDir: filepath.Join(privateTempDir(t), "missing")}
	server := config.Server{
		Host: "127.0.0.1", Port: 1, ProxyJump: []string{"first", "second", "third", "fourth", "fifth"},
	}
	opened, err := session.Open(t.Context(), &settings, &server, nil)
	if opened != nil || err == nil || !strings.Contains(err.Error(), "at most 4 hops") {
		t.Fatalf("unbounded jump chain: session=%v error=%v", opened, err)
	}
}

func writeRelease(t *testing.T, directory string, payload []byte) *bootstrap.Artifact {
	t.Helper()
	artifact := &bootstrap.Artifact{
		Name: "broker-test", Platform: runtime.GOOS, Arch: runtime.GOARCH, Version: "test",
		Size: int64(len(payload)), Protocol: bootstrap.ProtocolRange{Min: 1, Max: 1},
	}
	hash := sha256.Sum256(payload)
	artifact.SHA256 = hex.EncodeToString(hash[:])
	if err := os.WriteFile(filepath.Join(directory, artifact.Name), payload, 0o600); err != nil {
		t.Fatal(err)
	}
	writeReleaseManifest(t, directory, artifact)
	return artifact
}

func writeReleaseManifest(t *testing.T, directory string, artifact *bootstrap.Artifact) {
	t.Helper()
	manifest := bootstrap.Manifest{SchemaVersion: 1, Artifacts: []bootstrap.Artifact{*artifact}}
	data, err := json.Marshal(&manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(directory, "manifest.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}
