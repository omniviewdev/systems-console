package sshauth

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"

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
	if statErr != nil || !trustedPOSIXDirectoryComponent(info) {
		return errors.Join(errors.New("untrusted Darwin SSH creation parent"), file.Close())
	}
	aclErr := darwinacl.Check(file)
	closeErr := file.Close()

	return errors.Join(aclErr, closeErr)
}

func trustedDirectoryComponent(path string, info os.FileInfo) bool {
	expected := info
	alias := info.Mode()&os.ModeSymlink != 0
	if alias {
		target, aliasErr := darwinSystemAliasTarget(path, info)
		if aliasErr != nil {
			return false
		}
		expected = target
	}
	if !trustedPOSIXDirectoryComponent(expected) {
		return false
	}
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	actual, statErr := file.Stat()
	if statErr != nil || !os.SameFile(actual, expected) || !trustedPOSIXDirectoryComponent(actual) ||
		alias && !darwinRootOwned(actual) {
		_ = file.Close()
		return false
	}
	aclErr := darwinacl.Check(file)
	closeErr := file.Close()

	return aclErr == nil && closeErr == nil
}

func darwinSystemAliasTarget(path string, info os.FileInfo) (os.FileInfo, error) {
	if path != "/etc" && path != "/tmp" && path != "/var" {
		return nil, errors.New("only native Darwin system directory aliases are supported")
	}
	if info.Mode()&os.ModeSymlink == 0 || !darwinRootOwned(info) {
		return nil, errors.New("darwin system directory aliases must be root-owned symlinks")
	}
	target, readErr := os.Readlink(path)
	if readErr != nil {
		return nil, readErr
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(path), target)
	}
	expected := filepath.Join(string(filepath.Separator), "private", filepath.Base(path))
	if filepath.Clean(target) != expected {
		return nil, errors.New("darwin system directory alias has an unexpected target")
	}
	actual, statErr := os.Lstat(expected)
	if statErr != nil {
		return nil, statErr
	}
	if !actual.IsDir() || !darwinRootOwned(actual) {
		return nil, errors.New("darwin system directory alias target must be a root-owned real directory")
	}

	return actual, nil
}

func darwinRootOwned(info os.FileInfo) bool {
	native, ok := info.Sys().(*syscall.Stat_t)
	return ok && native.Uid == 0
}
