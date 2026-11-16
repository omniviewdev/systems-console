package packages

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
)

func TestManagementSurfacesFitTerminalAndEscapeRemoteText(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{80, 24}, {120, 40}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			t.Parallel()
			model, api := managementTestModel(t)
			model.Resize(size[0], size[1])
			api.catalogue.Entries[0].Description = "untrusted\x1b[31mremote\x1b[0m"
			check := func() {
				t.Helper()
				view := model.View().Content
				if lipgloss.Width(view) > size[0] || lipgloss.Height(view) > size[1] {
					t.Fatal("management view exceeded terminal allocation")
				}
				if strings.Contains(view, "\x1b[31mremote") {
					t.Fatal("untrusted catalogue style reached the terminal")
				}
				if model.CapturesInput() {
					t.Fatal("read-only management view captured global navigation")
				}
			}
			runManagementTestCommand(t, model, model.selectSubtab(subtabAvailable))
			check()
			managementTestKey(t, model, tea.KeyPressMsg{Code: tea.KeyEnter})
			check()
			loadManagementUpdates(t, model)
			check()
			managementTestKey(t, model, packageKey('u'))
			check()
			managementTestKey(t, model, tea.KeyPressMsg{Code: tea.KeyEnd})
			check()
			runManagementTestCommand(t, model, model.selectSubtab(subtabJobs))
			check()
			managementTestKey(t, model, tea.KeyPressMsg{Code: tea.KeyEnter})
			check()
		})
	}
}

func TestManagementReviewDoesNotTruncateRequiredEffectsAtInventoryLineLimit(t *testing.T) {
	t.Parallel()
	model, api := managementTestModel(t)
	model.Resize(40, 18)
	loadManagementUpdates(t, model)
	versions := make([]string, 40)
	for index := range versions {
		versions[index] = "raw-native-version-" + strings.Repeat("x", 980)
	}
	api.updates.Entries[0].InstalledVersions = versions
	api.proposal.ObservedInstalledVersions = versions
	api.proposal.EffectEnvelope.ExternalRaces.Disclosure = strings.Repeat("r", 1900) + " final-disclosure-sentinel"
	managementTestKey(t, model, packageKey('u'))
	lines := model.upgradeReviewLines()
	if len(lines) <= maxInspectionLines {
		t.Fatal("fixture did not exceed inventory-only detail line bound")
	}
	if !strings.Contains(strings.Join(lines, ""), "final-disclosure-sentinel") ||
		!strings.Contains(strings.Join(lines, ""), api.proposal.GetRequiredConfirmationPhrase()) {
		t.Fatal("complete effect review dropped a required disclosure or exact phrase")
	}
	readManagementReview(t, model)
	if model.management.reviewSeen != len(model.upgradeReviewLines()) {
		t.Fatal("long bounded effect review could not reach every line")
	}
	if api.submitCalls != 0 {
		t.Fatal("reading a long effect review submitted native work")
	}
}

func TestManagementIncompleteNativeSnapshotNeverInventsCountOrEligibility(t *testing.T) {
	t.Parallel()
	model, api := managementTestModel(t)
	api.updates.Snapshot.Complete, api.updates.Snapshot.EntryCount = false, nil
	loadManagementUpdates(t, model)
	if api.updatePageCalls != 0 || model.management.updatesPage != nil {
		t.Fatal("incomplete native refresh became an eligible cached page")
	}
	summary := model.managementSummary()
	if !strings.Contains(summary, "count not supplied") || !strings.Contains(summary, "INCOMPLETE") ||
		strings.Contains(summary, "0 native outdated") {
		t.Fatal("incomplete native evidence invented a complete total")
	}
	if model.upgradeDisabledReason(&v1.PackageUpdateEntry{}) == "" {
		t.Fatal("incomplete evidence granted upgrade authority")
	}
}
