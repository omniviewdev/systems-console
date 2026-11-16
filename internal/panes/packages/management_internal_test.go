package packages

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"
	"google.golang.org/protobuf/proto"
)

func TestManagementEntryDoesNotChangeCheapInstalledDefault(t *testing.T) {
	t.Parallel()
	model, api := managementTestModel(t)
	if model.Init() != nil || model.subtab != subtabInstalled || model.management.discovery != nil {
		t.Fatal("default pane started management")
	}
	model.View()
	managementTestKey(t, model, packageKey('d'))
	managementTestKey(t, model, tea.KeyPressMsg{Code: tea.KeyEscape})
	if api.discoverCalls != 0 || api.refreshCatalogueCalls != 0 || api.refreshUpdatesCalls != 0 ||
		model.CapturesInput() {
		t.Fatal("read-only installed navigation acquired management authority")
	}
	runManagementTestCommand(t, model, model.selectSubtab(subtabAvailable))
	if api.discoverCalls != 1 || api.searchCalls != 1 || api.refreshCatalogueCalls != 0 ||
		api.refreshUpdatesCalls != 0 {
		t.Fatal("explicit entry must discover and read cache without refreshing")
	}
}

func TestManagementCatalogueSearchAndPagingRemainCacheOnly(t *testing.T) {
	t.Parallel()
	model, api := managementTestModel(t)
	runManagementTestCommand(t, model, model.selectSubtab(subtabAvailable))
	managementTestKey(t, model, packageKey('/'))
	if !model.CapturesInput() {
		t.Fatal("search did not capture typed input")
	}
	model.Update(tea.PasteMsg{Content: strings.Repeat("é", 200)})
	if len(model.management.draft) > maxQueryBytes || api.searchCalls != 1 {
		t.Fatal("typing escaped query budget or issued a request")
	}
	managementTestKey(t, model, tea.KeyPressMsg{Code: tea.KeyEnter})
	if model.CapturesInput() || api.searchCalls != 2 || len(api.lastSearch.GetQuery()) > 256 {
		t.Fatal("explicit search did not read bounded cache")
	}
	managementTestKey(t, model, packageKey('n'))
	if api.cataloguePageCalls != 1 || api.lastCataloguePage.GetCursor() != "catalogue-next" ||
		api.lastCataloguePage.GetSnapshotId() != "catalogue-1" {
		t.Fatal("catalogue page lost immutable snapshot binding")
	}
	managementTestKey(t, model, packageKey('c'))
	if api.lastSearch.GetSource() != v1.PackageCatalogueSource_PACKAGE_CATALOGUE_SOURCE_HOMEBREW_CASK ||
		api.refreshCatalogueCalls != 0 {
		t.Fatal("source toggle ran HTTPS refresh or retained formula authority")
	}
	managementTestKey(t, model, packageKey('r'))
	if api.refreshCatalogueCalls != 1 || api.refreshUpdatesCalls != 0 {
		t.Fatal("explicit catalogue refresh touched native query")
	}
	managementTestKey(t, model, tea.KeyPressMsg{Code: tea.KeyEnter})
	if model.CapturesInput() {
		t.Fatal("read-only catalogue details trapped global navigation")
	}
}

func TestManagementSearchRejectsExcessTermsWithoutRequest(t *testing.T) {
	t.Parallel()
	model, api := managementTestModel(t)
	runManagementTestCommand(t, model, model.selectSubtab(subtabAvailable))
	managementTestKey(t, model, packageKey('/'))
	model.Update(tea.PasteMsg{Content: "one two three four five six seven eight nine"})
	managementTestKey(t, model, tea.KeyPressMsg{Code: tea.KeyEnter})
	if api.searchCalls != 1 || !model.management.searching {
		t.Fatal("over-term query reached SDK")
	}
	managementTestKey(t, model, tea.KeyPressMsg{Code: tea.KeyEscape})
	if model.CapturesInput() || model.management.catalogueQuery != "" {
		t.Fatal("cancel changed committed cached query")
	}
}

