//go:build darwin

package config_test

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"unsafe"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/unix"

	"github.com/omniviewdev/systems-console/internal/config"
	"github.com/omniviewdev/systems-console/internal/darwinacl"
)

const (
	fixturePrivateFileMode      os.FileMode = 0o600
	fixturePrivateDirectoryMode os.FileMode = 0o700
	fixtureSharedFileMode       os.FileMode = 0o640
	fixtureWordBytes                        = 4
	fixtureReferenceBytes                   = 8
	fixtureUUIDBytes                        = 16
	fixtureFilesecBytes                     = 44
	fixtureCountOffset                      = 36
	fixtureFlagsOffset                      = 40
	fixtureACEBytes                         = 24
	fixtureMaxACLEntries                    = 128
	fixtureBufferBytes                      = 4096
	fixtureFilesecMagic                     = 0x012cc16d
	fixtureAllow                            = 1
	fixtureDeny                             = 2
	fixtureInherited                        = 1 << 4
	fixtureFileInherit                      = 1 << 5
	fixtureDirectoryInherit                 = 1 << 6
	fixtureReadData                         = 1 << 1
	fixtureWriteData                        = 1 << 2
	fixtureDelete                           = 1 << 4
)

type darwinACLState struct {
	entries    uint32
	firstFlags uint32
}

func TestDarwinRejectsAllowACLsDespitePrivateModeBits(t *testing.T) {
	t.Parallel()

	for _, directory := range []bool{false, true} {
		name := "file"
		if directory {
			name = "directory"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			rejectDarwinAllowACL(t, directory)
		})
	}
}

func rejectDarwinAllowACL(t *testing.T, directory bool) {
	t.Helper()

	path := filepath.Join(privateTempDir(t), "private", "config.json")
	settings := profileSettings()
	if err := config.Save(path, &settings); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	target := path
	mode := fixturePrivateFileMode
	flags := uint32(fixtureAllow)
	if directory {
		target = filepath.Dir(path)
		mode = fixturePrivateDirectoryMode
		flags |= fixtureFileInherit | fixtureDirectoryInherit
	}
	setDarwinACLFixture(t, target, flags, fixtureReadData|fixtureWriteData)
	t.Cleanup(func() { setDarwinACLFixture(t, target, 0, 0) })
	if err = os.Chmod(target, mode); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(target)
	if err != nil || info.Mode().Perm() != mode {
		t.Fatalf("private Unix mode fixture failed: %v", err)
	}
	before := readDarwinACLFixture(t, target)
	if before.entries != 1 {
		t.Fatal("chmod unexpectedly removed the real Everyone allow ACL fixture")
	}
	if err = config.Save(path, &settings); err == nil || !strings.Contains(err.Error(), "darwin ACL") {
		t.Fatalf("save must reject ACL authority before writing: %v", err)
	}
	if !directory {
		if _, loadErr := config.Load(path); loadErr == nil || !strings.Contains(loadErr.Error(), "darwin ACL") {
			t.Fatalf("load must reject ACL authority before reading content: %v", loadErr)
		}
	}
	if after := readDarwinACLFixture(t, target); after != before {
		t.Fatal("refused operation modified an existing object's ACL")
	}
	preserved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(original, preserved) {
		t.Fatal("refused save changed configuration contents")
	}
}

func TestDarwinPrivateCreationClearsInheritedACLsWithoutChangingParent(t *testing.T) {
	t.Parallel()

	base := privateTempDir(t)
	setDarwinACLFixture(t, base, fixtureDeny|fixtureFileInherit|fixtureDirectoryInherit, fixtureDelete)
	t.Cleanup(func() { setDarwinACLFixture(t, base, 0, 0) })
	parentACL := readDarwinACLFixture(t, base)
	probe := filepath.Join(base, "inheritance-probe")
	if err := os.Mkdir(probe, fixturePrivateDirectoryMode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { setDarwinACLFixture(t, probe, 0, 0) })
	probeACL := readDarwinACLFixture(t, probe)
	if probeACL.entries != 1 || probeACL.firstFlags&fixtureInherited == 0 {
		t.Fatal("native ACL fixture did not actually inherit to a newly created directory")
	}
	path := filepath.Join(base, "first", "second", "config.json")
	settings := profileSettings()
	if err := config.Save(path, &settings); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{filepath.Join(base, "first"), filepath.Dir(path), path} {
		if acl := readDarwinACLFixture(t, name); acl.entries != 0 {
			t.Fatalf("new private object retained inherited ACL entries: %s", name)
		}
	}
	if after := readDarwinACLFixture(t, base); after != parentACL {
		t.Fatal("private creation changed the existing parent's deny-only ACL")
	}
}

