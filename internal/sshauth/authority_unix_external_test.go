//go:build unix

package sshauth_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/omniviewdev/systems-console/internal/sshauth"
)

func TestBuildRejectsWritableTrustFilesAndAncestors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		target string
		mode   os.FileMode
	}{
		{name: "world writable trust file", target: "file", mode: 0o666},
		{name: "group writable trust file", target: "file", mode: 0o620},
		{name: "writable immediate parent", target: "parent", mode: 0o770},
		{name: "writable higher ancestor", target: "ancestor", mode: 0o777},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			base := privateTestDirectory(t)
			parent := filepath.Join(base, "ssh")
			if err := os.Mkdir(parent, 0o700); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(parent, "known_hosts")
			key := testSigner(t, "injected-trust").PublicKey()
			original := hostLine("target.test:22", key)
			writeTestFile(t, path, []byte(original))
			target := path
			switch test.target {
			case "parent":
				target = parent
			case "ancestor":
				target = base
			}
			if err := os.Chmod(target, test.mode); err != nil {
				t.Fatal(err)
			}
			profile := hostProfile(path)
			_, closer, err := sshauth.Build(t.Context(), &profile, nil)
			if closer != nil {
				closer.Close()
			}
			if err == nil {
				t.Fatal("attacker-writable trust was parsed and authorized a host key")
			}
			if string(readTestFile(t, path)) != original {
				t.Fatal("rejecting unsafe trust changed its contents")
			}
		})
	}
}

func TestWorldReadableNonwritableGlobalTrustRemainsUsable(t *testing.T) {
	t.Parallel()

	path := filepath.Join(privateTestDirectory(t), "ssh_known_hosts")
	key := testSigner(t, "readable-global-trust").PublicKey()
	writeTestFile(t, path, []byte(hostLine("target.test:22", key)))
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	profile := hostProfile(path)
	client := buildConfig(t, &profile)
	if err := client.HostKeyCallback("target.test:22", testRemote(), key); err != nil {
		t.Fatalf("world readability alone must not disable an authoritative global database: %v", err)
	}
}
