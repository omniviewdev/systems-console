//go:build darwin

package sshauth_test

import (
	"context"
	"encoding/pem"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/omniviewdev/systems-console/internal/darwinacl"
	"github.com/omniviewdev/systems-console/internal/sshauth"
)

func TestDarwinAuthRejectsPrivateKeyAllowACLDespiteMode600(t *testing.T) {
	t.Parallel()

	base := privateTestDirectory(t)
	cleanupDarwinAuthACL(t, base)
	path := filepath.Join(base, "identity")
	block, err := ssh.MarshalPrivateKey(testPrivateKey("acl-private-key"), "native test")
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, path, pem.EncodeToMemory(block))
	setDarwinAuthACL(t, path, "everyone allow read")
	assertDarwinAuthAllowFixture(t, path, 0o600)
	profile := hostProfile(filepath.Join(base, "known_hosts"))
	profile.IdentityFiles = []string{path}
	_, closer, err := sshauth.Build(t.Context(), &profile, nil)
	if closer != nil {
		closer.Close()
	}
	if err == nil {
		t.Fatal("a native allow ACL exposed a private key without failing authentication setup")
	}
}

func TestDarwinAuthRejectsAllowACLOnTrustFileOrAncestor(t *testing.T) {
	t.Parallel()

	for _, directory := range []bool{false, true} {
		t.Run(map[bool]string{false: "file", true: "ancestor"}[directory], func(t *testing.T) {
			t.Parallel()

			base := privateTestDirectory(t)
			cleanupDarwinAuthACL(t, base)
			parent := filepath.Join(base, "ssh")
			if err := os.Mkdir(parent, 0o700); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(parent, "known_hosts")
			key := testSigner(t, "acl-injected-trust").PublicKey()
			writeTestFile(t, path, []byte(hostLine("target.test:22", key)))
			target, mode := path, os.FileMode(0o600)
			if directory {
				target, mode = base, 0o700
			}
			setDarwinAuthACL(t, target, "everyone allow write")
			assertDarwinAuthAllowFixture(t, target, mode)
			profile := hostProfile(path)
			_, closer, err := sshauth.Build(t.Context(), &profile, nil)
			if closer != nil {
				closer.Close()
			}
			if err == nil {
				t.Fatal("native ACL write authority on a trust source or ancestor was ignored")
			}
		})
	}
}

func TestDarwinEnrollmentRechecksNativeACLAuthority(t *testing.T) {
	t.Parallel()

	for _, directory := range []bool{false, true} {
		t.Run(map[bool]string{false: "file", true: "parent"}[directory], func(t *testing.T) {
			t.Parallel()

			base := privateTestDirectory(t)
			cleanupDarwinAuthACL(t, base)
			path := filepath.Join(base, "known_hosts")
			const original = "# unchanged trust bytes\n"
			writeTestFile(t, path, []byte(original))
			unknown := unknownForPath(t, path, testSigner(t, "pending-acl-approval").PublicKey())
			target, mode := path, os.FileMode(0o600)
			if directory {
				target, mode = base, 0o700
			}
			setDarwinAuthACL(t, target, "everyone allow write")
			assertDarwinAuthAllowFixture(t, target, mode)
			if err := sshauth.TrustHost(t.Context(), unknown); err == nil {
				t.Fatal("a stale approval enrolled after native ACL authority changed")
			}
			if string(readTestFile(t, path)) != original {
				t.Fatal("rejected native ACL change still appended trust")
			}
		})
	}
}

func TestDarwinEnrollmentClearsInheritedACLWithoutChangingParent(t *testing.T) {
	t.Parallel()

	base := privateTestDirectory(t)
	cleanupDarwinAuthACL(t, base)
	setDarwinAuthACL(t, base, "everyone deny delete,file_inherit,directory_inherit")
	parentACL := darwinAuthACLText(t, base)
	probe := filepath.Join(base, "inheritance-probe")
	if err := os.Mkdir(probe, 0o700); err != nil {
		t.Fatal(err)
	}
	if inherited := darwinAuthACLText(t, probe); !strings.Contains(inherited, "inherited") {
		t.Fatal("native fixture did not actually inherit its deny ACE")
	}
	path := filepath.Join(base, "first", "second", "known_hosts")
	unknown := unknownForPath(t, path, testSigner(t, "native-new-enrollment").PublicKey())
	if err := sshauth.TrustHost(t.Context(), unknown); err != nil {
		t.Fatal(err)
	}
	for _, created := range []string{filepath.Join(base, "first"), filepath.Dir(path), path} {
		if acl := darwinAuthACLText(t, created); acl != "" {
			t.Fatalf("new private SSH object retained inherited ACL entries: %s", created)
		}
	}
	if after := darwinAuthACLText(t, base); after != parentACL {
		t.Fatal("enrollment changed the existing parent's native ACL")
	}
}

func setDarwinAuthACL(t *testing.T, path, entry string) {
	t.Helper()
	output, err := exec.CommandContext(t.Context(), "/bin/chmod", "+a", entry, path).CombinedOutput()
	if err != nil {
		t.Fatalf("create native Darwin ACL fixture: %v: %s", err, output)
	}
}

func assertDarwinAuthAllowFixture(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || info.Mode().Perm() != mode {
		t.Fatalf("native ACL fixture changed its Unix mode bits: %v", err)
	}
	if err = darwinacl.Check(file); err == nil {
		t.Fatal("native ACL fixture did not establish an actual nonzero allow ACE")
	}
}

func darwinAuthACLText(t *testing.T, path string) string {
	t.Helper()
	output, err := exec.CommandContext(t.Context(), "/bin/ls", "-lde", path).Output()
	if err != nil {
		t.Fatalf("inspect native Darwin ACL fixture: %v", err)
	}
	_, entries, _ := strings.Cut(string(output), "\n")

	return strings.TrimSpace(entries)
}

func cleanupDarwinAuthACL(t *testing.T, path string) {
	t.Helper()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), authTestTimeout)
		defer cancel()
		output, err := exec.CommandContext(ctx, "/bin/chmod", "-RN", path).CombinedOutput()
		if err != nil {
			t.Errorf("clear native Darwin ACL fixture: %v: %s", err, output)
		}
	})
}

func TestDarwinNativeVarAliasRemainsUsableForHostTrust(t *testing.T) {
	t.Parallel()
	base := privateTestDirectory(t)
	canonical, err := filepath.EvalSymlinks(base)
	if err != nil {
		t.Fatal(err)
	}
	privateVar := filepath.Join(string(filepath.Separator), "private", "var") + string(filepath.Separator)
	if !strings.HasPrefix(canonical, privateVar) {
		t.Skip("native temporary fixture is not beneath the Darwin /var alias")
	}
	key := testSigner(t, "native-var-alias").PublicKey()
	writeTestFile(t, filepath.Join(base, "known_hosts"), []byte(hostLine("target.test:22", key)))
	relative := strings.TrimPrefix(canonical, privateVar)
	path := filepath.Join(string(filepath.Separator), "var", relative, "known_hosts")
	profile := hostProfile(path)
	client := buildConfig(t, &profile)
	if verificationErr := client.HostKeyCallback("target.test:22", testRemote(), key); verificationErr != nil {
		t.Fatalf("native Darwin /var alias rejected trusted host data: %v", verificationErr)
	}
}