func TestDarwinClearNewPreservesCallerModeAndOwnership(t *testing.T) {
	t.Parallel()

	parentPath := privateTempDir(t)
	parent, err := os.Open(parentPath)
	if err != nil {
		t.Fatal(err)
	}
	defer parent.Close()
	if err = darwinacl.Check(parent); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(parentPath, "new-empty-file")
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, fixturePrivateFileMode)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err = file.Chmod(fixtureSharedFileMode); err != nil {
		t.Fatal(err)
	}
	before, err := file.Stat()
	if err != nil {
		t.Fatal(err)
	}
	beforeNative, ok := before.Sys().(*syscall.Stat_t)
	if !ok {
		t.Fatal("cannot inspect the new Darwin fixture's native ownership")
	}
	setDarwinACLFixture(t, path, fixtureAllow, fixtureReadData|fixtureWriteData)
	if err = darwinacl.Check(file); err == nil {
		t.Fatal("shared ACL check accepted the real Everyone allow fixture")
	}
	if err = darwinacl.ClearNew(file); err != nil {
		t.Fatal(err)
	}
	if err = darwinacl.Check(file); err != nil {
		t.Fatalf("shared ACL clearing retained an allow grant: %v", err)
	}
	after, err := file.Stat()
	if err != nil {
		t.Fatal(err)
	}
	afterNative, ok := after.Sys().(*syscall.Stat_t)
	if !ok {
		t.Fatal("cannot inspect cleared Darwin fixture ownership")
	}
	if after.Mode() != before.Mode() || afterNative.Uid != beforeNative.Uid || afterNative.Gid != beforeNative.Gid {
		t.Fatal("ACL clearing changed mode or ownership instead of leaving caller policy intact")
	}
	if after.Size() != 0 || readDarwinACLFixture(t, path).entries != 0 {
		t.Fatal("ACL clearing did not preserve the empty object and remove its ACL")
	}
}

func TestDarwinNativeACLCallsPreserveBadDescriptorError(t *testing.T) {
	t.Parallel()

	path := filepath.Join(privateTempDir(t), "closed-empty-file")
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, fixturePrivateFileMode)
	if err != nil {
		t.Fatal(err)
	}
	if err = file.Close(); err != nil {
		t.Fatal(err)
	}
	if checkErr := darwinacl.Check(file); !errors.Is(checkErr, unix.EBADF) {
		t.Fatalf("native ACL check lost captured errno identity: %v", checkErr)
	}
	if clearErr := darwinacl.ClearNew(file); !errors.Is(clearErr, unix.EBADF) {
		t.Fatalf("native ACL clearing lost captured errno identity: %v", clearErr)
	}
}