func TestManagementNativeQueryRequiresExactProviderAndExplicitRefresh(t *testing.T) {
	t.Parallel()
	model, api := managementTestModel(t)
	runManagementTestCommand(t, model, model.selectSubtab(subtabUpdates))
	if !model.management.selectingProvider || api.refreshUpdatesCalls != 0 {
		t.Fatal("entry implicitly queried a prefix")
	}
	managementTestKey(t, model, tea.KeyPressMsg{Code: tea.KeyEnter})
	if model.management.providerID != "provider-native" || api.refreshUpdatesCalls != 0 {
		t.Fatal("selection implicitly ran native query")
	}
	managementTestKey(t, model, packageKey('r'))
	if api.refreshUpdatesCalls != 1 || api.updatePageCalls != 1 ||
		api.lastUpdatePage.GetProviderInstanceId() != "provider-native" {
		t.Fatal("refresh did not request exact selected native provider")
	}
	managementTestKey(t, model, packageKey('n'))
	managementTestKey(t, model, packageKey('/'))
	model.Update(tea.PasteMsg{Content: "sample"})
	managementTestKey(t, model, tea.KeyPressMsg{Code: tea.KeyEnter})
	if api.refreshUpdatesCalls != 1 || api.updatePageCalls != 3 {
		t.Fatal("cached search/page repeated full-prefix native query")
	}
	lines := strings.Join(model.updateDetailLines(), "\n")
	if !strings.Contains(lines, "10:1+rev") || !strings.Contains(lines, "2_beta") {
		t.Fatal("raw native versions were compared or normalized")
	}
	api.updates.Entries[0].Pinned = nil
	if model.upgradeDisabledReason(model.selectedUpdate()) == "" {
		t.Fatal("unknown pin evidence granted write authority")
	}
	api.updates.Entries[0].Pinned = new(false)
	api.updates.Entries[0].Ref.NativeKind = v1.PackageNativeKind_PACKAGE_NATIVE_KIND_CASK
	if !strings.Contains(model.upgradeDisabledReason(model.selectedUpdate()), "Cask upgrades unavailable") {
		t.Fatal("cask exposed pretend upgrade")
	}
}

func TestManagementReviewNeedsAllDisclosuresAndExactTypedPhrase(t *testing.T) {
	t.Parallel()
	model, api := managementTestModel(t)
	loadManagementUpdates(t, model)
	managementTestKey(t, model, tea.KeyPressMsg{Code: tea.KeyEnter})
	if api.submitCalls != 0 || model.CapturesInput() {
		t.Fatal("Enter applied or read-only details captured input")
	}
	managementTestKey(t, model, tea.KeyPressMsg{Code: tea.KeyEscape})
	managementTestKey(t, model, packageKey('u'))
	if api.proposeCalls != 1 || model.management.proposal == nil || model.CapturesInput() {
		t.Fatal("u did not open read-only effect review")
	}
	managementTestKey(t, model, tea.KeyPressMsg{Code: tea.KeyEnter})
	managementTestKey(t, model, tea.KeyPressMsg{Code: tea.KeyEnd})
	managementTestKey(t, model, packageKey('a'))
	if model.management.approving || api.submitCalls != 0 {
		t.Fatal("Enter or jumping to End bypassed complete disclosure review")
	}
	readManagementReview(t, model)
	managementTestKey(t, model, packageKey('a'))
	if !model.CapturesInput() {
		t.Fatal("approval phrase input did not capture typed characters")
	}
	model.Update(tea.PasteMsg{Content: "wrong phrase"})
	managementTestKey(t, model, tea.KeyPressMsg{Code: tea.KeyEnter})
	if api.submitCalls != 0 {
		t.Fatal("wrong phrase submitted")
	}
	model.management.approval = ""
	model.Update(tea.PasteMsg{Content: api.proposal.GetRequiredConfirmationPhrase()})
	managementTestKey(t, model, tea.KeyPressMsg{Code: tea.KeyEnter})
	if api.submitCalls != 1 || api.lastSubmit.GetApprovalPhrase() != api.proposal.GetRequiredConfirmationPhrase() ||
		api.lastSubmit.GetAttemptToken() != "owner-issued-token" || model.subtab != subtabJobs {
		t.Fatal("exact reviewed approval did not submit original owner-issued intent once")
	}
	if strings.Contains(model.View().Content, "owner-issued-token") {
		t.Fatal("opaque recovery token leaked into terminal view")
	}
}

