package sshconfig_test

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"

	"github.com/omniviewdev/systems-console/internal/sshconfig"
)

func TestKnownHostsDefaultsAndClassOverrides(t *testing.T) {
	t.Parallel()
	home := localUser(t).HomeDir
	defaults, err := sshconfig.KnownHostsDefaults(home)
	if err != nil {
		t.Fatal(err)
	}
	wantUser := []string{
		filepath.Join(home, ".ssh", "known_hosts"), filepath.Join(home, ".ssh", "known_hosts2"),
	}
	if !slices.Equal(defaults.User, wantUser) {
		t.Fatalf("selected local user defaults = %v", defaults.User)
	}
	if len(defaults.Global) != len(wantUser) {
		t.Fatalf("current and legacy global trust paths are required: %v", defaults.Global)
	}
	for _, path := range defaults.Global {
		if !filepath.IsAbs(path) {
			t.Fatalf("native global trust default is not absolute: %q", path)
		}
	}
	combined := make([]string, 0, len(defaults.User)+len(defaults.Global))
	combined = append(combined, defaults.User...)
	combined = append(combined, defaults.Global...)
	directory := t.TempDir()
	customUser := filepath.Join(directory, "custom-user")
	customGlobal := filepath.Join(directory, "custom-global")
	for _, example := range []struct {
		name    string
		options string
		want    []string
	}{
		{"defaults", "", combined},
		{"no-user", " UserKnownHostsFile none\n", defaults.Global},
		{"no-global", " GlobalKnownHostsFile none\n", defaults.User},
		{
			"explicit", fmt.Sprintf(" UserKnownHostsFile %q\n GlobalKnownHostsFile %q\n", customUser, customGlobal),
			[]string{customUser, customGlobal},
		},
	} {
		t.Run(example.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "config")
			writeConfig(t, path, "Host target\n"+example.options)
			server, resolveErr := sshconfig.Resolve(t.Context(), path, "target")
			if resolveErr != nil {
				t.Fatal(resolveErr)
			}
			if !slices.Equal(server.KnownHostsFiles, example.want) {
				t.Fatalf("effective trust classes = %v, want %v", server.KnownHostsFiles, example.want)
			}
		})
	}
}

func TestKnownHostsDefaultsRejectInvalidHome(t *testing.T) {
	t.Parallel()
	for _, home := range []string{"", "relative/home", localUser(t).HomeDir + "\x00"} {
		files, err := sshconfig.KnownHostsDefaults(home)
		if err == nil || len(files.User) != 0 || len(files.Global) != 0 {
			t.Fatalf("invalid selected home returned defaults: %v, %+v", err, files)
		}
	}
}
