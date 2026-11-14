package sshauth

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const untrustedWriteAccess = windows.GENERIC_ALL | windows.GENERIC_WRITE | windows.DELETE |
	windows.WRITE_DAC | windows.WRITE_OWNER | windows.FILE_WRITE_DATA | windows.FILE_APPEND_DATA |
	windows.FILE_WRITE_EA | windows.FILE_WRITE_ATTRIBUTES | fileDeleteChild

const fileDeleteChild = 0x40

const trustedInstallerSID = "S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464"

func dialNativeAgent(ctx context.Context, path string) (agentConnection, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !strings.HasPrefix(strings.ToLower(path), `\\.\pipe\`) {
		return nil, errors.New("Windows SSH agents require an explicit local named-pipe path")
	}
	nativePath, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	handle, err := windows.CreateFile(
		nativePath,
		windows.GENERIC_READ|windows.GENERIC_WRITE,
		0,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_OVERLAPPED|windows.SECURITY_SQOS_PRESENT|windows.SECURITY_IDENTIFICATION,
		0,
	)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(handle), "SSH agent")
	if file == nil {
		return nil, errors.Join(os.ErrInvalid, windows.CloseHandle(handle))
	}

	return file, nil
}

func openRegularFile(path string) (*os.File, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("SSH files must be regular files")
	}

	return os.Open(path)
}

func checkPrivateIdentity(file *os.File) error {
	return checkEnrollmentPermissions(file, true)
}

func checkTrustFileAuthority(file *os.File) error {
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("Windows SSH trust databases must be regular files")
	}

	return checkWindowsPathAuthority(file, info)
}

func checkEnrollmentPermissions(file *os.File, private bool) error {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return errors.New("cannot resolve the current Windows user")
	}
	descriptor, err := windows.GetSecurityInfo(
		windows.Handle(file.Fd()), windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION,
	)
	if err != nil {
		return errors.New("cannot verify Windows SSH ownership and DACL")
	}
	owner, _, err := descriptor.Owner()
	if err != nil || owner == nil || !owner.Equals(user.User.Sid) {
		return errors.New("SSH private paths must be owned by the current Windows user")
	}
	if private {
		control, _, controlErr := descriptor.Control()
		if controlErr != nil || control&windows.SE_DACL_PROTECTED == 0 {
			return errors.New("SSH private paths require a protected private Windows DACL; chmod is insufficient")
		}
	}
	acl, _, err := descriptor.DACL()
	if err != nil || acl == nil {
		return errors.New("SSH private paths require an explicit Windows DACL")
	}

	return checkEnrollmentACL(acl, user.User.Sid, private)
}

func checkEnrollmentACL(acl *windows.ACL, owner *windows.SID, private bool) error {
	for index := range uint32(acl.AceCount) {
		var entry *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(acl, index, &entry); err != nil {
			return errors.New("cannot inspect the Windows SSH DACL")
		}
		if entry.Header.AceType == windows.ACCESS_DENIED_ACE_TYPE {
			continue
		}
		if entry.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE {
			return errors.New("unsupported Windows SSH DACL entry type")
		}
		sid := (*windows.SID)(unsafe.Pointer(&entry.SidStart))
		trusted := sid.Equals(owner) || sid.IsWellKnown(windows.WinLocalSystemSid) ||
			sid.IsWellKnown(windows.WinBuiltinAdministratorsSid) || sid.String() == trustedInstallerSID ||
			sid.IsWellKnown(windows.WinCreatorOwnerSid) && entry.Header.AceFlags&windows.INHERIT_ONLY_ACE != 0
		if !trusted && entry.Mask != 0 && (private || entry.Mask&untrustedWriteAccess != 0) {
			return errors.New("Windows SSH DACL grants other users private access or write authority")
		}
	}

	return nil
}

func createEnrollmentDirectory(root *os.Root, name string) error {
	file, err := createPrivateWindowsObject(root, name, true)
	if err != nil {
		return err
	}
	return file.Close()
}

func createEnrollmentFile(root *os.Root, name string) (*os.File, error) {
	return createPrivateWindowsObject(root, name, false)
}

func createPrivateWindowsObject(root *os.Root, name string, directory bool) (*os.File, error) {
	if name == "." || !filepath.IsLocal(name) || filepath.Base(name) != name {
		return nil, os.ErrInvalid
	}
	parent, err := root.Open(".")
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	identifier := user.User.Sid.String()
	if identifier == "" {
		return nil, errors.New("cannot serialize the current Windows user SID")
	}
	descriptor, err := windows.SecurityDescriptorFromString("O:" + identifier + "D:P(A;OICI;FA;;;" + identifier + ")")
	if err != nil {
		return nil, err
	}
	nativeName, err := windows.NewNTUnicodeString(name)
	if err != nil {
		return nil, err
	}
	attributes := windows.OBJECT_ATTRIBUTES{
		RootDirectory:      windows.Handle(parent.Fd()),
		ObjectName:         nativeName,
		SecurityDescriptor: descriptor,
		Attributes:         windows.OBJ_CASE_INSENSITIVE | windows.OBJ_DONT_REPARSE,
	}
	attributes.Length = uint32(unsafe.Sizeof(attributes))
	options := uint32(windows.FILE_NON_DIRECTORY_FILE)
	if directory {
		options = windows.FILE_DIRECTORY_FILE
	}
	access := uint32(windows.FILE_GENERIC_READ | windows.FILE_GENERIC_WRITE)
	if !directory {
		// APPEND_DATA without WRITE_DATA makes native writes append atomically.
		access = windows.FILE_GENERIC_READ | windows.FILE_APPEND_DATA | windows.FILE_WRITE_ATTRIBUTES
	}
	options |= windows.FILE_OPEN_REPARSE_POINT | windows.FILE_SYNCHRONOUS_IO_NONALERT
	var status windows.IO_STATUS_BLOCK
	handle := windows.InvalidHandle
	err = windows.NtCreateFile(
		&handle, access, &attributes, &status,
		nil, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		windows.FILE_CREATE, options, 0, 0,
	)
	if err != nil {
		if handle != windows.InvalidHandle && handle != 0 {
			err = errors.Join(err, windows.CloseHandle(handle))
		}
		return nil, err
	}
	file := os.NewFile(uintptr(handle), name)
	if file == nil {
		return nil, errors.Join(os.ErrInvalid, windows.CloseHandle(handle))
	}

	return file, nil
}

func openEnrollmentFile(root *os.Root, name string) (*os.File, error) {
	return root.OpenFile(name, os.O_RDWR|os.O_APPEND, 0)
}

func trustedDirectoryComponent(path string, info os.FileInfo) bool {
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return false
	}
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	authorityErr := checkWindowsPathAuthority(file, info)
	closeErr := file.Close()

	return authorityErr == nil && closeErr == nil
}

func checkWindowsPathAuthority(file *os.File, expected os.FileInfo) error {
	actual, err := file.Stat()
	if err != nil || !os.SameFile(actual, expected) {
		return errors.New("Windows SSH trust path changed during inspection")
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	descriptor, err := windows.GetSecurityInfo(
		windows.Handle(file.Fd()), windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION,
	)
	if err != nil {
		return err
	}
	owner, _, err := descriptor.Owner()
	if err != nil || owner == nil {
		return errors.New("cannot verify Windows SSH trust path authority")
	}
	if !owner.Equals(user.User.Sid) && !owner.IsWellKnown(windows.WinLocalSystemSid) &&
		!owner.IsWellKnown(windows.WinBuiltinAdministratorsSid) && owner.String() != trustedInstallerSID {
		return errors.New("Windows SSH trust path has an untrusted owner")
	}
	acl, _, err := descriptor.DACL()
	if err != nil || acl == nil {
		return errors.New("Windows SSH trust path requires an explicit DACL")
	}

	return checkEnrollmentACL(acl, user.User.Sid, false)
}