func TestManagementIncompleteOrExpiredProposalCannotApprove(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"missing disclosure", "expired"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			model, api := managementTestModel(t)
			loadManagementUpdates(t, model)
			if name == "missing disclosure" {
				api.proposal.EffectEnvelope.ExternalRaces = nil
			} else {
				api.proposal.ExpiresUnixNano = time.Now().Add(-time.Minute).UnixNano()
			}
			managementTestKey(t, model, packageKey('u'))
			readManagementReview(t, model)
			managementTestKey(t, model, packageKey('a'))
			if model.management.approving || api.submitCalls != 0 {
				t.Fatal("incomplete or expired envelope authorized approval")
			}
		})
	}
}

func TestManagementPossibleSubmissionOnlyReadsOriginalKey(t *testing.T) {
	t.Parallel()
	model, api := managementTestModel(t)
	api.submitErr = &client.PackageSubmissionError{
		Cause: errors.New("connection lost"), PossibleSubmission: true,
		Key: &v1.PackageJobKey{AttemptToken: "owner-issued-token", IntentDigest: "intent-digest"},
	}
	loadManagementUpdates(t, model)
	approveManagementTestProposal(t, model, api)
	if model.subtab != subtabJobs || !model.management.possibleSubmission || api.submitCalls != 1 || api.getCalls != 0 {
		t.Fatal("transport loss did not stay ambiguous without implicit follow-up")
	}
	api.getErr = &client.Error{Code: v1.Code_NOT_FOUND, Message: "lookup absent"}
	managementTestKey(t, model, packageKey('l'))
	if !model.management.possibleSubmission || api.submitCalls != 1 ||
		api.lastGet.GetKey().GetAttemptToken() != "owner-issued-token" ||
		api.lastGet.GetKey().GetIntentDigest() != "intent-digest" ||
		api.lastGet.GetRef() != nil {
		t.Fatal("absent lookup cleared uncertainty, replayed submission or changed key")
	}
	managementTestKey(t, model, packageKey('r'))
	if !model.management.possibleSubmission {
		t.Fatal("listing jobs falsely proved original submission")
	}
	api.getErr = nil
	managementTestKey(t, model, packageKey('l'))
	if model.management.possibleSubmission || api.submitCalls != 1 || model.selectedJob() == nil {
		t.Fatal("read-only original-key lookup did not recover receipt")
	}
}

func TestManagementRecoveryCannotSwitchOwnerOrPermitAnotherSubmit(t *testing.T) {
	t.Parallel()
	model, api := managementTestModel(t)
	loadManagementUpdates(t, model)
	model.management.possibleSubmission = true
	model.management.recovery = &v1.PackageJobKey{AttemptToken: "owner-issued-token", IntentDigest: "intent-digest"}
	model.management.recoveryOwner = proto.CloneOf(api.discovery.GetOwner())
	managementTestKey(t, model, packageKey('u'))
	if api.proposeCalls != 0 {
		t.Fatal("unresolved submission allowed a new proposal")
	}
	runManagementTestCommand(t, model, model.selectSubtab(subtabJobs))
	api.discovery.Owner = &v1.PackageOwnerIdentity{OwnerId: "other", StoreEpoch: "other-epoch"}
	managementTestKey(t, model, packageKey('l'))
	if api.getCalls != 0 || !model.management.possibleSubmission {
		t.Fatal("recovery switched owners or discarded original uncertainty")
	}
}

func TestManagementLateResultsCannotCrossSourceTabOrHostEpoch(t *testing.T) {
	t.Parallel()
	model, api := managementTestModel(t)
	runManagementTestCommand(t, model, model.selectSubtab(subtabAvailable))
	lateCommand := model.searchCatalogue("")
	late := lateCommand()
	runManagementTestCommand(
		t,
		model,
		model.selectCatalogueSource(v1.PackageCatalogueSource_PACKAGE_CATALOGUE_SOURCE_HOMEBREW_CASK),
	)
	model.Update(late)
	if model.management.cataloguePage.GetSnapshot().
		GetSource() !=
		v1.PackageCatalogueSource_PACKAGE_CATALOGUE_SOURCE_HOMEBREW_CASK {
		t.Fatal("obsolete formula result replaced cask page")
	}
	command := model.searchCatalogue("")
	message := command()
	model.selectSubtab(subtabInstalled)
	model.Update(message)
	if model.management.cataloguePage != nil {
		t.Fatal("late response repopulated abandoned tab")
	}
	model.sessionEpoch++
	model.Update(message)
	if model.management.cataloguePage != nil || api.refreshCatalogueCalls != 0 {
		t.Fatal("old host result changed retained page")
	}
}

