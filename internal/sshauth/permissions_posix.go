//go:build unix && !darwin

package sshauth

import "os"

func checkPrivateIdentity(file *os.File) error {
	return checkPOSIXPrivateIdentity(file)
}

func checkEnrollmentPermissions(file *os.File, private bool) error {
	return checkPOSIXEnrollmentPermissions(file, private)
}

func checkTrustFileAuthority(file *os.File) error {
	return checkPOSIXTrustFileAuthority(file)
}

func createEnrollmentDirectory(root *os.Root, name string) error {
	return createPOSIXEnrollmentDirectory(root, name)
}

func createEnrollmentFile(root *os.Root, name string) (*os.File, error) {
	return createPOSIXEnrollmentFile(root, name)
}

func trustedDirectoryComponent(path string, info os.FileInfo) bool {
	return trustedPOSIXDirectoryComponent(path, info)
}
