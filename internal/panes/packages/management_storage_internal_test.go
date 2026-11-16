package packages

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"
)

func TestManagementQuarantinedReceiptKeepsUnknownTargetReadOnly(t *testing.T) {
	t.Parallel()
	model, api := managementTestModel(t)
	api.job = managementQuarantinedTestJob(api)
	runManagementTestCommand(t, model, model.selectSubtab(subtabJobs))
	if !strings.Contains(model.View().Content, "Target unknown · storage evidence lost · may have submitted") {
		t.Fatal("registry-only receipt hid target loss or possible native submission")
	}
	cells := make([]string, 3)
	jobRows([]*v1.PackageJobReceipt{api.job}).Cells(0, cells)
	if cells[0] != "Target unknown" || cells[1] != "INDETERMINATE" || cells[2] != "MAY_HAVE_SUBMITTED" {
		t.Fatal("quarantine row invented target or collapsed independent ambiguity facets")
	}
	managementTestKey(t, model, tea.KeyPressMsg{Code: tea.KeyEnter})
	lines := strings.Join(model.jobDetailLines(), "\n")
	for _, want := range []string{"job-1", "Storage evidence lost", "unknown (INDETERMINATE)", "Barrier", "Effects", "MAY_HAVE_SUBMITTED", "Never retry or replay"} {
		if !strings.Contains(lines, want) {
			t.Errorf("quarantined receipt lost known binding or uncertainty %q", want)
		}
	}
	for _, absent := range []string{"sample", "reviewed-profile", "code-digest", "config-digest", "catalogue-only"} {
		if strings.Contains(lines, absent) {
			t.Errorf("quarantined receipt fabricated lost target/code context %q", absent)
		}
	}
	if model.CapturesInput() || model.management.pollCancel != nil || activeJob(api.job) {
		t.Fatal("quarantined evidence captured global navigation or pretended to be active native work")
	}
	managementTestKey(t, model, packageKey('d'))
	technical := strings.Join(model.managementDetailLines(), "\n")
	for _, binding := range []string{"owner-1", "store-1", "provider-native", "intent-digest"} {
		if !strings.Contains(technical, binding) {
			t.Errorf("explicit quarantined evidence lost known binding %q", binding)
		}
	}
	managementTestKey(t, model, tea.KeyPressMsg{Code: tea.KeyEscape})
	managementTestKey(t, model, tea.KeyPressMsg{Code: tea.KeyEscape})
	managementTestKey(t, model, packageKey('u'))
	if api.proposeCalls != 0 || api.submitCalls != 0 {
		t.Fatal("quarantined receipt enabled execution or replay")
	}
}

func TestManagementQuarantinedKeyLookupDoesNotResolveSubmissionOrReplay(t *testing.T) {
	t.Parallel()
	model, api := managementTestModel(t)
	api.submitErr = &client.PackageSubmissionError{
		Cause: errors.New("lost acknowledgement"), PossibleSubmission: true,
		Key: &v1.PackageJobKey{AttemptToken: "owner-issued-token", IntentDigest: "intent-digest"},
	}
	loadManagementUpdates(t, model)
	approveManagementTestProposal(t, model, api)
	api.job = managementQuarantinedTestJob(api)
	managementTestKey(t, model, packageKey('l'))
	if !model.management.possibleSubmission || model.management.recovery == nil ||
		!model.selectedJob().GetStorageQuarantined() {
		t.Fatal("registry-only key lookup falsely settled submission or erased recovery binding")
	}
	if api.submitCalls != 1 || api.getCalls != 1 || model.management.pollCancel != nil {
		t.Fatal("quarantined lookup retried native submission or began automatic polling")
	}
	if !strings.Contains(model.managementFooter(), "never retry or replay") {
		t.Fatal("quarantined recovery offered an execution action")
	}
}

func managementQuarantinedTestJob(api *managementTestAPI) *v1.PackageJobReceipt {
	return &v1.PackageJobReceipt{
		Ref: &v1.PackageJobRef{
			OwnerId:    api.discovery.GetOwner().GetOwnerId(),
			StoreEpoch: api.discovery.GetOwner().GetStoreEpoch(),
			JobId:      "job-1",
		},
		Identity: &v1.PackageExecutionIdentity{
			Owner:              api.discovery.GetOwner(),
			ProviderInstanceId: "provider-native",
		},
		IntentDigest:       "intent-digest",
		AttemptTokenDigest: "attempt-token-digest",
		Sequence:           2,
		Phase:              v1.PackageJobPhase_PACKAGE_JOB_PHASE_INDETERMINATE,
		Submission:         v1.PackageJobSubmission_PACKAGE_JOB_SUBMISSION_MAY_HAVE_SUBMITTED,
		NativeResult: &v1.PackageNativeResult{
			Outcome: v1.PackageNativeOutcome_PACKAGE_NATIVE_OUTCOME_INDETERMINATE,
		},
		Verification: &v1.PackageTargetVerification{
			Status: v1.PackageVerificationStatus_PACKAGE_VERIFICATION_STATUS_INDETERMINATE,
		},
		Output:                      &v1.PackageJobOutput{},
		Cancellation:                v1.PackageCancellationSupport_PACKAGE_CANCELLATION_SUPPORT_UNSUPPORTED,
		AmbiguityReason:             "authenticated registry survived; private intent and receipt evidence lost",
		RecoveryReason:              "retain the unresolved durable barrier; no target reconstruction or replay",
		AttemptTokenExpiresUnixNano: api.proposal.GetAttemptTokenExpiresUnixNano(),
		AuthenticatedActor:          "native-uid:501",
		ContinuingEffectsUnknown:    true,
		ActiveBarrier:               true,
		StorageQuarantined:          true,
	}
}
