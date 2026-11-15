package main

import (
	"path/filepath"
	"testing"

	"github.com/omniviewdev/systems-broker/pkg/filesystem"
)

func TestDefaultLocalRootsDoNotBroadenHomeByStringPrefix(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	home := filepath.Join(base, "home")
	inside, err := defaultLocalRoots(home, filepath.Join(home, "project"))
	if err != nil || len(inside) != 1 || inside[0].Path != home ||
		!inside[0].ReadContent || inside[0].ObserveMetadata {
		t.Fatalf("local home browsing failed: %v, %v", inside, err)
	}
	outsidePath := filepath.Join(base, "home-other", "project")
	outside, err := defaultLocalRoots(home, outsidePath)
	if err != nil || len(outside) != 2 || outside[1].Path != outsidePath || !outside[1].ReadContent {
		t.Fatalf("separate working directory was not explicitly bounded: %v, %v", outside, err)
	}
	for _, root := range outside {
		if !root.ReadContent || root.ObserveMetadata {
			t.Fatalf("local browsing defaults changed authority: %+v", root)
		}
	}
}

func TestExplicitLocalRootsAndOptOutDoNotInheritDefaults(t *testing.T) {
	t.Parallel()
	path := t.TempDir()
	explicit, err := localRoots(&arguments{roots: rootFlags{{ID: "chosen", Path: path}}})
	if err != nil || len(explicit) != 1 || explicit[0].Path != path ||
		explicit[0].ReadContent || explicit[0].ObserveMetadata {
		t.Fatal("explicit metadata-only grant inherited content or observation access")
	}
	disabled, err := localRoots(&arguments{noFilesystem: true})
	if err != nil || len(disabled) != 0 {
		t.Fatal("filesystem opt-out retained authority")
	}
	if grantErr := filesystem.ValidateGrants(explicit); grantErr != nil {
		t.Fatalf("explicit local grant is invalid: %v", grantErr)
	}
}

func TestLocalFilesystemFlagsRejectAmbiguousAuthority(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{"--no-filesystem"},
		{"--local", "--no-filesystem", "--read-content"},
		{"--observe-metadata"},
		{"--root", "chosen=" + t.TempDir(), "--observe-metadata"},
		{"--local", "--observe-metadata"},
		{"--local", "--read-content", "--observe-metadata"},
		{"--local", "--no-filesystem", "--observe-metadata"},
		{"--local", "--no-filesystem", "--root", "chosen=" + t.TempDir(), "--observe-metadata"},
		{"--local", "--no-filesystem", "--root", "chosen=" + t.TempDir()},
	} {
		if _, err := parseArguments(args); err == nil {
			t.Fatalf("ambiguous filesystem authority accepted: %v", args)
		}
	}
}

func TestExplicitLocalObservationConsentIsIndependentForEveryRoot(t *testing.T) {
	t.Parallel()
	paths := []string{t.TempDir(), t.TempDir()}
	cases := []struct {
		name    string
		read    bool
		observe bool
	}{
		{name: "metadata only"},
		{name: "content only", read: true},
		{name: "observation only", observe: true},
		{name: "content and observation", read: true, observe: true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			args := localRootConsentArguments(paths, test.read, test.observe)
			options, err := parseArguments(args)
			if err != nil {
				t.Fatal(err)
			}
			server, err := localServer(options)
			if err != nil {
				t.Fatal(err)
			}
			if len(server.FilesystemRoots) != len(paths) {
				t.Fatalf("explicit roots gained or lost a grant: %+v", server.FilesystemRoots)
			}
			for index, root := range server.FilesystemRoots {
				if root.Path != paths[index] || root.ReadContent != test.read || root.ObserveMetadata != test.observe {
					t.Fatalf("root %d did not preserve exact consent: %+v", index, root)
				}
			}
		})
	}
}

func localRootConsentArguments(paths []string, content, observe bool) []string {
	args := []string{"--local", "--root", "first=" + paths[0], "--root", "second=" + paths[1]}
	if content {
		args = append(args, "--read-content")
	}
	if observe {
		args = append(args, "--observe-metadata")
	}
	return args
}

func TestLocalObservationConsentDefaultsOff(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"--local"}, {"--local", "--observe-metadata=false"}} {
		options, err := parseArguments(args)
		if err != nil {
			t.Fatal(err)
		}
		if options.observeMetadata || options.readContent || len(options.roots) != 0 {
			t.Fatalf("local options inferred explicit filesystem consent: %+v", options)
		}
	}
}
