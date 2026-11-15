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
	if err != nil || len(inside) != 1 || inside[0].Path != home || !inside[0].ReadContent {
		t.Fatalf("local home browsing failed: %v, %v", inside, err)
	}
	outsidePath := filepath.Join(base, "home-other", "project")
	outside, err := defaultLocalRoots(home, outsidePath)
	if err != nil || len(outside) != 2 || outside[1].Path != outsidePath || !outside[1].ReadContent {
		t.Fatalf("separate working directory was not explicitly bounded: %v, %v", outside, err)
	}
}

func TestExplicitLocalRootsAndOptOutDoNotInheritDefaults(t *testing.T) {
	t.Parallel()
	path := t.TempDir()
	explicit, err := localRoots(&arguments{roots: rootFlags{{ID: "chosen", Path: path}}})
	if err != nil || len(explicit) != 1 || explicit[0].Path != path || explicit[0].ReadContent {
		t.Fatal("explicit metadata-only grant inherited default content access")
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
		{"--local", "--no-filesystem", "--root", "chosen=" + t.TempDir()},
	} {
		if _, err := parseArguments(args); err == nil {
			t.Fatalf("ambiguous filesystem authority accepted: %v", args)
		}
	}
}
