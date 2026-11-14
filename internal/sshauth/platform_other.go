//go:build !unix && !windows

package sshauth

import (
	"context"
	"errors"
	"os"
)

func dialNativeAgent(context.Context, string) (agentConnection, error) {
	return nil, errors.New("native SSH agents are unsupported on this platform")
}

func openRegularFile(path string) (*os.File, error) {
	return os.Open(path)
}

func checkPrivateIdentity(*os.File) error {
	return errors.New("SSH private-key ownership cannot be verified on this platform")
}

func checkEnrollmentPermissions(*os.File, bool) error {
	return errors.New("SSH enrollment ownership cannot be verified on this platform")
}

func checkTrustFileAuthority(*os.File) error {
	return errors.New("SSH known-hosts authority cannot be verified on this platform")
}

func createEnrollmentDirectory(*os.Root, string) error {
	return errors.New("private SSH enrollment is unsupported on this platform")
}

func createEnrollmentFile(*os.Root, string) (*os.File, error) {
	return nil, errors.New("private SSH enrollment is unsupported on this platform")
}

func openEnrollmentFile(*os.Root, string) (*os.File, error) {
	return nil, errors.New("private SSH enrollment is unsupported on this platform")
}

func trustedDirectoryComponent(string, os.FileInfo) bool {
	return false
}
