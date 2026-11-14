package sshconfig_test

import (
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/omniviewdev/systems-console/internal/config"
	"github.com/omniviewdev/systems-console/internal/sshconfig"
)

func TestDiscoverResolve(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	path := filepath.Join(directory, "config")
	parts := filepath.Join(directory, "parts", "*.conf")
	writeConfig(t, filepath.Join(directory, "parts", "b.conf"),
		"IdentityFile ~/.ssh/b-%r\nCertificateFile ~/.ssh/b-cert.pub\nPort 2299\n")
	writeConfig(t, filepath.Join(directory, "parts", "a.conf"),
		"IdentityFile ~/.ssh/a-%h-%p\nCertificateFile \"~/.ssh/a cert.pub\"\n")
	writeConfig(t, path, fmt.Sprintf(`User first-user
# Origins refer to the literal Host declaration.
Host prod peer
  HostName %%h.internal
  User ignored-user
  Port = 2200
  IdentityFile ~/.ssh/root-first
  CertificateFile ~/.ssh/root-cert.pub
  Include %q
  IdentityFile ~/.ssh/%%n-last
  IdentityAgent ~/.ssh/agent-%%n
  IdentitiesOnly yes
  UserKnownHostsFile ~/.ssh/%%n-trust
  GlobalKnownHostsFile %q
  HostKeyAlias trusted-prod
  ProxyJump gate@jump.example:2222,ssh://relay@other.example:2201
  StrictHostKeyChecking yes
  LogLevel DEBUG3
Host other
  HostName other.internal
Host * !excluded
  User ignored-default
  Port 2298
  IdentityFile ~/.ssh/default-key
`, parts, filepath.Join(directory, "global trust")))

	hosts, err := sshconfig.Discover(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	aliases := make([]string, len(hosts))
	for index := range hosts {
		aliases[index] = hosts[index].Alias
		if hosts[index].Warning != "" {
			t.Fatalf("unexpected warning for %s: %s", hosts[index].Alias, hosts[index].Warning)
		}
	}
	if !slices.Equal(aliases, []string{"prod", "peer", "other"}) {
		t.Fatalf("aliases = %v", aliases)
	}
	if hosts[0].Source != path || hosts[0].Line != 3 {
		t.Fatalf("discovery origin = %+v", hosts[0])
	}
	server, err := sshconfig.Resolve(t.Context(), path, "prod")
	if err != nil {
		t.Fatal(err)
	}
	if server.Name != "prod" || server.Host != "prod.internal" || server.User != "first-user" || server.Port != 2200 {
		t.Fatalf("resolved endpoint = %+v", server)
	}
	if server.Source != path || server.SourceLine != 3 {
		t.Fatalf("resolved origin = %s:%d", server.Source, server.SourceLine)
	}
	assertImportedAuthentication(t, &server, directory)
	if len(server.FilesystemRoots) != 0 || len(server.ServiceGrants) != 0 || server.ProcessControl || server.Local {
		t.Fatal("SSH import inherited broker authority")
	}
	if !strings.HasPrefix(server.ID, "ssh-") || len(server.ID) != 36 {
		t.Fatalf("stable ID = %q", server.ID)
	}
	again, err := sshconfig.Resolve(t.Context(), path, "prod")
	if err != nil || again.ID != server.ID {
		t.Fatalf("stable ID changed: %q, %v", again.ID, err)
	}
}

func assertImportedAuthentication(t *testing.T, server *config.Server, directory string) {
	t.Helper()
	home := localUser(t).HomeDir
	wantIdentities := []string{
		filepath.Join(home, ".ssh", "root-first"),
		filepath.Join(home, ".ssh", "a-prod.internal-2200"),
		filepath.Join(home, ".ssh", "b-first-user"),
		filepath.Join(home, ".ssh", "prod-last"),
		filepath.Join(home, ".ssh", "default-key"),
	}
	if !slices.Equal(server.IdentityFiles, wantIdentities) {
		t.Fatalf("identity order = %v, want %v", server.IdentityFiles, wantIdentities)
	}
	wantCertificates := []string{
		filepath.Join(home, ".ssh", "root-cert.pub"),
		filepath.Join(home, ".ssh", "a cert.pub"),
		filepath.Join(home, ".ssh", "b-cert.pub"),
	}
	if !slices.Equal(server.CertificateFiles, wantCertificates) {
		t.Fatalf("certificate order = %v", server.CertificateFiles)
	}
	if !slices.Equal(server.KnownHostsFiles, []string{
		filepath.Join(home, ".ssh", "prod-trust"), filepath.Join(directory, "global trust"),
	}) {
		t.Fatalf("known-hosts files = %v", server.KnownHostsFiles)
	}
	if server.AgentSocket != filepath.Join(home, ".ssh", "agent-prod") || !server.IdentitiesOnly {
		t.Fatalf("agent settings = %q, %t", server.AgentSocket, server.IdentitiesOnly)
	}
	if server.HostKeyAlias != "trusted-prod" || !slices.Equal(server.ProxyJump, []string{
		"gate@jump.example:2222", "ssh://relay@other.example:2201",
	}) {
		t.Fatalf("trust alias or jumps = %q, %v", server.HostKeyAlias, server.ProxyJump)
	}
}

func TestDiscoveryIncludeOriginsAndContext(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	path := filepath.Join(directory, "config")
	first := filepath.Join(directory, "inventory", "a.conf")
	second := filepath.Join(directory, "inventory", "b.conf")
	writeConfig(t, second, "# second file\nHost second\n  Port 2202\n")
	writeConfig(t, first, "# first file\nHost first alias\n  Port 2201\n")
	conditional := filepath.Join(directory, "conditional.conf")
	writeConfig(t, conditional, "User included-user\nIdentityFile ~/.ssh/included\n")
	writeConfig(t, path, fmt.Sprintf("Include %q\nHost selected\n Include %q\nHost *\n User fallback\n",
		filepath.Join(directory, "inventory", "*.conf"), conditional))
	hosts, err := sshconfig.Discover(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"first", "alias", "second", "selected"}
	if len(hosts) != len(want) {
		t.Fatalf("hosts = %+v", hosts)
	}
	for index, name := range want {
		if hosts[index].Alias != name {
			t.Fatalf("host order = %+v", hosts)
		}
	}
	for _, name := range []string{"first", "alias"} {
		server, resolveErr := sshconfig.Resolve(t.Context(), path, name)
		if resolveErr != nil {
			t.Fatal(resolveErr)
		}
		if server.Source != first || server.SourceLine != 2 || server.Port != 2201 || server.User != "fallback" {
			t.Fatalf("included profile = %+v", server)
		}
		if len(server.IdentityFiles) != 0 {
			t.Fatal("inactive Include leaked identity configuration")
		}
	}
	selected, err := sshconfig.Resolve(t.Context(), path, "selected")
	if err != nil || selected.User != "included-user" || len(selected.IdentityFiles) != 1 {
		t.Fatalf("conditional Include = %+v, %v", selected, err)
	}
}

func TestHostPatterns(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "config")
	writeConfig(t, path, `Host web? !web9
  Port 2201
Host web*
  User star-user
Host web web1 web12 web9
  HostName %h.example
Host ghost !ghost
  User unreachable
Host !negative wild* wild?
  User wildcard-only
`)
	hosts, err := sshconfig.Discover(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	if len(hosts) != 4 {
		t.Fatalf("literal aliases = %+v", hosts)
	}
	for _, target := range []struct {
		name string
		port uint16
	}{{"web", 22}, {"web1", 2201}, {"web12", 22}, {"web9", 22}} {
		t.Run(target.name, func(t *testing.T) {
			t.Parallel()
			server, resolveErr := sshconfig.Resolve(t.Context(), path, target.name)
			if resolveErr != nil {
				t.Fatal(resolveErr)
			}
			if server.Port != target.port || server.User != "star-user" {
				t.Fatalf("pattern resolution = %+v", server)
			}
		})
	}
}

func TestMissingAndUnknownTargets(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "config")
	hosts, err := sshconfig.Discover(t.Context(), path)
	if err != nil || len(hosts) != 0 {
		t.Fatalf("missing discovery = %v, %v", hosts, err)
	}
	if _, err = sshconfig.Resolve(t.Context(), path, "unknown"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing explicit resolve = %v", err)
	}
	writeConfig(t, path, "Host *\n User wildcard-user\nHost known\n HostName known.example\n")
	if _, err = sshconfig.Resolve(
		t.Context(),
		path,
		"unknown",
	); err == nil ||
		!strings.Contains(err.Error(), "not explicitly declared") {
		t.Fatalf("unknown explicit resolve = %v", err)
	}
}