func TestManagementPollingBelongsOnlyToSelectedActiveJobsView(t *testing.T) {
	t.Parallel()
	model, api := managementTestModel(t)
	api.job.Phase = v1.PackageJobPhase_PACKAGE_JOB_PHASE_APPLYING
	runManagementTestCommand(t, model, model.selectSubtab(subtabJobs))
	if model.management.pollCancel == nil {
		t.Fatal("active selected job has no view-owned timer")
	}
	message := managementPollMsg{
		ref:          api.job.GetRef(),
		sessionEpoch: model.sessionEpoch,
		viewEpoch:    model.viewEpoch,
		pollEpoch:    model.management.pollEpoch,
	}
	_, command := model.Update(message)
	runManagementTestCommand(t, model, command)
	if api.getCalls != 1 || api.lastGet.GetRef().GetJobId() != "job-1" {
		t.Fatal("poll did not read selected owned job reference")
	}
	model.selectSubtab(subtabInstalled)
	if model.management.pollCancel != nil {
		t.Fatal("leaving Jobs retained a polling timer")
	}
	if _, command = model.Update(message); command != nil || api.getCalls != 1 {
		t.Fatal("stale timer polled outside Jobs")
	}
	api.job.Phase = v1.PackageJobPhase_PACKAGE_JOB_PHASE_INDETERMINATE
	runManagementTestCommand(t, model, model.selectSubtab(subtabJobs))
	if model.management.pollCancel != nil {
		t.Fatal("indeterminate receipt pretended to be a running native phase")
	}
	model.Close()
	if model.management.cancel != nil || model.management.pollCancel != nil {
		t.Fatal("close failed to cancel observation only")
	}
}

func TestManagementRetainedPagesAndQualifiedSelectionStayBounded(t *testing.T) {
	t.Parallel()
	model, api := managementTestModel(t)
	runManagementTestCommand(t, model, model.selectSubtab(subtabAvailable))
	oversized := &v1.PackageCataloguePage{Entries: make([]*v1.PackageCatalogueEntry, managementMaxRows+1)}
	if model.management.fits(oversized) {
		t.Fatal("UI accepted over 512 retained rows")
	}
	oversized = &v1.PackageCataloguePage{
		Entries: []*v1.PackageCatalogueEntry{{Description: strings.Repeat("x", managementMaxBytes)}},
	}
	if model.management.fits(oversized) {
		t.Fatal("UI accepted over one MiB retained data")
	}
	first := api.catalogue.GetEntries()[0]
	second := proto.CloneOf(first)
	second.Ref.CanonicalName = "second"
	api.catalogue.Entries = []*v1.PackageCatalogueEntry{first, second}
	model.management.catalogueTable.Sync(catalogueRows(api.catalogue.GetEntries()))
	model.management.catalogueTable.SetIndex(1, catalogueRows(api.catalogue.GetEntries()))
	selected := model.management.catalogueTable.Selected()
	api.catalogue.Entries = []*v1.PackageCatalogueEntry{second, first}
	model.management.catalogueTable.Sync(catalogueRows(api.catalogue.GetEntries()))
	if model.management.catalogueTable.Selected() != selected || model.management.catalogueTable.Index() != 0 {
		t.Fatal("page replacement lost qualified reference selection")
	}
	foreign := proto.CloneOf(second)
	foreign.Ref.Source = v1.PackageCatalogueSource_PACKAGE_CATALOGUE_SOURCE_HOMEBREW_CASK
	if catalogueRows([]*v1.PackageCatalogueEntry{foreign}).Key(0) == selected {
		t.Fatal("catalogue name alone became identity")
	}
	runManagementTestCommand(t, model, model.selectSubtab(subtabUpdates))
	if model.management.cataloguePage != nil || model.management.updatesPage != nil {
		t.Fatal("tab change retained frontend catalogue rows")
	}
}

