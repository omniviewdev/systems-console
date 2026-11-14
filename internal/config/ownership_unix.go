//go:build unix

package config

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

const (
	privateFileMode      os.FileMode = 0o600
	privateDirectoryMode os.FileMode = 0o700
)

func checkUnixPermissions(file *os.File, private bool) error {
	info, err := file.Stat()
	if err != nil {
		return err
	}
	native, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return errors.New("cannot verify native file ownership")
	}
	uid := os.Geteuid()
	if uid < 0 || uint64(native.Uid) != uint64(uid) {
		return errors.New("configuration paths must be owned by the current user")
	}
	if info.Mode().Perm()&0o022 != 0 {
		return errors.New("configuration paths must not be writable by group or other users")
	}
	if private {
		permission := privateFileMode
		if info.IsDir() {
			permission = privateDirectoryMode
		}
		if info.Mode().Perm() != permission {
			return fmt.Errorf("configuration path permissions must be %04o", permission)
		}
	}

	return nil
}
