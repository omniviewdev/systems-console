//go:build !windows

package session_test

import "testing"

// protectPrivate has nothing to add to the POSIX modes set by its callers.
func protectPrivate(testing.TB, string, bool) {}
