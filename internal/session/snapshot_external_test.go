package session_test

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/bootstrap"
	"github.com/omniviewdev/systems-broker/pkg/filesystem"
	"github.com/omniviewdev/systems-broker/pkg/packagecontrol"
	"github.com/omniviewdev/systems-broker/pkg/servicecontrol"

	"github.com/omniviewdev/systems-broker/pkg/sshauth"

	"github.com/omniviewdev/systems-console/internal/config"
	"github.com/omniviewdev/systems-console/internal/session"
)

type gatedPrompter struct {
	prompt  chan sshauth.Prompt
	release chan struct{}
	answer  string
}

func (p *gatedPrompter) Ask(ctx context.Context, prompt sshauth.Prompt) (string, error) {
	select {
	case p.prompt <- prompt:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	select {
	case <-p.release:
		return p.answer, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func TestOpenOwnsAuthorityAcrossAuthenticationPrompt(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX bootstrap command capture; Windows uses a separate encoded input stream")
	}
	const passphrase = "ephemeral-test-passphrase"
	credentials := makeSSHCredentials(t, []byte(passphrase))
	fixture := startSSHFixture(t, credentials, false)
	server := fixtureServer(t, fixture, credentials)
	server.FilesystemRoots = []filesystem.RootGrant{{ID: "view", Path: "/original", ReadContent: false}}
	server.ServiceGrants = []config.ServiceGrant{{
		Manager: "systemd", Scope: "system", Units: []string{"original.service"}, Actions: []string{"start"},
	}}
	server.PackageManagement = packagecontrol.Policy{
		OwnerSocket: "/private/original-owner.sock", AllowCatalogue: true, AllowQueries: true, AllowUpgrades: true,
	}
	originalPackages, err := packagecontrol.EncodePolicy(server.PackageManagement)
	if err != nil {
		t.Fatal(err)
	}
	originalFilesystem, err := filesystem.EncodePolicy(server.FilesystemRoots)
	if err != nil {
		t.Fatal(err)
	}
	originalServices, err := servicecontrol.EncodePolicy([]servicecontrol.Grant{{
		Manager: "systemd", Scope: "system", Units: []string{"original.service"},
		Actions: []v1.ServiceControlAction{v1.ServiceControlAction_SERVICE_CONTROL_ACTION_START},
	}})
	if err != nil {
		t.Fatal(err)
	}
	directory := privateTempDir(t)
	writeRelease(t, directory, []byte("not executed by the capture fixture"))
	settings := config.Settings{ArtifactDir: directory}
	prompter := &gatedPrompter{prompt: make(chan sshauth.Prompt, 1), release: make(chan struct{}), answer: passphrase}
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	result := make(chan error, 1)
	go func() {
		opened, openErr := session.Open(ctx, &settings, &server, prompter)
		if opened != nil {
			_ = opened.Close()
		}
		result <- openErr
	}()
	select {
	case prompt := <-prompter.prompt:
		if prompt.Kind != sshauth.Passphrase {
			t.Fatalf("expected encrypted-key prompt, received %q", prompt.Kind)
		}
	case err = <-result:
		t.Fatalf("Open ended before its authentication prompt: %v", err)
	case <-time.After(transportTimeout(t)):
		t.Fatal("Open did not request the encrypted key passphrase")
	}
	// The prompt establishes that Open has taken its snapshot. Mutations occur
	// before it constructs SDK launch options, not during a concurrent read.
	server.User = "changed-user"
	server.Host = "changed.invalid"
	server.Port = 1
	server.IdentityFiles[0] = filepath.Join(directory, "changed-key")
	server.CertificateFiles[0] = filepath.Join(directory, "changed-certificate")
	server.KnownHostsFiles[0] = filepath.Join(directory, "changed-trust")
	server.FilesystemRoots[0].Path = "/changed"
	server.FilesystemRoots[0].ReadContent = true
	server.ServiceGrants[0].Units[0] = "changed.service"
	server.ServiceGrants[0].Actions[0] = "stop"
	server.ProcessControl = true
	server.PackageManagement = packagecontrol.Policy{}
	settings.ArtifactDir = filepath.Join(directory, "changed-artifacts")
	settings.Manifest = filepath.Join(directory, "changed-manifest")
	close(prompter.release)
	select {
	case command := <-fixture.commands:
		if !strings.Contains(command, originalFilesystem) || !strings.Contains(command, originalServices) ||
			!strings.Contains(command, originalPackages) || !strings.Contains(command, "--package-policy") {
			t.Fatal("launch authority changed while authentication prompt was open")
		}
	case err = <-result:
		t.Fatalf("Open failed before the captured launch: %v", err)
	case <-time.After(transportTimeout(t)):
		t.Fatal("authenticated target did not receive its launch command")
	}
	cancel()
	select {
	case err = <-result:
		_, structured := errors.AsType[*bootstrap.Error](err)
		// Canceled before the launch request left, or after it: then the broker may already run,
		// and the shared transport reports ErrOutcomeUnknown instead of a plain cancellation.
		ended := errors.Is(err, context.Canceled) || errors.Is(err, bootstrap.ErrOutcomeUnknown)
		if !ended || !structured {
			t.Fatalf("cancellation must retain structured bootstrap stage: %v", err)
		}
	case <-time.After(transportTimeout(t)):
		t.Fatal("bootstrap transfer did not stop after cancellation")
	}
	awaitFixture(t, fixture.done, nil, "capture fixture closure")
}
