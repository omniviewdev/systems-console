package processes

import (
	"strings"
	"testing"

	v1 "github.com/omniviewdev/systems-broker/api/v1"
)

// A denied list, an unset map, and a missing inode must not read as measured values.
func TestNamespaceFactsKeepStatusesApart(t *testing.T) {
	t.Parallel()
	text := strings.Join(namespaceFacts(&v1.ProcessNamespaceDetail{
		NestedPids: []uint32{4242, 1}, NestedPidsStatus: v1.Code_OK,
		Namespaces: []*v1.ProcessNamespace{
			{Type: "net", Inode: new(uint64(4026531833)), Status: v1.Code_OK},
			{Type: "time", Status: v1.Code_UNSUPPORTED},
			{Type: "user", Status: v1.Code_PERMISSION_DENIED},
		},
		UidMapStatus: v1.Code_OK,
		GidMap:       []*v1.ProcessIDMapRange{{Inside: 0, Outside: 100000, Count: 65536}}, GidMapStatus: v1.Code_OK,
	}), "\n")
	for _, want := range []string{
		"4242 1", "net: 4026531833", "time: unsupported on this platform", "user: denied by the OS",
		"UID map: unset (identity)", "GID map: 0→100000+65536",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	denied := strings.Join(namespaceFacts(&v1.ProcessNamespaceDetail{
		NestedPidsStatus: v1.Code_PERMISSION_DENIED, UidMapStatus: v1.Code_PERMISSION_DENIED,
		GidMapStatus: v1.Code_PERMISSION_DENIED,
	}), "\n")
	if strings.Contains(denied, "unset") || !strings.Contains(denied, "UID map: denied by the OS") {
		t.Errorf("a denied map read as unset:\n%s", denied)
	}
}

func TestFileExtrasOmitAbsentDeviceNumbers(t *testing.T) {
	t.Parallel()
	if got := fileExtras(&v1.ProcessFile{}); got != "" {
		t.Errorf("empty file extras = %q", got)
	}
	got := fileExtras(&v1.ProcessFile{
		DeviceMajor: new(
			uint32(0),
		),
		DeviceMinor:   new(uint32(0)),
		AnonInodeType: new("eventfd"),
		TunInterface:  new("tap100i0"),
	})
	if !strings.Contains(got, "dev 0:0") || !strings.Contains(got, "anon eventfd") ||
		!strings.Contains(got, "tun tap100i0") {
		t.Errorf("extras = %q", got)
	}
	if strings.Contains(fileExtras(&v1.ProcessFile{DeviceMajor: new(uint32(8))}), "dev") {
		t.Error("a device with a major but no minor was shown")
	}
}
