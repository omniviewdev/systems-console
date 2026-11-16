package packages

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"google.golang.org/protobuf/proto"
)

func TestManagementReviewResizeAndAsyncDisplayNeverCreditHiddenDisclosures(t *testing.T) {
	t.Parallel()
	model, api := managementTestModel(t)
	loadManagementUpdates(t, model)
	managementTestKey(t, model, packageKey('u'))
	if model.management.reviewSeen != 0 {
		t.Fatal("asynchronous proposal arrival credited exposure without visible input")
	}
	// A help overlay can resize and render the underlying pane without routing input to it.
	model.Resize(80, 512)
	model.View()
	model.Resize(80, 24)
	model.View()
	if model.management.reviewSeen != 0 {
		t.Fatal("height growth behind an overlay credited hidden review lines")
	}
	managementTestKey(t, model, packageKey('a'))
	if model.management.approving || api.submitCalls != 0 {
		t.Fatal("hidden resize exposed approval without a contiguous review")
	}
	managementTestKey(t, model, tea.KeyPressMsg{Code: tea.KeyEnd})
	managementTestKey(t, model, packageKey('a'))
	if model.management.approving {
		t.Fatal("jumping to hidden disclosure tail bypassed contiguous visible input")
	}
	readManagementReview(t, model)
	managementTestKey(t, model, packageKey('a'))
	if !model.management.approving {
		t.Fatal("explicit contiguous review did not unlock exact phrase input")
	}
}

func TestManagementReviewShowsOnlyMatchedFullNativeDestinationScope(t *testing.T) {
	t.Parallel()
	model, api := managementTestModel(t)
	scope := "/owned/native-prefix/" + strings.Repeat("nested/", 30) + "selected-destination"
	api.discovery.Providers[0].DisplayScope = scope
	other := proto.CloneOf(api.discovery.GetProviders()[0])
	other.ProviderInstanceId, other.DisplayScope = "provider-other", "/not-the-selected-prefix"
	other.Identity.ProviderInstanceId = other.GetProviderInstanceId()
	api.discovery.Providers = append(api.discovery.Providers, other)
	loadManagementUpdates(t, model)
	managementTestKey(t, model, packageKey('u'))
	lines := strings.Join(model.upgradeReviewLines(), "")
	if !strings.Contains(lines, scope) || strings.Contains(lines, other.GetDisplayScope()) {
		t.Fatal("approval review clipped or mismatched the human-readable native destination")
	}
	model.management.providerID = other.GetProviderInstanceId()
	if model.proposalReady() || model.proposalScope() != "" {
		t.Fatal("opaque or mismatched provider identity substituted another prefix for approval")
	}
}

func TestManagementApprovalWrapsFullPhraseAndScrollsTypedCaret(t *testing.T) {
	t.Parallel()
	model, api := managementTestModel(t)
	model.Resize(78, 20) // Content allocation within an 80x24 terminal.
	phrase := "UPGRADE sample " + strings.Repeat("a", 64)
	api.proposal.RequiredConfirmationPhrase = phrase
	loadManagementUpdates(t, model)
	managementTestKey(t, model, packageKey('u'))
	readManagementReview(t, model)
	managementTestKey(t, model, packageKey('a'))
	if !model.management.approving {
		t.Fatal("complete review failed to open approval at 80x24")
	}
	model.Update(tea.PasteMsg{Content: strings.Repeat("界", 80) + phrase})
	view := ansi.Strip(model.View().Content)
	required := model.requiredApprovalLines()
	if len(required) < 2 || !strings.Contains(ansi.Strip(strings.Join(required, "")), phrase) {
		t.Fatal("full required digest phrase did not wrap without loss")
	}
	for _, line := range required {
		if !strings.Contains(view, ansi.Strip(line)) {
			t.Fatal("wrapped required phrase was clipped out of the actual approval view")
		}
	}
	input := ansi.Strip(model.approvalInputLine())
	if ansi.StringWidth(input) > model.width || !strings.HasSuffix(input, strings.Repeat("a", 20)+"▏") ||
		!strings.Contains(input, "…") ||
		!strings.Contains(view, input) {
		t.Fatal("long typed approval hid its digest tail or caret instead of scrolling horizontally")
	}
	if api.submitCalls != 0 {
		t.Fatal("displaying a long phrase submitted native work")
	}
	managementTestKey(t, model, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	model.Update(tea.PasteMsg{Content: phrase})
	managementTestKey(t, model, tea.KeyPressMsg{Code: tea.KeyEnter})
	if api.submitCalls != 1 || api.lastSubmit.GetApprovalPhrase() != phrase {
		t.Fatal("horizontal scrolling changed exact submitted approval bytes")
	}
}

func TestManagementOwnerAbsenceRecoversOnlyByExplicitRediscovery(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name string
		tab  packageSubtab
	}{{name: "updates", tab: subtabUpdates}, {name: "jobs", tab: subtabJobs}} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			tab := test.tab
			model, api := managementTestModel(t)
			available := api.discovery
			api.discovery = &v1.PackageManagementDiscoverResult{
				PublicCataloguePolicy: available.GetPublicCataloguePolicy(),
				Catalogues:            available.GetCatalogues(),
			}
			runManagementTestCommand(t, model, model.selectSubtab(tab))
			if api.discoverCalls != 1 || api.refreshUpdatesCalls != 0 || api.listCalls != 0 {
				t.Fatal("unavailable owner entry acquired native or owner authority")
			}
			// The operator, not Console, starts the configured listener.
			api.discovery = available
			model.View()
			if api.discoverCalls != 1 {
				t.Fatal("passive rendering retried owner discovery")
			}
			managementTestKey(t, model, packageKey('r'))
			if api.discoverCalls != 2 || api.refreshUpdatesCalls != 0 || api.updatePageCalls != 0 ||
				model.management.discovery.GetOwner() == nil {
				t.Fatal("explicit refresh did not recover discovery without a native query")
			}
			if tab == subtabUpdates && !model.management.selectingProvider {
				t.Fatal("rediscovery implicitly selected a native destination")
			}
			if tab == subtabJobs && api.listCalls != 1 {
				t.Fatal("recovered Jobs view did not perform its bounded read-only listing")
			}
		})
	}
}