func setDarwinACLFixture(t *testing.T, path string, flags, rights uint32) {
	t.Helper()

	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	count := uint32(1)
	securityBytes := fixtureFilesecBytes + fixtureACEBytes
	if flags == 0 {
		count = math.MaxUint32
		securityBytes = fixtureFilesecBytes
	}
	buffer := make([]byte, fixtureReferenceBytes+securityBytes)
	binary.NativeEndian.PutUint32(buffer[:fixtureWordBytes], fixtureReferenceBytes)
	binary.NativeEndian.PutUint32(buffer[fixtureWordBytes:fixtureReferenceBytes], uint32(securityBytes))
	security := buffer[fixtureReferenceBytes:]
	binary.NativeEndian.PutUint32(security[:fixtureWordBytes], fixtureFilesecMagic)
	binary.NativeEndian.PutUint32(security[fixtureCountOffset:fixtureFlagsOffset], count)
	if flags != 0 {
		// The reserved Everyone UUID is documented by mbr_check_membership(3).
		everyone, decodeErr := hex.DecodeString("abcdefabcdefabcdefabcdef0000000c")
		if decodeErr != nil {
			t.Fatal(decodeErr)
		}
		copy(security[fixtureFilesecBytes:fixtureFilesecBytes+fixtureUUIDBytes], everyone)
		binary.NativeEndian.PutUint32(
			security[fixtureFilesecBytes+fixtureUUIDBytes:fixtureFilesecBytes+fixtureUUIDBytes+fixtureWordBytes],
			flags,
		)
		binary.NativeEndian.PutUint32(security[fixtureFilesecBytes+fixtureUUIDBytes+fixtureWordBytes:], rights)
	}
	attributes := unix.Attrlist{Bitmapcount: unix.ATTR_BIT_MAP_COUNT, Commonattr: unix.ATTR_CMN_EXTENDED_SECURITY}
	callDarwinACLFixture(t, file, "fsetattrlist", &attributes, buffer)
}

func readDarwinACLFixture(t *testing.T, path string) darwinACLState {
	t.Helper()

	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	attributes := unix.Attrlist{Bitmapcount: unix.ATTR_BIT_MAP_COUNT, Commonattr: unix.ATTR_CMN_EXTENDED_SECURITY}
	var buffer [fixtureBufferBytes]byte
	callDarwinACLFixture(t, file, "fgetattrlist", &attributes, buffer[:])
	returned := int64(binary.NativeEndian.Uint32(buffer[:fixtureWordBytes]))
	offset := int64(binary.NativeEndian.Uint32(buffer[fixtureWordBytes : 2*fixtureWordBytes]))
	length := int64(binary.NativeEndian.Uint32(buffer[2*fixtureWordBytes : fixtureWordBytes+fixtureReferenceBytes]))
	start := fixtureWordBytes + offset
	if returned > int64(len(buffer)) || start < fixtureWordBytes+fixtureReferenceBytes || start+length > returned {
		t.Fatal("invalid native ACL fixture response bounds")
	}
	if length == 0 {
		return darwinACLState{}
	}
	if length < fixtureFilesecBytes {
		t.Fatal("truncated native ACL fixture response")
	}
	security := buffer[start : start+length]
	count := binary.NativeEndian.Uint32(security[fixtureCountOffset:fixtureFlagsOffset])
	if count == math.MaxUint32 {
		return darwinACLState{}
	}
	if count > fixtureMaxACLEntries || uint64(length) != fixtureFilesecBytes+uint64(count)*fixtureACEBytes {
		t.Fatal("invalid native ACL fixture entry count")
	}
	state := darwinACLState{entries: count}
	if count != 0 {
		state.firstFlags = binary.NativeEndian.Uint32(
			security[fixtureFilesecBytes+fixtureUUIDBytes : fixtureFilesecBytes+fixtureUUIDBytes+fixtureWordBytes],
		)
	}

	return state
}

func callDarwinACLFixture(t *testing.T, file *os.File, symbol string, attributes *unix.Attrlist, buffer []byte) {
	t.Helper()

	handle, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		t.Fatal(err)
	}
	address, lookupErr := purego.Dlsym(handle, symbol)
	if lookupErr != nil {
		closeErr := purego.Dlclose(handle)
		t.Fatalf("resolve native darwin ACL fixture %s: %v; close: %v", symbol, lookupErr, closeErr)
	}
	result, _, nativeErrno := purego.SyscallN(
		address,
		file.Fd(),
		uintptr(unsafe.Pointer(attributes)),
		uintptr(unsafe.Pointer(&buffer[0])),
		uintptr(len(buffer)),
		0,
	)
	runtime.KeepAlive(file)
	closeErr := purego.Dlclose(handle)
	if result != 0 || closeErr != nil {
		t.Fatalf("native darwin ACL fixture %s: errno=%v; close: %v", symbol,
			unix.Errno(nativeErrno&math.MaxUint32), closeErr)
	}
}
