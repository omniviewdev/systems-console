// Package darwinacl checks and clears native Darwin ACLs through held file descriptors.
// Ownership, mode, and creation-policy checks remain the caller's responsibility.
package darwinacl

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"runtime"
	"unsafe"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/unix"
)

// These sizes and tags are the public Darwin attrreference_t / kauth_filesec /
// kauth_ace ABI, not ACL text or the on-disk extended-attribute representation.
const (
	darwinWordBytes          = 4
	darwinUUIDBytes          = 16
	darwinAttributeRefBytes  = 2 * darwinWordBytes
	darwinFilesecCountOffset = darwinWordBytes + 2*darwinUUIDBytes
	darwinFilesecFlagsOffset = darwinFilesecCountOffset + darwinWordBytes
	darwinFilesecHeaderBytes = darwinFilesecFlagsOffset + darwinWordBytes
	darwinACEBytes           = darwinUUIDBytes + 2*darwinWordBytes
	darwinMaxACLEntries      = 128
	darwinACLBufferBytes     = darwinWordBytes + darwinAttributeRefBytes +
		darwinFilesecHeaderBytes + darwinMaxACLEntries*darwinACEBytes
	darwinFilesecMagic = 0x012cc16d
	darwinACEKindMask  = 0xf
	darwinACEPermit    = 1
	darwinACEDeny      = 2
)

// Check rejects every nonzero allow ACE, including owner-only and inherit-only
// grants, because mode bits do not constrain Darwin ACLs and UUID lookup can fail.
// Deny-only ACLs and absent ACLs are accepted. Check never changes the object.
func Check(file *os.File) error {
	attributes := unix.Attrlist{
		Bitmapcount: unix.ATTR_BIT_MAP_COUNT,
		Commonattr:  unix.ATTR_CMN_EXTENDED_SECURITY,
	}
	var buffer [darwinACLBufferBytes]byte
	if callErr := callAttribute(file, "fgetattrlist", &attributes, buffer[:]); callErr != nil {
		return callErr
	}

	return validateDarwinACL(buffer[:])
}

// ClearNew removes the ACL without changing Unix mode bits or ownership.
// The caller must supply a newly created, empty, owned file or directory and must
// validate the held parent's mode, ownership, and ACL before creating it. Existing
// objects must never be passed here. Recheck permissions before writing content.
func ClearNew(file *os.File) error {
	attributes := unix.Attrlist{
		Bitmapcount: unix.ATTR_BIT_MAP_COUNT,
		Commonattr:  unix.ATTR_CMN_EXTENDED_SECURITY,
	}
	var buffer [darwinAttributeRefBytes + darwinFilesecHeaderBytes]byte
	binary.NativeEndian.PutUint32(buffer[:darwinWordBytes], darwinAttributeRefBytes)
	binary.NativeEndian.PutUint32(buffer[darwinWordBytes:darwinAttributeRefBytes], darwinFilesecHeaderBytes)
	security := buffer[darwinAttributeRefBytes:]
	binary.NativeEndian.PutUint32(security[:darwinWordBytes], darwinFilesecMagic)
	binary.NativeEndian.PutUint32(security[darwinFilesecCountOffset:darwinFilesecFlagsOffset], math.MaxUint32)
	return callAttribute(file, "fsetattrlist", &attributes, buffer[:])
}

func validateDarwinACL(buffer []byte) error {
	fixedBytes := darwinWordBytes + darwinAttributeRefBytes
	if len(buffer) < fixedBytes {
		return errors.New("darwin ACL attribute response is truncated")
	}
	returned := int64(binary.NativeEndian.Uint32(buffer[:darwinWordBytes]))
	offset := int64(binary.NativeEndian.Uint32(buffer[darwinWordBytes : 2*darwinWordBytes]))
	length := int64(binary.NativeEndian.Uint32(buffer[2*darwinWordBytes : fixedBytes]))
	start := darwinWordBytes + offset
	end := start + length
	if returned < int64(fixedBytes) || returned > int64(len(buffer)) ||
		start < int64(fixedBytes) || end > returned {
		return errors.New("darwin ACL attribute response has invalid bounds")
	}
	if length == 0 {
		return nil
	}
	security := buffer[start:end]
	if len(security) < darwinFilesecHeaderBytes ||
		binary.NativeEndian.Uint32(security[:darwinWordBytes]) != darwinFilesecMagic {
		return errors.New("darwin ACL file-security response is invalid")
	}
	count := binary.NativeEndian.Uint32(security[darwinFilesecCountOffset:darwinFilesecFlagsOffset])
	if count == math.MaxUint32 && len(security) == darwinFilesecHeaderBytes {
		return nil
	}
	if count > darwinMaxACLEntries ||
		uint64(len(security)) != darwinFilesecHeaderBytes+uint64(count)*darwinACEBytes {
		return errors.New("darwin ACL entry count or size is invalid")
	}
	for index := range count {
		entry := darwinFilesecHeaderBytes + int(index)*darwinACEBytes
		flags := binary.NativeEndian.Uint32(security[entry+darwinUUIDBytes : entry+darwinUUIDBytes+darwinWordBytes])
		rights := binary.NativeEndian.Uint32(security[entry+darwinUUIDBytes+darwinWordBytes : entry+darwinACEBytes])
		switch flags & darwinACEKindMask {
		case darwinACEDeny:
		case darwinACEPermit:
			if rights != 0 {
				return errors.New("darwin ACL grants additional access; remove allow entries from this path")
			}
		default:
			return errors.New("cannot verify this darwin ACL entry type")
		}
	}

	return nil
}

func callAttribute(file *os.File, symbol string, attributes *unix.Attrlist, buffer []byte) error {
	handle, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return fmt.Errorf("load libSystem darwin attribute API: %w", err)
	}
	address, lookupErr := purego.Dlsym(handle, symbol)
	if lookupErr != nil {
		return errors.Join(fmt.Errorf("resolve darwin attribute %s: %w", symbol, lookupErr), purego.Dlclose(handle))
	}
	// On Darwin, SyscallN captures errno inside its native trampoline, before
	// returning to Go. No separate thread-local errno read or thread pin is needed.
	result, _, nativeErrno := purego.SyscallN(
		address,
		file.Fd(),
		uintptr(unsafe.Pointer(attributes)),
		uintptr(unsafe.Pointer(&buffer[0])),
		uintptr(len(buffer)),
		0,
	)
	runtime.KeepAlive(file)
	var callErr error
	if result != 0 {
		// errno is a C int even though SyscallN returns machine-sized words.
		errno := unix.Errno(nativeErrno & math.MaxUint32)
		if errno == 0 {
			callErr = fmt.Errorf("darwin %s failed without native errno", symbol)
		} else {
			callErr = fmt.Errorf("darwin %s: %w", symbol, errno)
		}
	}

	return errors.Join(callErr, purego.Dlclose(handle))
}
