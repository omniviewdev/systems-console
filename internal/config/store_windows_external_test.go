//go:build windows

package config_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/omniviewdev/systems-console/internal/config"
)

func TestSaveCreatesProtectedOwnerOnlyWindowsACLs(t *testing.T) {
	t.Parallel()

	base := privateTempDir(t)
	path := filepath.Join(base, "first", "second", "config.json")
	settings := profileSettings()
	if err := config.Save(path, &settings); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{filepath.Join(base, "first"), filepath.Dir(path), path} {
		assertPrivateWindowsPath(t, name)
	}
	settings.Version++
	if err := config.Save(path, &settings); err == nil {
		t.Fatal("save accepted an unsupported version")
	}
	assertPrivateWindowsPath(t, path)
}

func TestSaveAndLoadRejectWindowsEveryoneWriteACL(t *testing.T) {
	t.Parallel()

	path := filepath.Join(privateTempDir(t), "private", "config.json")
	settings := profileSettings()
	if err := config.Save(path, &settings); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	descriptor, err := windows.SecurityDescriptorFromString(
		"D:P(A;;FA;;;" + user.User.Sid.String() + ")(A;;FA;;;WD)",
	)
	if err != nil {
		t.Fatal(err)
	}
	acl, _, err := descriptor.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err = windows.SetNamedSecurityInfo(
		path,
		windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil,
		nil,
		acl,
		nil,
	); err != nil {
		t.Fatal(err)
	}
	if err = config.Save(path, &settings); err == nil {
		t.Fatal("save trusted Windows mode bits despite an Everyone-write DACL")
	}
	if _, err = config.Load(path); err == nil {
		t.Fatal("load trusted a configuration writable by Everyone")
	}
	preserved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(original, preserved) {
		t.Fatal("refused save changed the existing configuration")
	}
}

func assertPrivateWindowsPath(t *testing.T, path string) {
	t.Helper()

	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	descriptor, err := windows.GetSecurityInfo(
		windows.Handle(file.Fd()),
		windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION,
	)
	if err != nil {
		t.Fatal(err)
	}
	owner, _, err := descriptor.Owner()
	if err != nil || owner == nil || !owner.Equals(user.User.Sid) {
		t.Fatalf("configuration owner differs from the current Windows user: %v", err)
	}
	control, _, err := descriptor.Control()
	if err != nil || control&windows.SE_DACL_PROTECTED == 0 {
		t.Fatalf("configuration DACL is not protected against inherited access: %v", err)
	}
	acl, _, err := descriptor.DACL()
	if err != nil || acl == nil || acl.AceCount != 1 {
		t.Fatalf("configuration must have exactly one owner-only ACE: %v", err)
	}
	var entry *windows.ACCESS_ALLOWED_ACE
	if err = windows.GetAce(acl, 0, &entry); err != nil {
		t.Fatal(err)
	}
	beneficiary := (*windows.SID)(unsafe.Pointer(&entry.SidStart))
	if entry.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || !beneficiary.Equals(user.User.Sid) {
		t.Fatal("configuration DACL grants access to a principal other than its owner")
	}
}
