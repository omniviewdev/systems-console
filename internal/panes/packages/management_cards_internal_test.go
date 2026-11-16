package packages

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/ui"
)

func TestManagementCatalogueCardStartsWithFactsAndWrapsHangingValues(t *testing.T) {
	t.Parallel()
	model, api := managementTestModel(t)
	model.Resize(120, 40)
	entry := api.catalogue.GetEntries()[0]
	entry.Description = "Cryptography and SSL/TLS Toolkit for trusted native package clients"
	entry.License = "Apache-2.0"
	entry.Metadata = &v1.PackageCatalogueMetadata{Tap: "homebrew/core", KegOnly: new(false), BottleAvailable: new(true)}
	api.catalogue.GetSnapshot().ContentDigest = "technical-digest-marker"
	api.discovery.GetPublicCataloguePolicy().Reason = "technical-policy-marker with complete transport and grant evidence"
	runManagementTestCommand(t, model, model.selectSubtab(subtabAvailable))
	lines := model.catalogueDetailLines()
	requireCardField(t, model, lines, "Name", entry.GetRef().GetCanonicalName())
	requireCardField(t, model, lines, "Version", entry.GetNativeVersion())
	requireCardField(t, model, lines, "Status", "Catalog only")
	if !strings.HasPrefix(ansi.Strip(lines[0]), "Name") || !strings.HasPrefix(ansi.Strip(lines[1]), "Version") {
		t.Fatal("selected catalogue card did not lead with scan-first package facts")
	}
	assertManagementAboutWrap(t, model, lines)
	assertManagementTechnicalMarkersHidden(t, model.View().Content)
	if strings.Contains(
		model.management.catalogueTable.View(model.theme, catalogueRows(model.management.cataloguePage.GetEntries())),
		"Kind",
	) {
		t.Fatal("source-scoped catalogue retained a constant per-row kind column")
	}
	managementTestKey(t, model, packageKey('d'))
	technical := strings.Join(model.managementDetailLines(), "\n")
	if !model.management.technical || model.CapturesInput() {
		t.Fatal("technical evidence trapped passive global navigation")
	}
	for _, marker := range []string{"technical-digest-marker", "technical-policy-marker"} {
		if !strings.Contains(technical, marker) {
			t.Errorf("explicit technical view lost %s", marker)
		}
	}
	managementTestKey(t, model, tea.KeyPressMsg{Code: tea.KeyEscape})
	if model.management.technical || !model.management.details || model.CapturesInput() {
		t.Fatal("Escape did not return technical evidence to passive package facts")
	}
	assertManagementTechnicalMarkersHidden(t, model.View().Content)
}

func assertManagementAboutWrap(t *testing.T, model *Model, lines []string) {
	t.Helper()
	indent := ansi.StringWidth(ui.Description(model.theme, "", ""))
	for index, line := range lines {
		plain := ansi.Strip(line)
		if ansi.StringWidth(line) > sidebarWidth-frameBorderCells {
			t.Fatal("card value escaped the sidebar allocation")
		}
		if !strings.HasPrefix(plain, "About") {
			continue
		}
		if !strings.Contains(plain, "Cryptography") {
			t.Fatal("word wrapping split a fitting description word")
		}
		if index+1 >= len(lines) || !strings.HasPrefix(ansi.Strip(lines[index+1]), strings.Repeat(" ", indent)) {
			t.Fatal("description continuation lost its hanging value indentation")
		}
		return
	}
	t.Fatal("catalogue description lost the short, unclipped About label")
}

func assertManagementTechnicalMarkersHidden(t *testing.T, view string) {
	t.Helper()
	for _, marker := range []string{"technical-digest-marker", "technical-policy-marker", "Homepage", "Generation"} {
		if strings.Contains(view, marker) {
			t.Errorf("normal card leaked empty or technical field %s", marker)
		}
	}
}