func TestManagementRediscoveryCannotRebindAmbiguousSubmission(t *testing.T) {
	t.Parallel()
	model, api := managementTestModel(t)
	available := api.discovery
	api.discovery = &v1.PackageManagementDiscoverResult{PublicCataloguePolicy: available.GetPublicCataloguePolicy()}
	runManagementTestCommand(t, model, model.selectSubtab(subtabJobs))
	model.management.recovery = &v1.PackageJobKey{AttemptToken: "original-owner-token", IntentDigest: "original-intent"}
	model.management.recoveryOwner = &v1.PackageOwnerIdentity{OwnerId: "original-owner", StoreEpoch: "original-epoch"}
	model.management.possibleSubmission = true
	api.discovery = available
	managementTestKey(t, model, packageKey('r'))
	if model.management.recovery.GetAttemptToken() != "original-owner-token" ||
		model.management.recovery.GetIntentDigest() != "original-intent" ||
		model.management.recoveryOwner.GetOwnerId() != "original-owner" ||
		!model.management.possibleSubmission {
		t.Fatal("rediscovery rewrote an ambiguous original owner/key binding")
	}
	managementTestKey(t, model, packageKey('l'))
	if api.getCalls != 0 || api.submitCalls != 0 {
		t.Fatal("rediscovery silently switched recovery owners or replayed approval")
	}
}

func TestManagementRepeatedRefreshKeepsOriginalNativeRequest(t *testing.T) {
	t.Parallel()
	model, api := managementTestModel(t)
	loadManagementUpdates(t, model)
	_, original := model.Update(packageKey('r'))
	if original == nil {
		t.Fatal("explicit refresh did not begin a native query")
	}
	epoch := model.management.epoch
	for range 4 {
		if _, duplicate := model.Update(
			packageKey('r'),
		); duplicate != nil || model.management.epoch != epoch ||
			!model.management.loading {
			t.Fatal("repeated refresh cancelled or restarted the admitted native query")
		}
	}
	runManagementTestCommand(t, model, original)
	if api.refreshUpdatesCalls != 2 || api.updatePageCalls != 2 || model.management.updatesPage == nil {
		t.Fatal("original native refresh response was discarded after duplicate refresh input")
	}
	_, original = model.Update(packageKey('u'))
	epoch = model.management.epoch
	if _, duplicate := model.Update(packageKey('u')); duplicate != nil || model.management.epoch != epoch {
		t.Fatal("identical in-flight proposal was duplicated")
	}
	runManagementTestCommand(t, model, original)
	if api.proposeCalls != 1 || model.management.proposal == nil {
		t.Fatal("deduplicated proposal lost original result")
	}
}

func TestManagementChangedQueryAndNavigationStillInvalidateDisplayRequests(t *testing.T) {
	t.Parallel()
	model, api := managementTestModel(t)
	runManagementTestCommand(t, model, model.selectSubtab(subtabAvailable))
	original := model.searchCatalogue("")
	oldEpoch := model.management.epoch
	managementTestKey(t, model, packageKey('/'))
	model.Update(tea.PasteMsg{Content: "different literal query"})
	managementTestKey(t, model, tea.KeyPressMsg{Code: tea.KeyEnter})
	if model.management.epoch == oldEpoch || api.lastSearch.GetQuery() != "different literal query" {
		t.Fatal("duplicate suppression swallowed a genuinely different cached search")
	}
	model.Update(original())
	if model.management.catalogueQuery != "different literal query" {
		t.Fatal("late old query replaced latest search intent")
	}
	command := model.searchCatalogue("")
	// This is an observation cancellation, not native write cancellation.
	model.selectSubtab(subtabInstalled)
	model.Update(command())
	if model.management.cataloguePage != nil || model.subtab != subtabInstalled {
		t.Fatal("deliberate navigation failed to invalidate pending display work")
	}
}
