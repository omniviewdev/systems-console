//go:build unix

package sshauth_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/omniviewdev/systems-console/internal/sshauth"
)

func TestUnknownHostRequiresExplicitPrivateEnrollmentAndReconnect(t *testing.T) {
	t.Parallel()

	directory := privateTestDirectory(t)
	path := filepath.Join(directory, "known_hosts")
	const original = "# preserve this comment without a final newline"
	writeTestFile(t, path, []byte(original))
	key := testSigner(t, "new-host").PublicKey()
	server := hostProfile(path)
	client := buildConfig(t, &server)
	unknown := expectUnknown(t, client.HostKeyCallback("target.test:22", testRemote(), key))
	if unknown.Fingerprint != ssh.FingerprintSHA256(key) || unknown.Algorithm != key.Type() ||
		unknown.Host != "target.test" || unknown.KnownHostsPath != path || unknown.KnownHostsLine == "" {
		t.Fatal("unknown-host result did not carry the exact public verification and enrollment details")
	}
	if got := readTestFile(t, path); string(got) != original {
		t.Fatal("Build or verification implicitly trusted the host")
	}
	if err := sshauth.TrustHost(t.Context(), unknown); err != nil {
		t.Fatal(err)
	}
	want := original + "\n" + unknown.KnownHostsLine + "\n"
	if got := readTestFile(t, path); string(got) != want {
		t.Fatal("enrollment rewrote existing data or appended a different record")
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("enrollment did not preserve private permissions: %v", err)
	}
	if err = client.HostKeyCallback("target.test:22", testRemote(), key); err == nil {
		t.Fatal("an existing client unexpectedly changed its immutable trust snapshot")
	}
	client = buildConfig(t, &server)
	if err = client.HostKeyCallback("target.test:22", testRemote(), key); err != nil {
		t.Fatalf("enrolled key failed verification after reconnect: %v", err)
	}
	if err = sshauth.TrustHost(t.Context(), unknown); err == nil {
		t.Fatal("one approval authorized a second append")
	}
}

func TestEnrollmentCreatesOnlyConfiguredPrivateParents(t *testing.T) {
	t.Parallel()

	base := privateTestDirectory(t)
	path := filepath.Join(base, "selected", "ssh", "known_hosts")
	key := testSigner(t, "missing-trust").PublicKey()
	unknown := unknownForPath(t, path, key)
	if err := sshauth.TrustHost(t.Context(), unknown); err != nil {
		t.Fatal(err)
	}
	for _, directory := range []string{filepath.Dir(path), filepath.Dir(filepath.Dir(path))} {
		info, err := os.Stat(directory)
		if err != nil || info.Mode().Perm() != 0o700 {
			t.Fatalf("created trust parent is not private: %s: %v", directory, err)
		}
	}
	if string(readTestFile(t, path)) != unknown.KnownHostsLine+"\n" {
		t.Fatal("enrollment did not write only the approved record")
	}
}

func TestEnrollmentRejectsConcurrentTrustChangesAcrossEveryDatabase(t *testing.T) {
	t.Parallel()

	cases := []struct {
		change func(string, ssh.PublicKey) string
		name   string
	}{
		{name: "unrelated record", change: func(contents string, key ssh.PublicKey) string {
			return contents + hostLine("unrelated.test", key)
		}},
		{name: "revocation", change: func(contents string, key ssh.PublicKey) string {
			return contents + "@revoked " + hostLine("*", key)
		}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			directory := privateTestDirectory(t)
			userPath := filepath.Join(directory, "known_hosts")
			globalPath := filepath.Join(directory, "global_known_hosts")
			writeTestFile(t, userPath, []byte("# user trust\n"))
			writeTestFile(t, globalPath, []byte("# global trust\n"))
			key := testSigner(t, "pending-approval").PublicKey()
			server := hostProfile(userPath)
			server.KnownHostsFiles = append(server.KnownHostsFiles, globalPath)
			client := buildConfig(t, &server)
			unknown := expectUnknown(t, client.HostKeyCallback("target.test:22", testRemote(), key))
			changed := test.change("# global trust\n", key)
			writeTestFile(t, globalPath, []byte(changed))
			if err := sshauth.TrustHost(t.Context(), unknown); err == nil {
				t.Fatal("stale UI decision enrolled after a trust database changed")
			}
			if string(readTestFile(t, userPath)) != "# user trust\n" || string(readTestFile(t, globalPath)) != changed {
				t.Fatal("failed enrollment changed either trust database")
			}
		})
	}
}

