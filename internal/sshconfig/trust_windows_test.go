package sshconfig_test

import (
	"path/filepath"
	"slices"
	"testing"

	"golang.org/x/sys/windows"

	"github.com/omniviewdev/systems-console/internal/sshconfig"
)

func TestWindowsKnownHostsDefaultsUseNativeProgramData(t *testing.T) {
	t.Parallel()
	programData, err := windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0)
	if err != nil {
		t.Fatal(err)
	}
	defaults, err := sshconfig.KnownHostsDefaults(localUser(t).HomeDir)
	if err != nil {
		t.Fatal(err)
	}
	wantGlobal := []string{
		filepath.Join(programData, "ssh", "ssh_known_hosts"),
		filepath.Join(programData, "ssh", "ssh_known_hosts2"),
	}
	if !slices.Equal(defaults.Global, wantGlobal) {
		t.Fatalf("Windows global trust does not use native ProgramData: %v", defaults.Global)
	}
	path := filepath.Join(t.TempDir(), "config")
	writeConfig(t, path, "Host target\n")
	server, err := sshconfig.Resolve(t.Context(), path, "target")
	if err != nil {
		t.Fatal(err)
	}
	want := make([]string, 0, len(defaults.User)+len(wantGlobal))
	want = append(want, defaults.User...)
	want = append(want, wantGlobal...)
	if !slices.Equal(server.KnownHostsFiles, want) {
		t.Fatalf("Windows import changed native user/global ordering: %v", server.KnownHostsFiles)
	}
}
