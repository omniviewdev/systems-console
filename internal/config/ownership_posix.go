//go:build unix && !darwin

package config

import (
	"errors"
	"os"
)

func checkOwnedPermissions(file *os.File, private bool) error {
	// POSIX access ACLs cannot bypass their mask, reflected in the group mode bits.
	return checkUnixPermissions(file, private)
}

func createPrivateDirectory(root *os.Root, name string) error {
	if err := root.Mkdir(name, privateDirectoryMode); err != nil {
		return err
	}
	// Only this newly created directory changes, never an existing parent.
	if err := root.Chmod(name, privateDirectoryMode); err != nil {
		return errors.Join(err, root.Remove(name))
	}

	return nil
}

func createPrivateTemporary(root *os.Root, name string) (*os.File, error) {
	file, err := root.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_EXCL, privateFileMode)
	if err != nil {
		return nil, err
	}
	if err = file.Chmod(privateFileMode); err != nil {
		return nil, errors.Join(err, file.Close(), root.Remove(name))
	}

	return file, nil
}
