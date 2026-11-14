package sshconfig_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/omniviewdev/systems-console/internal/config"
	"github.com/omniviewdev/systems-console/internal/sshconfig"
)

func TestResolveJumpOverridesPrecedeExpansion(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "config")
	writeConfig(t, path, `Host jump
 HostName jump.example
 User configured-%p
 Port 2201
 IdentityFile ~/.ssh/%r-%p-key
 CertificateFile ~/.ssh/%r-%p-cert
 IdentityAgent ~/.ssh/%r-%p-agent
 UserKnownHostsFile ~/.ssh/%r-%p-known
 GlobalKnownHostsFile none
 ProxyJump relay-%r:2200
Match user override
 HostKeyAlias override-key
`)
	for _, example := range []struct {
		reference string
		user      string
		port      uint16
	}{
		{"override@jump:2209", "override", 2209},
		{"ssh://override@jump:2209", "override", 2209},
		{"override@jump", "override", 2201},
		{"jump:2209", "configured-2209", 2209},
		{"ssh://jump:2209", "configured-2209", 2209},
	} {
		t.Run(example.reference, func(t *testing.T) {
			t.Parallel()
			server, err := sshconfig.ResolveJump(t.Context(), path, example.reference)
			if err != nil {
				t.Fatal(err)
			}
			assertJumpProfile(t, &server, path, example.user, example.port)
		})
	}
	base, err := sshconfig.Resolve(t.Context(), path, "jump")
	if err != nil || base.User != "configured-2201" || base.Port != 2201 || base.HostKeyAlias != "" {
		t.Fatalf("ordinary Resolve changed: %+v, %v", base, err)
	}
}

func assertJumpProfile(t *testing.T, server *config.Server, path, user string, port uint16) {
	t.Helper()
	if server.Host != "jump.example" || server.User != user || server.Port != port {
		t.Fatalf("jump endpoint = %+v", server)
	}
	if server.Source != path || server.SourceLine != 1 {
		t.Fatalf("jump origin = %s:%d", server.Source, server.SourceLine)
	}
	stem := user + "-" + strconv.Itoa(int(port))
	home := filepath.Join(localUser(t).HomeDir, ".ssh")
	if !slices.Equal(server.IdentityFiles, []string{filepath.Join(home, stem+"-key")}) ||
		!slices.Equal(server.CertificateFiles, []string{filepath.Join(home, stem+"-cert")}) ||
		!slices.Equal(server.KnownHostsFiles, []string{filepath.Join(home, stem+"-known")}) ||
		server.AgentSocket != filepath.Join(home, stem+"-agent") {
		t.Fatalf("overrides did not precede path expansion: %+v", server)
	}
	if !slices.Equal(server.ProxyJump, []string{"relay-" + user + ":2200"}) {
		t.Fatalf("overrides did not precede jump expansion: %v", server.ProxyJump)
	}
	if user == "override" && server.HostKeyAlias != "override-key" {
		t.Fatal("Match user did not see jump override")
	}
	if len(server.FilesystemRoots) != 0 || len(server.ServiceGrants) != 0 || server.ProcessControl {
		t.Fatal("jump import inherited broker authority")
	}
}

func TestResolveJumpRawEndpointUsesWildcardPolicy(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "config")
	writeConfig(t, path, `Host *
 HostName %h.gateway
 User wildcard-%p
 Port 2233
 IdentityFile ~/.ssh/%r-%p-key
 UserKnownHostsFile /custom/%n-known
 GlobalKnownHostsFile none
`)
	server, err := sshconfig.ResolveJump(t.Context(), path, "override@raw.example:2209")
	if err != nil {
		t.Fatal(err)
	}
	if server.Host != "raw.example.gateway" || server.User != "override" || server.Port != 2209 ||
		server.Source != path || server.SourceLine != 0 {
		t.Fatalf("raw jump ignored selected configuration: %+v", server)
	}
	if !slices.Equal(server.KnownHostsFiles, []string{"/custom/raw.example-known"}) ||
		!slices.Equal(
			server.IdentityFiles,
			[]string{filepath.Join(localUser(t).HomeDir, ".ssh", "override-2209-key")},
		) {
		t.Fatalf("raw jump ignored authentication or trust: %+v", server)
	}
	if _, err = sshconfig.Resolve(t.Context(), path, "raw.example"); err == nil {
		t.Fatal("ordinary Resolve must still reject undeclared aliases")
	}
	writeConfig(t, path, "Host *\n StrictHostKeyChecking no\n")
	_, err = sshconfig.ResolveJump(t.Context(), path, "raw.example:2209")
	var incompatibility *sshconfig.IncompatibilityError
	if !errors.As(err, &incompatibility) || incompatibility.Directive != "stricthostkeychecking" {
		t.Fatalf("raw jump bypassed wildcard trust restriction: %v", err)
	}
}

func TestResolveJumpRejectsUnsafeReferences(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "config")
	writeConfig(t, path, "Host jump\n")
	for _, reference := range []string{
		"ssh://bob:secret-password@jump:22",
		"ssh://bob@jump/path",
		"ssh://bob@jump?query=value",
		"ssh://bob@jump?",
		"ssh://bob@jump#fragment",
		"ssh://bob@jump#",
		"ssh://bob@jump:",
		"jump:0",
		"jump:65536",
		"jump:invalid",
		"[::1",
		"one,two",
		"bad\x1bhost:22",
	} {
		t.Run(reference, func(t *testing.T) {
			t.Parallel()
			_, err := sshconfig.ResolveJump(t.Context(), path, reference)
			if err == nil {
				t.Fatal("unsafe jump reference was accepted")
			}
			if strings.Contains(err.Error(), "secret-password") {
				t.Fatal("jump error exposed a URI password")
			}
		})
	}
	if _, err := sshconfig.ResolveJump(t.Context(), path+"-missing", "jump:22"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("explicit missing jump configuration = %v", err)
	}
}
