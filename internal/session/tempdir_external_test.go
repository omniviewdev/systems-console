package session_test

import (
	"os"
	"testing"
)

// privateTempDir returns a test directory whose mode does not depend on the process umask.
// t.TempDir creates its numbered directory with the umask applied to 0777, so a group-writable
// umask would make it fail the very ownership checks these tests exercise. On Windows, where
// chmod does not change a DACL, the directory gets the owner and protected DACL that SSH
// requires of private paths.
func privateTempDir(t testing.TB) string {
	t.Helper()
	directory := t.TempDir()
	if err := os.Chmod(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	protectPrivate(t, directory, true)
	return directory
}

// writePrivateFile writes data to a new file only the current user can read or change, as SSH
// requires of a private key.
func writePrivateFile(t testing.TB, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	protectPrivate(t, path, false)
}