func TestManagementJobFacetsAndTrustedStylesRemainSeparate(t *testing.T) {
	t.Parallel()
	model, api := managementTestModel(t)
	api.job.NativeResult = &v1.PackageNativeResult{
		Outcome:  v1.PackageNativeOutcome_PACKAGE_NATIVE_OUTCOME_FAILED,
		Started:  true,
		Exited:   true,
		ExitCode: new(int32(7)),
	}
	api.job.Verification = &v1.PackageTargetVerification{
		Status: v1.PackageVerificationStatus_PACKAGE_VERIFICATION_STATUS_VERIFIED,
		BeforeInstalledVersions: []string{
			"raw-before",
		},
		AfterInstalledVersions: []string{"raw-after"},
		ExpectedCurrentVersion: "raw-expected",
	}
	api.job.ContinuingEffectsUnknown, api.job.ActiveBarrier = true, true
	api.job.Output = &v1.PackageJobOutput{
		StdoutBytes:    1000,
		StderrBytes:    20,
		RetainedBytes:  100,
		DiscardedBytes: 920,
		Truncated:      true,
		Complete:       true,
	}
	api.job.AmbiguityReason = "remote\x1b[31munsafe"
	runManagementTestCommand(t, model, model.selectSubtab(subtabJobs))
	lines := strings.Join(model.jobDetailLines(), "\n")
	for _, want := range []string{"COMPLETED", "FAILED", "VERIFIED", "7", "raw-before", "raw-after", "920 B discarded", "truncated", "Effects", "Barrier"} {
		if !strings.Contains(lines, want) {
			t.Errorf("independent job facet missing: %q", want)
		}
	}
	managementTestKey(t, model, packageKey('d'))
	technical := strings.Join(model.managementDetailLines(), "\n")
	if strings.Contains(technical, "\x1b[31munsafe") || !strings.Contains(technical, "remote") {
		t.Fatal("technical evidence dropped uncertainty or trusted remote terminal control")
	}
	wrapped := strings.Join(wrapManagementLines([]string{"\x1b[31mtrusted\x1b[0m"}, 80), "\n")
	if !strings.Contains(wrapped, "\x1b[31m") {
		t.Fatal("trusted local ANSI was escaped by detail wrapping")
	}
}

func loadManagementUpdates(t *testing.T, model *Model) {
	t.Helper()
	runManagementTestCommand(t, model, model.selectSubtab(subtabUpdates))
	managementTestKey(t, model, tea.KeyPressMsg{Code: tea.KeyEnter})
	managementTestKey(t, model, packageKey('r'))
}

func readManagementReview(t *testing.T, model *Model) {
	t.Helper()
	managementTestKey(t, model, tea.KeyPressMsg{Code: tea.KeyHome})
	for range 512 {
		if model.management.reviewSeen >= len(model.upgradeReviewLines()) {
			return
		}
		managementTestKey(t, model, tea.KeyPressMsg{Code: tea.KeyPgDown})
	}
	t.Fatal("complete bounded proposal could not be reviewed")
}

func approveManagementTestProposal(t *testing.T, model *Model, api *managementTestAPI) {
	t.Helper()
	managementTestKey(t, model, packageKey('u'))
	readManagementReview(t, model)
	managementTestKey(t, model, packageKey('a'))
	model.Update(tea.PasteMsg{Content: api.proposal.GetRequiredConfirmationPhrase()})
	managementTestKey(t, model, tea.KeyPressMsg{Code: tea.KeyEnter})
}

func managementTestKey(t *testing.T, model *Model, key tea.KeyPressMsg) {
	t.Helper()
	_, command := model.Update(key)
	runManagementTestCommand(t, model, command)
}

func runManagementTestCommand(t *testing.T, model *Model, command tea.Cmd) {
	t.Helper()
	for range 8 {
		if command == nil || !model.management.loading {
			return
		}
		message := command()
		_, command = model.Update(message)
	}
	t.Fatal("management command chain did not settle")
}

