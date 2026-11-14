package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	fileDeleteChild      = 0x40
	untrustedWriteAccess = windows.GENERIC_ALL | windows.GENERIC_WRITE | windows.DELETE |
		windows.WRITE_DAC | windows.WRITE_OWNER | windows.FILE_WRITE_DATA | windows.FILE_APPEND_DATA |
		windows.FILE_WRITE_EA | windows.FILE_WRITE_ATTRIBUTES | fileDeleteChild
)

func checkOwnedPermissions(file *os.File, private bool) error {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return fmt.Errorf("resolve current Windows user: %w", err)
	}
	descriptor, err := windows.GetSecurityInfo(
		windows.Handle(file.Fd()),
		windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION,
	)
	if err != nil {
		return fmt.Errorf("verify Windows ownership and DACL; Unix mode bits do not establish privacy: %w", err)
	}
	owner, _, err := descriptor.Owner()
	if err != nil || owner == nil {
		return fmt.Errorf("read Windows owner: %w", errors.Join(err, os.ErrPermission))
	}
	if !owner.Equals(user.User.Sid) {
		return errors.New("configuration paths must be owned by the current Windows user")
	}
	if private {
		control, _, controlErr := descriptor.Control()
		if controlErr != nil {
			return fmt.Errorf("verify protected Windows DACL: %w", controlErr)
		}
		if control&windows.SE_DACL_PROTECTED == 0 {
			return errors.New("configuration directory needs a protected private Windows DACL; chmod is insufficient")
		}
	}
	acl, _, err := descriptor.DACL()
	if err != nil || acl == nil {
		return fmt.Errorf("configuration paths need an explicit Windows DACL: %w", errors.Join(err, os.ErrPermission))
	}

	return checkWindowsACL(acl, user.User.Sid, private)
}

func checkWindowsACL(acl *windows.ACL, owner *windows.SID, private bool) error {
	for index := range uint32(acl.AceCount) {
		var entry *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(acl, index, &entry); err != nil {
			return fmt.Errorf("inspect Windows DACL entry: %w", err)
		}
		switch entry.Header.AceType {
		case windows.ACCESS_DENIED_ACE_TYPE:
			continue
		case windows.ACCESS_ALLOWED_ACE_TYPE:
		default:
			return errors.New("cannot establish private configuration access from this Windows DACL entry type")
		}
		// GetSecurityInfo supplies a validated native ACL. Standard allow ACEs embed
		// their variable-length SID at SidStart, as specified by ACCESS_ALLOWED_ACE.
		sid := (*windows.SID)(unsafe.Pointer(&entry.SidStart))
		trusted := sid.Equals(owner) || sid.IsWellKnown(windows.WinLocalSystemSid) ||
			sid.IsWellKnown(windows.WinBuiltinAdministratorsSid) ||
			sid.IsWellKnown(windows.WinCreatorOwnerSid) && entry.Header.AceFlags&windows.INHERIT_ONLY_ACE != 0
		if !trusted && entry.Mask != 0 && (private || entry.Mask&untrustedWriteAccess != 0) {
			return errors.New("configuration DACL must not grant other users private access or write authority")
		}
	}

	return nil
}

func createPrivateDirectory(root *os.Root, name string) error {
	file, err := createPrivateWindowsFile(root, name, true)
	if err != nil {
		return err
	}

	return file.Close()
}

func createPrivateTemporary(root *os.Root, name string) (*os.File, error) {
	return createPrivateWindowsFile(root, name, false)
}

func createPrivateWindowsFile(root *os.Root, name string, directory bool) (*os.File, error) {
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
		return nil, fmt.Errorf("resolve current Windows user: %w", err)
	}
	identifier := user.User.Sid.String()
	if identifier == "" {
		return nil, errors.New("cannot serialize the current Windows user SID")
	}
	// A protected owner-only DACL exists from creation. No inherited permissive
	// ACL or Unix-style chmod window exposes a temporary file or new directory.
	descriptor, err := windows.SecurityDescriptorFromString("O:" + identifier + "D:P(A;OICI;FA;;;" + identifier + ")")
	if err != nil {
		return nil, fmt.Errorf("create private Windows DACL: %w", err)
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
	options |= windows.FILE_OPEN_REPARSE_POINT | windows.FILE_SYNCHRONOUS_IO_NONALERT
	var status windows.IO_STATUS_BLOCK
	handle := windows.InvalidHandle
	err = windows.NtCreateFile(
		&handle,
		windows.FILE_GENERIC_READ|windows.FILE_GENERIC_WRITE,
		&attributes,
		&status,
		nil,
		0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		windows.FILE_CREATE,
		options,
		0,
		0,
	)
	if err != nil {
		if handle != windows.InvalidHandle && handle != 0 {
			err = errors.Join(err, windows.CloseHandle(handle))
		}
		return nil, fmt.Errorf("create private Windows filesystem object: %w", err)
	}
	file := os.NewFile(uintptr(handle), name)
	if file == nil {
		return nil, errors.Join(os.ErrInvalid, windows.CloseHandle(handle))
	}

	return file, nil
}
