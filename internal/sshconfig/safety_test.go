package sshconfig_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/omniviewdev/systems-console/internal/sshconfig"
)

func TestIncompatibleSettingsNeverRunCommands(t *testing.T) {
	t.Parallel()
	for _, setting := range []struct {
		name string
		text string
	}{
		{"match-exec", "Match exec %q\n User command-user"},
		{"match-partial", "Match originalhost target exec %q\n User command-user"},
		{"match-final", "Match final all\n User final-user"},
		{"proxy-command", "ProxyCommand %q"},
		{"known-hosts-command", "KnownHostsCommand %q"},
		{"local-command", "LocalCommand %q"},
		{"remote-command", "RemoteCommand %q"},
		{"unsafe-trust", "StrictHostKeyChecking no"},
		{"accept-new-trust", "StrictHostKeyChecking accept-new"},
		{"null-trust", "UserKnownHostsFile /dev/null"},
		{"no-trust", "UserKnownHostsFile none\n GlobalKnownHostsFile none"},
		{"host-algorithms", "HostKeyAlgorithms ssh-ed25519"},
		{"user-algorithms", "PubkeyAcceptedAlgorithms -ssh-rsa"},
		{"ca-algorithms", "CASignatureAlgorithms ssh-ed25519"},
		{"revocation", "RevokedHostKeys ~/.ssh/revoked"},
		{"dns-trust", "VerifyHostKeyDNS yes"},
		{"canonicalization", "CanonicalizeHostname yes"},
		{"agent-forwarding", "ForwardAgent yes"},
		{"environment", "IdentityFile ${UNSELECTED_SSH_ENV}/key"},
		{"other-user-home", "IdentityFile ~somebody-else/.ssh/key"},
		{"connection-hash", "IdentityFile ~/.ssh/%%C"},
		{"environment-agent", "IdentityAgent SSH_AUTH_SOCK"},
		{"unknown-security", "FutureTrustRestriction strict"},
	} {
		t.Run(setting.name, func(t *testing.T) {
			t.Parallel()
			directory := t.TempDir()
			path := filepath.Join(directory, "config")
			marker := filepath.Join(directory, "MUST_NOT_EXIST")
			text := setting.text
			if strings.Contains(text, "%q") {
				text = fmt.Sprintf(text, "touch "+marker)
			} else {
				text = strings.ReplaceAll(text, "%%", "%")
			}
			writeConfig(t, path, "Host target\n "+text+"\n")
			hosts, err := sshconfig.Discover(t.Context(), path)
			if err != nil {
				t.Fatal(err)
			}
			if len(hosts) != 1 || hosts[0].Warning == "" {
				t.Fatalf("discovery must preserve incompatible alias with a warning: %+v", hosts)
			}
			_, err = sshconfig.Resolve(t.Context(), path, "target")
			var incompatibility *sshconfig.IncompatibilityError
			if !errors.As(err, &incompatibility) {
				t.Fatalf("expected precise incompatibility, got %v", err)
			}
			if incompatibility.Source != path || incompatibility.Line < 2 || incompatibility.Directive == "" {
				t.Fatalf("incompatibility has no source: %+v", incompatibility)
			}
			assertAbsent(t, marker)
		})
	}
}

func TestUnmatchedAndShadowedCommands(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	path := filepath.Join(directory, "config")
	marker := filepath.Join(directory, "MUST_NOT_EXIST")
	included := filepath.Join(directory, "unmatched.conf")
	writeConfig(t, included, fmt.Sprintf("ProxyCommand %q\n", "touch "+marker))
	writeConfig(t, path, fmt.Sprintf(`Host unrelated
 Include %q
Host target
 User bob
 StrictHostKeyChecking yes
 StrictHostKeyChecking no
 ProxyJump gate@bastion:2222
 ProxyCommand %q
 KnownHostsCommand none
 LogLevel DEBUG3
 FingerprintHash sha256
Match originalhost unrelated exec %q
 Port 2201
Match user BOB
 Port 2202
Match host target originalhost target user bob
 Port 2203
Host *
 Port 2299
`, included, "touch "+marker, "touch "+marker))
	server, err := sshconfig.Resolve(t.Context(), path, "target")
	if err != nil {
		t.Fatal(err)
	}
	if server.Port != 2203 || !slices.Equal(server.ProxyJump, []string{"gate@bastion:2222"}) {
		t.Fatalf("static Match or first-value precedence = %+v", server)
	}
	assertAbsent(t, marker)
}