func TestIncludePreservesCallerAndPerFileContext(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	path := filepath.Join(directory, "config")
	writeConfig(t, filepath.Join(directory, "parts", "a.conf"), "Host unrelated\n User ignored\n")
	writeConfig(t, filepath.Join(directory, "parts", "b.conf"),
		"IdentityFile ~/.ssh/per-file\nMatch originalhost unrelated\n User ignored\n")
	writeConfig(t, path, fmt.Sprintf("Host target\n Include %q\n User parent-user\n Port 2200\n",
		filepath.Join(directory, "parts", "*.conf")))
	server, err := sshconfig.Resolve(t.Context(), path, "target")
	if err != nil {
		t.Fatal(err)
	}
	if server.User != "parent-user" || server.Port != 2200 || !slices.Equal(server.IdentityFiles, []string{
		filepath.Join(localUser(t).HomeDir, ".ssh", "per-file"),
	}) {
		t.Fatalf("Include changed caller or next file context: %+v", server)
	}
}

func TestLiteralAliasCaseAndRepeatedOrigin(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	path := filepath.Join(directory, "config")
	content := "Host Target target\n User first\nHost Target\n User second\n Port 2203\n"
	writeConfig(t, path, content)
	upper, err := sshconfig.Resolve(t.Context(), path, "Target")
	if err != nil {
		t.Fatal(err)
	}
	lower, err := sshconfig.Resolve(t.Context(), path, "target")
	if err != nil {
		t.Fatal(err)
	}
	if upper.SourceLine != 1 || upper.User != "first" || upper.Port != 2203 || lower.Port != 22 {
		t.Fatalf("literal precedence = %+v, %+v", upper, lower)
	}
	if upper.ID == lower.ID {
		t.Fatal("different aliases share a stable ID")
	}
	if _, err = sshconfig.Resolve(t.Context(), path, "TARGET"); err == nil {
		t.Fatal("case-sensitive literal alias was changed")
	}
	otherPath := filepath.Join(directory, "other-config")
	writeConfig(t, otherPath, content)
	other, err := sshconfig.Resolve(t.Context(), otherPath, "Target")
	if err != nil || upper.ID == other.ID {
		t.Fatalf("stable ID does not include source: %q, %v", other.ID, err)
	}
}

