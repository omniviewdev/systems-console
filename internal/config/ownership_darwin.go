package config

import (
	"errors"
	"os"

	"github.com/omniviewdev/systems-console/internal/darwinacl"
)

func checkOwnedPermissions(file *os.File, private bool) error {
	if err := checkUnixPermissions(file, private); err != nil {
		return err
	}

	return darwinacl.Check(file)
}

func createPrivateDirectory(root *os.Root, name string) error {
	// The held parent has already rejected all grant/inheritance ACEs. Thus no
	// untrusted inherited grant can expose this empty directory while opening it.
	if err := root.Mkdir(name, privateDirectoryMode); err != nil {
		return err
	}
	if err := root.Chmod(name, privateDirectoryMode); err != nil {
		return errors.Join(err, root.Remove(name))
	}
	file, err := root.Open(name)
	if err != nil {
		return errors.Join(err, root.Remove(name))
	}
	aclErr := darwinacl.ClearNew(file)
	closeErr := file.Close()
	if checkErr := errors.Join(aclErr, closeErr); checkErr != nil {
		return errors.Join(checkErr, root.Remove(name))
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
	if err = darwinacl.ClearNew(file); err != nil {
		return nil, errors.Join(err, file.Close(), root.Remove(name))
	}

	return file, nil
}