func managementTestModel(t *testing.T) (*Model, *managementTestAPI) {
	t.Helper()
	owner := &v1.PackageOwnerIdentity{
		OwnerId:        "owner-1",
		StoreEpoch:     "store-1",
		PolicyRevision: "policy-1",
		Authentication: v1.PackageOwnerAuthentication_PACKAGE_OWNER_AUTHENTICATION_SAME_NATIVE_UID,
	}
	identity := &v1.PackageExecutionIdentity{
		Owner:                 owner,
		ProviderInstanceId:    "provider-native",
		EngineKind:            "homebrew",
		EngineVersion:         new("5.0"),
		EngineVersionEvidence: v1.PackageEngineVersionEvidence_PACKAGE_ENGINE_VERSION_EVIDENCE_REVIEWED_PROFILE,
		ExecutionProfileId:    "reviewed-profile",
		CodeDigest:            "code-digest",
		ConfigDigest:          "config-digest",
		ContextDigest:         "context-digest",
	}
	allowed := &v1.PackagePolicy{Status: v1.PackagePolicyStatus_PACKAGE_POLICY_STATUS_ALLOWED, Reason: "explicit grant"}
	snapshot := &v1.PackageCatalogueSnapshot{
		Source:     v1.PackageCatalogueSource_PACKAGE_CATALOGUE_SOURCE_HOMEBREW_FORMULA,
		SnapshotId: "catalogue-1",
		Complete:   true,
		EntryCount: 65536,
	}
	selection := &v1.PackageUpdateRef{
		ProviderInstanceId: "provider-native",
		SnapshotId:         "native-1",
		NativeKind:         v1.PackageNativeKind_PACKAGE_NATIVE_KIND_FORMULA,
		CanonicalName:      "sample",
	}
	updateSnapshot := &v1.PackageUpdateSnapshot{
		SnapshotId: "native-1",
		Identity:   identity,
		Complete:   true,
		EntryCount: new(uint32(1)),
	}
	api := &managementTestAPI{
		discovery: &v1.PackageManagementDiscoverResult{
			Owner:                 owner,
			PublicCataloguePolicy: allowed,
			Catalogues:            []*v1.PackageCatalogueSnapshot{snapshot},
			Providers: []*v1.PackageManagedProvider{
				{
					ProviderInstanceId:   "provider-native",
					Family:               "homebrew",
					DisplayScope:         "owned prefix",
					Identity:             identity,
					QueryPolicy:          allowed,
					FormulaUpgradePolicy: allowed,
				},
			},
		},
		catalogue: &v1.PackageCataloguePage{
			Snapshot:   snapshot,
			NextCursor: "catalogue-next",
			Entries: []*v1.PackageCatalogueEntry{{Ref: &v1.PackageCatalogueRef{
				Source:        snapshot.GetSource(),
				SnapshotId:    snapshot.GetSnapshotId(),
				NativeKind:    v1.PackageNativeKind_PACKAGE_NATIVE_KIND_FORMULA,
				CanonicalName: "sample",
			}, NativeVersion: "catalogue-only"}},
		},
		updates: &v1.PackageUpdatesPage{
			Snapshot:   updateSnapshot,
			NextCursor: "native-next",
			Entries: []*v1.PackageUpdateEntry{
				{
					Ref:               selection,
					InstalledVersions: []string{"10:1+rev"},
					CurrentVersion:    "2_beta",
					Pinned:            new(false),
					Head:              new(false),
					Eligibility:       v1.PackageUpdateEligibility_PACKAGE_UPDATE_ELIGIBILITY_FORMULA_CANDIDATE,
				},
			},
		},
		proposal: &v1.PackageUpgradeProposal{
			ProposalId:   "proposal-1",
			IntentDigest: "intent-digest",
			Identity:     identity,
			Selection:    selection,
			ObservedInstalledVersions: []string{
				"10:1+rev",
			},
			ObservedCurrentVersion: "2_beta",
			DefinitionDigest:       "definition-digest",
			CreatedUnixNano:        time.Now().UnixNano(),
			ExpiresUnixNano: time.Now().
				Add(4 * time.Minute).
				UnixNano(),
			AttemptToken:                "owner-issued-token",
			AttemptTokenExpiresUnixNano: time.Now().Add(4 * time.Minute).UnixNano(),
			RequiredConfirmationPhrase:  "APPROVE formula sample ON owned prefix",
			AuthenticatedActor:          "native-uid:501",
			EffectEnvelope:              managementTestEnvelope(),
		},
		job: &v1.PackageJobReceipt{
			Ref: &v1.PackageJobRef{
				OwnerId:    owner.GetOwnerId(),
				StoreEpoch: owner.GetStoreEpoch(),
				JobId:      "job-1",
			},
			Identity:     identity,
			IntentDigest: "intent-digest",
			Selection:    selection,
			Sequence:     1,
			Phase:        v1.PackageJobPhase_PACKAGE_JOB_PHASE_COMPLETED,
			Submission:   v1.PackageJobSubmission_PACKAGE_JOB_SUBMISSION_SUBMITTED,
		},
	}
	model := New(nil)
	model.active, model.ctx, model.sessionEpoch = true, t.Context(), 10
	model.management.api = api
	model.Resize(80, 24)
	t.Cleanup(func() { model.Close() })
	return model, api
}

