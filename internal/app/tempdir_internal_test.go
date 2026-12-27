package app

import (
	"os"
	"testing"
)

// privateTempDir returns a test directory whose mode does not depend on the process umask.
func privateTempDir(t testing.TB) string {
	t.Helper()
	directory := t.TempDir()
	if err := os.Chmod(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	return directory
}