func TestManagementNarrowDetailsKeepSafetyFactsAndBackOutOneLevel(t *testing.T) {
	t.Parallel()
	model, api := managementTestModel(t)
	model.Resize(78, 20)
	api.updates.GetEntries()[0].Pinned = nil
	api.updates.GetEntries()[0].Eligibility = v1.PackageUpdateEligibility_PACKAGE_UPDATE_ELIGIBILITY_INELIGIBLE
	api.updates.GetEntries()[0].UnsupportedReason = "Pin evidence unavailable"
	loadManagementUpdates(t, model)
	managementTestKey(t, model, packageKey('/'))
	model.Update(tea.PasteMsg{Content: "sample"})
	managementTestKey(t, model, tea.KeyPressMsg{Code: tea.KeyEnter})
	selection := model.management.updatesTable.Selected()
	managementTestKey(t, model, tea.KeyPressMsg{Code: tea.KeyEnter})
	lines := model.managementDetailLines()
	requireCardField(t, model, lines, "Installed", "10:1+rev")
	requireCardField(t, model, lines, "Candidate", "2_beta")
	requireCardField(t, model, lines, "Pinned", valueNotObserved)
	requireCardField(t, model, lines, "HEAD", "no")
	requireCardField(t, model, lines, "Scope", "owned prefix")
	managementTestKey(t, model, packageKey('d'))
	managementTestKey(t, model, tea.KeyPressMsg{Code: tea.KeyEscape})
	if model.management.technical || !model.management.details || model.management.updatesQuery != "sample" {
		t.Fatal("technical Escape lost selected facts or filter")
	}
	managementTestKey(t, model, tea.KeyPressMsg{Code: tea.KeyEscape})
	if model.management.details || model.management.updatesQuery != "sample" ||
		model.management.updatesTable.Selected() != selection {
		t.Fatal("detail Escape changed qualified selection or filter")
	}
	managementTestKey(t, model, tea.KeyPressMsg{Code: tea.KeyEscape})
	if model.management.updatesQuery != "" || model.management.selectingProvider || model.CapturesInput() {
		t.Fatal("third Escape did not clear only the cached filter")
	}
	managementTestKey(t, model, packageKey('u'))
	if api.proposeCalls != 0 || api.submitCalls != 0 {
		t.Fatal("unknown native pin evidence exposed an upgrade action")
	}
}

func TestManagementJobCardKeepsIndependentUncertaintyInFirstViewport(t *testing.T) {
	t.Parallel()
	model, api := managementTestModel(t)
	model.Resize(78, 20)
	api.job.Submission = v1.PackageJobSubmission_PACKAGE_JOB_SUBMISSION_MAY_HAVE_SUBMITTED
	api.job.Phase = v1.PackageJobPhase_PACKAGE_JOB_PHASE_INDETERMINATE
	api.job.NativeResult = &v1.PackageNativeResult{
		Outcome:  v1.PackageNativeOutcome_PACKAGE_NATIVE_OUTCOME_FAILED,
		Started:  true,
		Exited:   true,
		ExitCode: new(int32(7)),
	}
	api.job.Verification = &v1.PackageTargetVerification{
		Status: v1.PackageVerificationStatus_PACKAGE_VERIFICATION_STATUS_VERIFIED,
	}
	api.job.ActiveBarrier, api.job.ContinuingEffectsUnknown = true, true
	api.job.Output = &v1.PackageJobOutput{StdoutBytes: 1, DiscardedBytes: 1, Truncated: true}
	runManagementTestCommand(t, model, model.selectSubtab(subtabJobs))
	managementTestKey(t, model, tea.KeyPressMsg{Code: tea.KeyEnter})
	visible := strings.Split(model.View().Content, "\n")
	requireCardField(t, model, visible, "Submit", "MAY_HAVE_SUBMITTED")
	requireCardField(t, model, visible, "Native", "FAILED · exit 7")
	requireCardField(t, model, visible, "Verify", "VERIFIED")
	requireCardField(t, model, visible, "Barrier", "true")
	requireCardField(t, model, visible, "Effects", "unknown: true")
	if !strings.Contains(strings.Join(visible, "\n"), "1 B discarded") || model.CapturesInput() {
		t.Fatal("compact job view hid output loss or trapped global navigation")
	}
	managementTestKey(t, model, packageKey('u'))
	if api.proposeCalls != 0 || api.submitCalls != 0 {
		t.Fatal("job evidence exposed replay or native execution")
	}
}

func requireCardField(t *testing.T, model *Model, lines []string, label, value string) {
	t.Helper()
	want := ansi.Strip(ui.Description(model.theme, label, value))
	if !strings.Contains(ansi.Strip(strings.Join(lines, "\n")), want) {
		t.Errorf("selected card lost %s=%s", label, value)
	}
}