func TestGlobalOnlyNonprivateTrustCannotCreateUserTrust(t *testing.T) {
	t.Parallel()

	directory := privateTestDirectory(t)
	path := filepath.Join(directory, "ssh_known_hosts")
	writeTestFile(t, path, []byte("# managed global trust\n"))
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	unknown := unknownForPath(t, path, testSigner(t, "global-only").PublicKey())
	if err := sshauth.TrustHost(t.Context(), unknown); err == nil {
		t.Fatal("nonprivate global-only trust was silently replaced or bypassed")
	}
	if string(readTestFile(t, path)) != "# managed global trust\n" {
		t.Fatal("global trust changed")
	}
	entries, err := os.ReadDir(directory)
	if err != nil || len(entries) != 1 || entries[0].Name() != "ssh_known_hosts" {
		t.Fatalf("enrollment created a fallback database or left a lock: %v", err)
	}
}

func TestAuthRefusesFileAndDirectoryTrustSymlinks(t *testing.T) {
	t.Parallel()

	for _, linkKind := range []string{"file", "directory", "ancestor"} {
		t.Run(linkKind, func(t *testing.T) {
			t.Parallel()
			fixture := createTrustSymlink(t, linkKind)
			profile := hostProfile(fixture.path)
			_, closer, err := sshauth.Build(t.Context(), &profile, nil)
			if closer != nil {
				closer.Close()
			}
			if err == nil {
				t.Fatal("authentication accepted a symlink trust source")
			}
			if string(readTestFile(t, fixture.target)) != "# preserve target\n" {
				t.Fatal("rejecting a symlink trust source changed its target")
			}
		})
	}
}

type trustSymlinkFixture struct {
	link   string
	path   string
	target string
}

