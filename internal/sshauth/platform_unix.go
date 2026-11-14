//go:build unix

package sshauth

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"
)

const (
	privateFileMode      os.FileMode = 0o600
	privateDirectoryMode os.FileMode = 0o700
	privateAccessMask    os.FileMode = 0o077
	untrustedWriteMask   os.FileMode = 0o022
)

func dialNativeAgent(ctx context.Context, path string) (agentConnection, error) {
	dialer := net.Dialer{Timeout: sshTimeout}
	return dialer.DialContext(ctx, "unix", path)
}

func openRegularFile(path string) (*os.File, error) {
	descriptor, err := unix.Open(path, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(descriptor), path)
	if file == nil {
		return nil, errors.Join(os.ErrInvalid, unix.Close(descriptor))
	}

	return file, nil
}

func checkPOSIXPrivateIdentity(file *os.File) error {
	info, err := ownedInfo(file)
	if err != nil {
		return err
	}
	if info.Mode().Perm()&privateAccessMask != 0 {
		return errors.New("SSH private keys must not be accessible to group or other users")
	}

	return nil
}

func checkPOSIXEnrollmentPermissions(file *os.File, private bool) error {
	info, err := ownedInfo(file)
	if err != nil {
		return err
	}
	if info.Mode().Perm()&untrustedWriteMask != 0 {
		return errors.New("SSH enrollment paths must not be writable by group or other users")
	}
	if private {
		mode := privateFileMode
		if info.IsDir() {
			mode = privateDirectoryMode
		}
		if info.Mode().Perm() != mode {
			return errors.New("SSH enrollment requires a private 0700 directory and 0600 known-hosts file")
		}
	}

	return nil
}

func ownedInfo(file *os.File) (os.FileInfo, error) {
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	native, ok := info.Sys().(*syscall.Stat_t)
	uid := os.Geteuid()
	if !ok || uid < 0 || uint64(native.Uid) != uint64(uid) {
		return nil, errors.New("SSH private paths must be owned by the current user")
	}

	return info, nil
}

func createPOSIXEnrollmentDirectory(root *os.Root, name string) error {
	if err := root.Mkdir(name, privateDirectoryMode); err != nil {
		return err
	}
	if err := root.Chmod(name, privateDirectoryMode); err != nil {
		return errors.Join(err, root.Remove(name))
	}

	return nil
}

func createPOSIXEnrollmentFile(root *os.Root, name string) (*os.File, error) {
	file, err := root.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_EXCL|os.O_APPEND, privateFileMode)
	if err != nil {
		return nil, err
	}
	if checkErr := file.Chmod(privateFileMode); checkErr != nil {
		return nil, errors.Join(checkErr, file.Close(), root.Remove(name))
	}

	return file, nil
}

func openEnrollmentFile(root *os.Root, name string) (*os.File, error) {
	return root.OpenFile(name, os.O_RDWR|os.O_APPEND|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
}

func trustedDirectoryAlias(path string, info os.FileInfo) bool {
	link, ok := info.Sys().(*syscall.Stat_t)
	if !ok || link.Uid != 0 {
		return false
	}
	// System-owned aliases such as Darwin /var are safe; user aliases are not.
	for _, directory := range []string{path, filepath.Dir(path)} {
		target, err := os.Stat(directory)
		if err != nil || !target.IsDir() || target.Mode().Perm()&0o022 != 0 {
			return false
		}
		native, nativeOK := target.Sys().(*syscall.Stat_t)
		if !nativeOK || native.Uid != 0 {
			return false
		}
	}

	return true
}

func trustedPOSIXDirectoryComponent(path string, info os.FileInfo) bool {
	if info.Mode()&os.ModeSymlink != 0 {
		return trustedDirectoryAlias(path, info)
	}
	if !info.IsDir() {
		return false
	}
	native, ok := info.Sys().(*syscall.Stat_t)
	uid := os.Geteuid()
	if !ok || uid < 0 || native.Uid != 0 && uint64(native.Uid) != uint64(uid) {
		return false
	}

	return info.Mode().Perm()&untrustedWriteMask == 0 || info.Mode()&os.ModeSticky != 0
}

func checkPOSIXTrustFileAuthority(file *os.File) error {
	info, err := file.Stat()
	if err != nil {
		return err
	}
	native, ok := info.Sys().(*syscall.Stat_t)
	uid := os.Geteuid()
	if !ok || uid < 0 || native.Uid != 0 && uint64(native.Uid) != uint64(uid) {
		return errors.New("SSH trust files must be owned by the current user or root")
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&untrustedWriteMask != 0 {
		return errors.New("SSH trust files must be regular and not writable by group or other users")
	}

	return nil
}