func managementTestEnvelope() *v1.PackageEffectEnvelope {
	boundary := func(name string) *v1.PackageEffectBoundary {
		return &v1.PackageEffectBoundary{
			Control:    v1.PackageEffectControl_PACKAGE_EFFECT_CONTROL_NOT_CONTAINED,
			Disclosure: name + ": native provider can perform dependency, repair, source build, user code, network and cache effects. No sandbox or exact frozen changeset is claimed.",
		}
	}
	return &v1.PackageEffectEnvelope{
		Quality: v1.PackageEffectEnvelopeQuality_PACKAGE_EFFECT_ENVELOPE_QUALITY_NATIVE_CURRENT_POLICY,
		Code: boundary(
			"Code",
		),
		Network:      boundary("Network"),
		Cache:        boundary("Cache"),
		Dependencies: boundary("Dependencies"),
		Scripts: boundary(
			"Scripts",
		),
		Cleanup:       boundary("Cleanup"),
		Elevation:     boundary("Elevation"),
		ExternalRaces: boundary("External races"),
	}
}

type managementTestAPI struct {
	discovery             *v1.PackageManagementDiscoverResult
	catalogue             *v1.PackageCataloguePage
	updates               *v1.PackageUpdatesPage
	proposal              *v1.PackageUpgradeProposal
	job                   *v1.PackageJobReceipt
	submitErr             error
	getErr                error
	lastSearch            *v1.PackageCatalogueSearchRequest
	lastCataloguePage     *v1.PackageCataloguePageRequest
	lastUpdatePage        *v1.PackageUpdatesPageRequest
	lastSubmit            *v1.PackageUpgradeSubmitRequest
	lastGet               *v1.PackageJobGetRequest
	discoverCalls         int
	refreshCatalogueCalls int
	searchCalls           int
	cataloguePageCalls    int
	refreshUpdatesCalls   int
	updatePageCalls       int
	proposeCalls          int
	submitCalls           int
	getCalls              int
	listCalls             int
}

func (api *managementTestAPI) DiscoverPackageManagement(context.Context) (*v1.PackageManagementDiscoverResult, error) {
	api.discoverCalls++
	return api.discovery, nil
}

func (api *managementTestAPI) RefreshPackageCatalogue(
	_ context.Context,
	source v1.PackageCatalogueSource,
) (*v1.PackageCatalogueSnapshot, error) {
	api.refreshCatalogueCalls++
	return api.catalogueFor(source).GetSnapshot(), nil
}

func (api *managementTestAPI) SearchPackageCatalogue(
	_ context.Context,
	request *v1.PackageCatalogueSearchRequest,
) (*v1.PackageCataloguePage, error) {
	api.searchCalls++
	api.lastSearch = request
	return api.catalogueFor(request.GetSource()), nil
}

func (api *managementTestAPI) PagePackageCatalogue(
	_ context.Context,
	request *v1.PackageCataloguePageRequest,
) (*v1.PackageCataloguePage, error) {
	api.cataloguePageCalls++
	api.lastCataloguePage = request
	return api.catalogueFor(request.GetSource()), nil
}

func (api *managementTestAPI) catalogueFor(source v1.PackageCatalogueSource) *v1.PackageCataloguePage {
	result := proto.CloneOf(api.catalogue)
	result.Snapshot.Source = source
	for _, entry := range result.GetEntries() {
		entry.Ref.Source = source
		if source == v1.PackageCatalogueSource_PACKAGE_CATALOGUE_SOURCE_HOMEBREW_CASK {
			entry.Ref.NativeKind = v1.PackageNativeKind_PACKAGE_NATIVE_KIND_CASK
		}
	}
	return result
}