func createTrustSymlink(t *testing.T, linkKind string) trustSymlinkFixture {
	t.Helper()
	base := privateTestDirectory(t)
	realDirectory := filepath.Join(base, "real")
	if err := os.Mkdir(realDirectory, 0o700); err != nil {
		t.Fatal(err)
	}
	if linkKind == "ancestor" {
		child := filepath.Join(realDirectory, "child")
		if err := os.Mkdir(child, 0o700); err != nil {
			t.Fatal(err)
		}
		realDirectory = child
	}
	realPath := filepath.Join(realDirectory, "known_hosts")
	writeTestFile(t, realPath, []byte("# preserve target\n"))
	path := filepath.Join(base, "linked")
	target := realPath
	if linkKind != "file" {
		target = filepath.Join(base, "real")
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	link := path
	if linkKind != "file" {
		if linkKind == "ancestor" {
			path = filepath.Join(path, "child")
		}
		path = filepath.Join(path, "known_hosts")
	}

	return trustSymlinkFixture{link: link, path: path, target: realPath}
}

func TestConcurrentEnrollmentNeverDuplicatesOrOverwritesRecords(t *testing.T) {
	t.Parallel()

	path := filepath.Join(privateTestDirectory(t), "known_hosts")
	writeTestFile(t, path, []byte("# preserve\n"))
	key := testSigner(t, "concurrent-host").PublicKey()
	first := unknownForPath(t, path, key)
	second := unknownForPath(t, path, key)
	start := make(chan struct{})
	results := make(chan error, 2)
	var workers sync.WaitGroup
	for _, unknown := range []*sshauth.UnknownHostError{first, second} {
		workers.Go(func() {
			<-start
			results <- sshauth.TrustHost(t.Context(), unknown)
		})
	}
	close(start)
	workers.Wait()
	close(results)
	succeeded := 0
	for err := range results {
		if err == nil {
			succeeded++
		}
	}
	if succeeded != 1 {
		t.Fatalf("concurrent stale approvals produced %d successful enrollments", succeeded)
	}
	contents := readTestFile(t, path)
	if !bytes.HasPrefix(contents, []byte("# preserve\n")) ||
		strings.Count(string(contents), first.KnownHostsLine) != 1 {
		t.Fatal("concurrent enrollment overwrote data or duplicated its approved key")
	}
}

func TestEnrollmentRejectsMutatedPublicRecord(t *testing.T) {
	t.Parallel()

	directory := privateTestDirectory(t)
	path := filepath.Join(directory, "known_hosts")
	unknown := unknownForPath(t, path, testSigner(t, "approval-binding").PublicKey())
	unknown.KnownHostsPath = filepath.Join(directory, "other_known_hosts")
	if err := sshauth.TrustHost(t.Context(), unknown); err == nil {
		t.Fatal("mutable public error fields redirected an approval")
	}
	entries, err := os.ReadDir(directory)
	if err != nil || len(entries) != 0 {
		t.Fatalf("rejected mutation created a trust file: %v", err)
	}
}

func privateTestDirectory(t *testing.T) string {
	t.Helper()
	path := privateTempDir(t)
	if err := os.Chmod(path, 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func unknownForPath(t *testing.T, path string, key ssh.PublicKey) *sshauth.UnknownHostError {
	t.Helper()
	server := hostProfile(path)
	client := buildConfig(t, &server)
	return expectUnknown(t, client.HostKeyCallback("target.test:22", testRemote(), key))
}

func expectUnknown(t *testing.T, err error) *sshauth.UnknownHostError {
	t.Helper()
	unknown, found := errors.AsType[*sshauth.UnknownHostError](err)
	if !found {
		t.Fatalf("expected typed unknown-host result, got %v", err)
	}
	return unknown
}

func TestEnrollmentRejectsSymlinkSubstitutionAfterApprovalWasPrepared(t *testing.T) {
	t.Parallel()

	base := privateTestDirectory(t)
	path := filepath.Join(base, "known_hosts")
	preserved := filepath.Join(base, "preserved_known_hosts")
	const original = "# preserve the same original inode and bytes\n"
	writeTestFile(t, path, []byte(original))
	unknown := unknownForPath(t, path, testSigner(t, "post-approval-symlink").PublicKey())
	if err := os.Rename(path, preserved); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(preserved, path); err != nil {
		t.Fatal(err)
	}
	if err := sshauth.TrustHost(t.Context(), unknown); err == nil {
		t.Fatal("a prepared approval followed a newly substituted trust symlink")
	}
	if string(readTestFile(t, preserved)) != original {
		t.Fatal("rejected enrollment changed the substituted symlink target")
	}
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("rejected enrollment replaced the substituted symlink: %v", err)
	}
}

func TestRootOwnedNonSystemTrustDirectoryAliasesAreRejected(t *testing.T) {
	t.Parallel()
	if os.Geteuid() != 0 {
		t.Skip("requires root ownership; exercised by the native Linux root test run")
	}
	for _, linkKind := range []string{"directory", "ancestor"} {
		t.Run(linkKind, func(t *testing.T) {
			t.Parallel()
			fixture := createTrustSymlink(t, linkKind)
			assertRootDirectoryAliasFixture(t, fixture.link)
			profile := hostProfile(fixture.path)
			_, closer, err := sshauth.Build(t.Context(), &profile, nil)
			if closer != nil {
				closer.Close()
			}
			if err == nil {
				t.Fatal("root ownership incorrectly authorized an arbitrary directory alias")
			}
			if string(readTestFile(t, fixture.target)) != "# preserve target\n" {
				t.Fatal("rejecting a root-owned alias changed its target")
			}
		})
	}
}

func assertRootDirectoryAliasFixture(t *testing.T, path string) {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	linkStat, linkOK := info.Sys().(*syscall.Stat_t)
	if !linkOK || linkStat.Uid != 0 || info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("fixture is not an actual root-owned directory symlink")
	}
	for _, directory := range []string{path, filepath.Dir(path)} {
		actual, statErr := os.Stat(directory)
		if statErr != nil || !actual.IsDir() || actual.Mode().Perm()&0o022 != 0 {
			t.Fatalf("root-owned alias fixture has an unsafe target or parent: %v", statErr)
		}
		directoryStat, directoryOK := actual.Sys().(*syscall.Stat_t)
		if !directoryOK || directoryStat.Uid != 0 {
			t.Fatal("alias fixture target and parent must actually be root-owned")
		}
	}
}
