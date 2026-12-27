package session_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/omniviewdev/systems-console/internal/config"
	"github.com/omniviewdev/systems-console/internal/session"
	"github.com/omniviewdev/systems-console/internal/sshauth"
)

func TestNestedJumpRoutesCannotEvadeHopBoundOrCycleCheck(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		text string
		want string
	}{
		{
			name: "nested-five-hop-route",
			text: "Host first\n ProxyJump second\nHost second\n ProxyJump third\n" +
				"Host third\n ProxyJump fourth\nHost fourth\n ProxyJump fifth\nHost fifth\n HostName 127.0.0.1\n",
			want: "at most 4 total hops",
		},
		{
			name: "nested-cycle",
			text: "Host first\n ProxyJump second\nHost second\n ProxyJump first\n",
			want: "configuration cycle",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			directory := privateTempDir(t)
			writeRelease(t, directory, []byte("must never launch"))
			path := filepath.Join(directory, "ssh_config")
			if err := os.WriteFile(path, []byte(test.text), 0o600); err != nil {
				t.Fatal(err)
			}
			settings := config.Settings{ArtifactDir: directory, SSHConfig: path}
			server := config.Server{Host: "127.0.0.1", User: "test", Port: 1, ProxyJump: []string{"first"}}
			opened, err := session.Open(t.Context(), &settings, &server, nil)
			if opened != nil || err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("unsafe nested route: session=%v error=%v", opened, err)
			}
		})
	}
}

func TestJumpCannotBorrowTargetHostTrust(t *testing.T) {
	t.Parallel()
	credentials := makeSSHCredentials(t, nil)
	fixture := startSSHFixture(t, credentials, false)
	server := fixtureServer(t, fixture, credentials)
	untrusted := makeSSHCredentials(t, nil)
	wrongTrust := filepath.Join(privateTempDir(t), "jump_known_hosts")
	line := knownhosts.Line([]string{fixture.listener.Addr().String()}, untrusted.signer.PublicKey()) + "\n"
	if err := os.WriteFile(wrongTrust, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	jump := server
	jump.KnownHostsFiles = []string{wrongTrust}
	directory := privateTempDir(t)
	writeRelease(t, directory, []byte("must never deploy through an untrusted hop"))
	settings := config.Settings{ArtifactDir: directory, SSHConfig: writeJumpConfig(t, &jump)}
	server.ProxyJump = []string{"first"}
	opened, err := session.Open(t.Context(), &settings, &server, nil)
	if opened != nil || err == nil {
		t.Fatalf("hop host-key mismatch must stop before target: session=%v error=%v", opened, err)
	}
	if _, unknown := errors.AsType[*sshauth.UnknownHostError](err); unknown {
		t.Fatalf("mismatched hop key must not be enrollable as unknown: %v", err)
	}
	if !strings.Contains(err.Error(), "ProxyJump") {
		t.Fatalf("hop failure lost route identity: %v", err)
	}
	awaitFixture(t, fixture.done, nil, "mismatched hop transport closure")
}