func (api *managementTestAPI) RefreshPackageUpdates(context.Context, string) (*v1.PackageUpdateSnapshot, error) {
	api.refreshUpdatesCalls++
	return api.updates.GetSnapshot(), nil
}

func (api *managementTestAPI) PagePackageUpdates(
	_ context.Context,
	request *v1.PackageUpdatesPageRequest,
) (*v1.PackageUpdatesPage, error) {
	api.updatePageCalls++
	api.lastUpdatePage = request
	return api.updates, nil
}

func (api *managementTestAPI) ProposePackageUpgrade(
	context.Context,
	*v1.PackageUpdateRef,
) (*v1.PackageUpgradeProposal, error) {
	api.proposeCalls++
	return api.proposal, nil
}

func (api *managementTestAPI) SubmitPackageUpgrade(
	_ context.Context,
	request *v1.PackageUpgradeSubmitRequest,
) (*v1.PackageJobReceipt, error) {
	api.submitCalls++
	api.lastSubmit = request
	return api.job, api.submitErr
}

func (api *managementTestAPI) GetPackageJob(
	_ context.Context,
	request *v1.PackageJobGetRequest,
) (*v1.PackageJobReceipt, error) {
	api.getCalls++
	api.lastGet = request
	return api.job, api.getErr
}

func (api *managementTestAPI) ListPackageJobs(
	context.Context,
	*v1.PackageJobsListRequest,
) (*v1.PackageJobsPage, error) {
	api.listCalls++
	return &v1.PackageJobsPage{Owner: api.discovery.GetOwner(), Jobs: []*v1.PackageJobReceipt{api.job}}, nil
}

func TestManagementDeniedCapabilitiesHaveNoPretendAction(t *testing.T) {
	t.Parallel()
	model, api := managementTestModel(t)
	denied := &v1.PackagePolicy{
		Status: v1.PackagePolicyStatus_PACKAGE_POLICY_STATUS_DENIED,
		Reason: "explicit policy denies this capability",
	}
	api.discovery.PublicCataloguePolicy = denied
	api.discovery.Providers[0].QueryPolicy = denied
	api.discovery.Providers[0].FormulaUpgradePolicy = denied
	runManagementTestCommand(t, model, model.selectSubtab(subtabAvailable))
	managementTestKey(t, model, packageKey('r'))
	if api.refreshCatalogueCalls != 0 || !strings.Contains(model.managementFooter(), "disabled") {
		t.Fatal("denied public catalogue exposed an enabled refresh")
	}
	runManagementTestCommand(t, model, model.selectSubtab(subtabUpdates))
	managementTestKey(t, model, tea.KeyPressMsg{Code: tea.KeyEnter})
	managementTestKey(t, model, packageKey('r'))
	if api.refreshUpdatesCalls != 0 || !strings.Contains(model.managementFooter(), "disabled") {
		t.Fatal("denied native provider exposed a query")
	}
	managementTestKey(t, model, packageKey('d'))
	if !strings.Contains(strings.Join(model.managementDetailLines(), "\n"), denied.GetReason()) {
		t.Fatal("explicit technical evidence hid the policy reason")
	}
}

func TestManagementRecoverySurvivesOnlySameSessionRebind(t *testing.T) {
	t.Parallel()
	model, api := managementTestModel(t)
	model.management.recovery = &v1.PackageJobKey{AttemptToken: "owner-issued-token", IntentDigest: "intent-digest"}
	model.management.recoveryOwner = api.discovery.GetOwner()
	model.management.possibleSubmission = true
	model.Close()
	model.bindManagement(model.sessionEpoch)
	if model.management.recovery == nil || !model.management.possibleSubmission {
		t.Fatal("closing observation lost same-session read-only recovery key")
	}
	previousEpoch := model.sessionEpoch
	model.sessionEpoch++
	model.bindManagement(previousEpoch)
	if model.management.recovery != nil || model.management.recoveryOwner != nil ||
		model.management.possibleSubmission {
		t.Fatal("old host submission key crossed a session identity")
	}
}
