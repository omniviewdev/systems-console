//go:build unix

package config_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/omniviewdev/systems-console/internal/config"
)

func TestSaveCreatesPrivateUnixDirectoriesAndFiles(t *testing.T) {
	t.Parallel()

	base := privateTempDir(t)
	path := filepath.Join(base, "first", "second", "config.json")
	settings := profileSettings()
	if err := config.Save(path, &settings); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		path string
		mode os.FileMode
	}{
		{path: filepath.Join(base, "first"), mode: 0o700},
		{path: filepath.Dir(path), mode: 0o700},
		{path: path, mode: 0o600},
	}
	for _, test := range cases {
		info, err := os.Stat(test.path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != test.mode {
			t.Fatalf("%s permissions = %04o, want %04o", test.path, info.Mode().Perm(), test.mode)
		}
	}
}

func TestSaveAndLoadRefuseFinalSymlinkWithoutTouchingTarget(t *testing.T) {
	t.Parallel()

	base := privateTempDir(t)
	target := filepath.Join(base, "unrelated.json")
	const original = "unrelated file must survive"
	if err := os.WriteFile(target, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(base, "config.json")
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	settings := profileSettings()
	if err := config.Save(path, &settings); err == nil {
		t.Fatal("save followed or replaced an existing symlink")
	}
	if _, err := config.Load(path); err == nil {
		t.Fatal("load followed an existing symlink")
	}
	preserved, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(preserved) != original {
		t.Fatal("save changed an unrelated symlink target")
	}
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("save replaced the symlink")
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatal("failed save left temporary files")
	}
}

func TestSaveRefusesDirectorySymlinkAndDoesNotChangeExistingParents(t *testing.T) {
	t.Parallel()

	base := privateTempDir(t)
	target := filepath.Join(base, "target")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	settings := profileSettings()
	if err := config.Save(filepath.Join(link, "config.json"), &settings); err == nil {
		t.Fatal("save followed its final directory symlink")
	}
	public := filepath.Join(base, "existing")
	if err := os.Mkdir(public, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(public, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := config.Save(filepath.Join(public, "config.json"), &settings); err == nil {
		t.Fatal("save accepted a non-private existing configuration directory")
	}
	info, err := os.Stat(public)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o755 {
		t.Fatal("save changed permissions of an existing parent")
	}
	for _, directory := range []string{target, public} {
		entries, readErr := os.ReadDir(directory)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if len(entries) != 0 {
			t.Fatal("refused directory gained configuration or temporary files")
		}
	}
}

func TestSaveAndLoadRefuseOtherWritableConfiguration(t *testing.T) {
	t.Parallel()

	path := filepath.Join(privateTempDir(t), "private", "config.json")
	settings := profileSettings()
	if err := config.Save(path, &settings); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(path, 0o666); err != nil {
		t.Fatal(err)
	}
	if err = config.Save(path, &settings); err == nil {
		t.Fatal("save replaced a configuration writable by other users")
	}
	if _, err = config.Load(path); err == nil {
		t.Fatal("load trusted a configuration writable by other users")
	}
	preserved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(original, preserved) {
		t.Fatal("refused save changed the existing configuration")
	}
}