func TestDisabledIdentityAndTrustClasses(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "config")
	writeConfig(t, path, `Host target
 IdentityAgent none
 IdentityFile none
 CertificateFile none
 IdentitiesOnly yes
 ProxyJump none
 UserKnownHostsFile none
 GlobalKnownHostsFile /custom/global-known-hosts
`)
	server, err := sshconfig.Resolve(t.Context(), path, "target")
	if err != nil {
		t.Fatal(err)
	}
	if server.AgentSocket != "none" || !slices.Equal(server.IdentityFiles, []string{"none"}) ||
		!slices.Equal(server.CertificateFiles, []string{"none"}) || len(server.ProxyJump) != 0 {
		t.Fatalf("explicit disables were lost: %+v", server)
	}
	if !slices.Equal(server.KnownHostsFiles, []string{"/custom/global-known-hosts"}) {
		t.Fatalf("disabled user trust fell back to defaults: %v", server.KnownHostsFiles)
	}
}

func TestMalformedAndControlCharacters(t *testing.T) {
	t.Parallel()
	for _, example := range []struct {
		name string
		text string
	}{
		{"quote", "Host target\n IdentityFile \"unterminated\n"},
		{"escape", "Host target\n IdentityFile trailing\\"},
		{"empty-include", "Host target\n Include\n"},
		{"quoted-empty-include", "Host target\n Include \"\"\n"},
		{"bad-glob", "Host target\n Include /does-not-exist/[broken\n"},
		{"missing-include", "Host target\n Include /does-not-exist/systems-console-test.conf\n"},
		{"nul", "Host tar\x00get\n"},
		{"escape-control", "Host target\n HostName bad\x1bhost\n"},
		{"quoted-tab", "Host target\n IdentityFile \"bad\tkey\"\n"},
		{"comment-control", "Host target\n # bad\x1bcomment\n"},
		{"bidi", "Host tar\u202eget\n"},
		{"invalid-utf8", "Host tar\xffget\n"},
		{"double-equals", "HostName ==bad\nHost target\n"},
	} {
		t.Run(example.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "config")
			writeConfig(t, path, example.text)
			if _, err := sshconfig.Discover(t.Context(), path); err == nil {
				t.Fatal("malformed configuration was silently discarded")
			}
		})
	}
	path := filepath.Join(t.TempDir(), "config")
	writeConfig(t, path, "Host target\r\n HostName target.example # comment\r\n")
	if _, err := sshconfig.Resolve(t.Context(), path, "target"); err != nil {
		t.Fatalf("CRLF configuration must work: %v", err)
	}
	for _, alias := range []string{"bad\nname", "bad\x00name", "bad\x1bname"} {
		if _, err := sshconfig.Resolve(t.Context(), path, alias); err == nil {
			t.Fatalf("invalid alias %q was accepted", alias)
		}
	}
	if _, err := sshconfig.Discover(t.Context(), path+"\n"); err == nil {
		t.Fatal("control character in configuration path was accepted")
	}
}

func TestCancellation(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	path := filepath.Join(t.TempDir(), "config")
	writeConfig(t, path, "Host target\n")
	if _, err := sshconfig.Discover(ctx, path); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled discovery = %v", err)
	}
	if _, err := sshconfig.Resolve(ctx, path, "target"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled resolve = %v", err)
	}
}

func assertAbsent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("local command marker exists or cannot be inspected: %v", err)
	}
}
