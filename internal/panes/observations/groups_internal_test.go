package observations

import (
	"strings"
	"testing"

	v1 "github.com/omniviewdev/systems-broker/api/v1"
)

const (
	statusOK       = v1.ResourceGroupFieldStatus_RESOURCE_GROUP_FIELD_STATUS_OK
	statusDisabled = v1.ResourceGroupFieldStatus_RESOURCE_GROUP_FIELD_STATUS_CONTROLLER_DISABLED
	statusDenied   = v1.ResourceGroupFieldStatus_RESOURCE_GROUP_FIELD_STATUS_PERMISSION_DENIED
	statusMissing  = v1.ResourceGroupFieldStatus_RESOURCE_GROUP_FIELD_STATUS_MISSING
)

// Unlimited, disabled, denied, missing, and a measured zero must all read differently.
func TestGroupLimitsKeepEveryStateDistinct(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"unlimited": limitText(&v1.ResourceGroupLimit{Status: statusOK, Unlimited: true}, true),
		"disabled":  limitText(&v1.ResourceGroupLimit{Status: statusDisabled}, true),
		"denied":    limitText(&v1.ResourceGroupLimit{Status: statusDenied}, true),
		"missing":   limitText(&v1.ResourceGroupLimit{Status: statusMissing}, true),
		"zero":      limitText(&v1.ResourceGroupLimit{Status: statusOK, Value: new(uint64)}, true),
	}
	seen := map[string]string{}
	for name, text := range cases {
		if other, dup := seen[text]; dup {
			t.Errorf("%s and %s both render as %q", name, other, text)
		}
		seen[text] = name
	}
	if !strings.Contains(cases["unlimited"], "unlimited") || strings.Contains(cases["denied"], "0") {
		t.Errorf("limit texts = %v", cases)
	}
	if got := groupBytes(statusDenied, false, 0); got != "denied" {
		t.Errorf("denied bytes = %q", got)
	}
	if got := groupBytes(statusOK, false, 0); got != absentText {
		t.Errorf("ok but absent bytes = %q", got)
	}
}

func groupWithUsage(id, usage, end uint64) *v1.Record {
	return &v1.Record{Id: "g", Value: &v1.Record_ResourceGroup{ResourceGroup: &v1.ResourceGroup{
		Ref:                &v1.ResourceGroupRef{ObjectId: id},
		Cpu:                &v1.ResourceGroupCPU{StatStatus: statusOK, UsageUsec: &usage},
		ReadEndMonotonicNs: &end,
	}}}
}

func TestGroupCPURateNeedsTwoReadsOfTheSameLifetime(t *testing.T) {
	t.Parallel()
	model := New(nil, 0)
	model.updateGroupCPU([]*v1.Record{groupWithUsage(7, 1_000_000, 10_000_000_000)})
	if _, known := model.groups.cores[7]; known {
		t.Fatal("first read produced a rate")
	}
	// 0.5 s of CPU over 1 s of window is half a core.
	model.updateGroupCPU([]*v1.Record{groupWithUsage(7, 1_500_000, 11_000_000_000)})
	if got := model.groups.cores[7]; got < 0.49 || got > 0.51 {
		t.Fatalf("cores = %v", got)
	}
	model.updateGroupCPU([]*v1.Record{groupWithUsage(8, 9_000_000, 12_000_000_000)}) // a replaced group
	if _, known := model.groups.cores[8]; known {
		t.Fatal("a new group lifetime inherited a rate")
	}
	model.updateGroupCPU([]*v1.Record{groupWithUsage(8, 100, 13_000_000_000)}) // counter went backwards
	if _, known := model.groups.cores[8]; known {
		t.Fatal("a reset counter produced a rate")
	}
}

func TestGroupRootValidationMatchesTheBroker(t *testing.T) {
	t.Parallel()
	for root, want := range map[string]bool{
		".": true, "system.slice": true, "machine.slice/lxc": true,
		"": false, "/abs": false, "a//b": false, "a/../b": false, "./a": false, "a\x1b": false,
	} {
		if got := validRootText(root); got != want {
			t.Errorf("validRootText(%q) = %v", root, got)
		}
	}
}
