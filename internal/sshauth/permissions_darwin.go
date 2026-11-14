package sshauth

import (
	"errors"
	"os"

	"github.com/omniviewdev/systems-console/internal/darwinacl"
)

func checkPrivateIdentity(file *os.File) error {
	if err := checkPOSIXPrivateIdentity(file); err != nil {
		return err
	}

	return darwinacl.Check(file)
}

func checkEnrollmentPermissions(file *os.File, private bool) error {
	if err := checkPOSIXEnrollmentPermissions(file, private); err != nil {
		return err
	}

	return darwinacl.Check(file)
}

func checkTrustFileAuthority(file *os.File) error {
	if err := checkPOSIXTrustFileAuthority(file); err != nil {
		return err
	}

	return darwinacl.Check(file)
}

func createEnrollmentDirectory(root *os.Root, name string) error {
	if err := checkDarwinCreationRoot(root); err != nil {
		return err
	}
	if err := createPOSIXEnrollmentDirectory(root, name); err != nil {
		return err
	}
	file, err := root.Open(name)
	if err != nil {
		return errors.Join(err, root.Remove(name))
	}
	aclErr := clearNewDarwinACL(file)
	closeErr := file.Close()
	if err = errors.Join(aclErr, closeErr); err != nil {
		return errors.Join(err, root.Remove(name))
	}

	return nil
}

func createEnrollmentFile(root *os.Root, name string) (*os.File, error) {
	if err := checkDarwinCreationRoot(root); err != nil {
		return nil, err
	}
	file, err := createPOSIXEnrollmentFile(root, name)
	if err != nil {
		return nil, err
	}
	if err = clearNewDarwinACL(file); err != nil {
		return nil, errors.Join(err, file.Close(), root.Remove(name))
	}

	return file, nil
}

func clearNewDarwinACL(file *os.File) error {
	// Callers just created this empty object beneath a validated held parent.
	if err := checkPOSIXEnrollmentPermissions(file, true); err != nil {
		return err
	}
	if err := darwinacl.ClearNew(file); err != nil {
		return err
	}

	return checkEnrollmentPermissions(file, true)
}

func checkDarwinCreationRoot(root *os.Root) error {
	file, err := root.Open(".")
	if err != nil {
		return err
	}
	info, statErr := file.Stat()
	if statErr != nil || !trustedPOSIXDirectoryComponent(root.Name(), info) {
		return errors.Join(errors.New("untrusted Darwin SSH creation parent"), file.Close())
	}
	aclErr := darwinacl.Check(file)
	closeErr := file.Close()

	return errors.Join(aclErr, closeErr)
}

func trustedDirectoryComponent(path string, info os.FileInfo) bool {
	if !trustedPOSIXDirectoryComponent(path, info) {
		return false
	}
	expected := info
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := os.Stat(path)
		if err != nil {
			return false
		}
		expected = target
	}
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	actual, statErr := file.Stat()
	if statErr != nil || !os.SameFile(actual, expected) || !trustedPOSIXDirectoryComponent(path, actual) {
		_ = file.Close()
		return false
	}
	aclErr := darwinacl.Check(file)
	closeErr := file.Close()

	return aclErr == nil && closeErr == nil
}