func TestSelectedLocalTokens(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "config")
	writeConfig(t, path, `Host target
 HostName final.example
 User remote
 Port 2222
 HostKeyAlias trusted
 IdentityFile "%d/.ssh/%u-%i-%n-%r-%p-%h-%k-%%"
 CertificateFile "${HOME}/.ssh/cert"
 IdentityAgent ~/.ssh/socket-%n
 ProxyJump hop-%n:2222
`)
	server, err := sshconfig.Resolve(t.Context(), path, "target")
	if err != nil {
		t.Fatal(err)
	}
	current := localUser(t)
	want := filepath.Join(current.HomeDir, ".ssh",
		current.Username+"-"+current.Uid+"-target-remote-2222-final.example-trusted-%")
	if !slices.Equal(server.IdentityFiles, []string{want}) {
		t.Fatalf("selected local token expansion = %v", server.IdentityFiles)
	}
	if !slices.Equal(server.CertificateFiles, []string{filepath.Join(current.HomeDir, ".ssh", "cert")}) {
		t.Fatalf("selected HOME expansion = %v", server.CertificateFiles)
	}
	if !slices.Equal(server.ProxyJump, []string{"hop-target:2222"}) {
		t.Fatalf("jump token expansion = %v", server.ProxyJump)
	}
}

func writeConfig(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func localUser(t *testing.T) *user.User {
	t.Helper()
	current, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	return current
}
