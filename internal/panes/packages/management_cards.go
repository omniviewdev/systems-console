package packages

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	managementAboutLines   = 3
	managementVersionLines = 2
)

type managementCard struct {
	theme      *ui.Theme
	lines      []string
	width      int
	valueWidth int
}

func (model *Model) newManagementCard() managementCard {
	width := model.width - frameBorderCells
	if !model.management.details && model.width >= sidebarMinimumWidth {
		width = sidebarWidth - frameBorderCells
	}
	indent := ansi.StringWidth(ui.Description(model.theme, "", ""))
	return managementCard{theme: model.theme, width: max(1, width), valueWidth: max(1, width-indent)}
}

// Wrap escaped values before styling each physical row. Continuations retain both
// the shared description indentation and their trusted semantic style.
func (card *managementCard) add(label, value string, style func(*ui.Theme, string, string) string, limit int) {
	safe := ui.Safe(value)
	if ansi.StringWidth(safe) <= card.valueWidth {
		card.lines = append(card.lines, ui.Clip(style(card.theme, label, safe), card.width))
		return
	}
	wrapped := strings.Split(ansi.Wrap(safe, card.valueWidth, ""), "\n")
	if limit > 0 && len(wrapped) > limit {
		wrapped = wrapped[:limit]
		last := wrapped[limit-1]
		if ansi.StringWidth(last) >= card.valueWidth {
			if space := strings.LastIndexByte(last, ' '); space > 0 {
				last = last[:space]
			} else {
				last = ansi.Truncate(last, card.valueWidth-1, "")
			}
		}
		wrapped[limit-1] = last + "…"
	}
	for _, valueLine := range wrapped {
		card.lines = append(card.lines, ui.Clip(style(card.theme, label, valueLine), card.width))
		label = ""
	}
}

func (card *managementCard) field(label, value string) {
	card.add(label, value, ui.Description, 0)
}

func (card *managementCard) warning(label, value string) {
	card.add(label, value, ui.DescriptionWarning, 0)
}

func (card *managementCard) optional(label, value string) {
	if value != "" {
		card.field(label, value)
	}
}

func (card *managementCard) flag(label string, value, present bool) {
	if present {
		card.field(label, optionalBool(value, true))
	}
}

func (card *managementCard) policy(label string, policy *v1.PackagePolicy) {
	style := ui.DescriptionWarning
	if policyAllowed(policy) {
		style = ui.DescriptionSuccess
	}
	card.add(label, policyLabel(policy), style, 0)
}

func (model *Model) catalogueDetailLines() []string {
	card := model.newManagementCard()
	entry := model.selectedCatalogue()
	if entry == nil {
		card.warning("Status", "Catalog only")
		return card.lines
	}
	card.field("Name", entry.GetRef().GetCanonicalName())
	card.field("Version", entry.GetNativeVersion())
	switch {
	case entry.GetDisabled():
		card.add("Status", "Catalog only · disabled", ui.DescriptionDanger, 0)
	case entry.GetDeprecated():
		card.warning("Status", "Catalog only · deprecated")
	default:
		card.warning("Status", "Catalog only")
	}
	if entry.GetDescription() != "" {
		card.add("About", entry.GetDescription(), ui.Description, managementAboutLines)
	}
	card.optional("License", entry.GetLicense())
	if metadata := entry.GetMetadata(); metadata != nil {
		card.optional("Tap", metadata.GetTap())
		card.flag("Keg only", metadata.GetKegOnly(), metadata.KegOnly != nil)
		card.flag("Bottle", metadata.GetBottleAvailable(), metadata.BottleAvailable != nil)
		if metadata.GetHasCaveats() {
			card.field("Notes", "Caveats listed")
		}
	}
	card.flag("Auto upd", entry.GetAutoUpdates(), entry.AutoUpdates != nil)
	card.optional("Homepage", entry.GetHomepage())
	return card.lines
}

func (model *Model) managedProviderLines(provider *v1.PackageManagedProvider) []string {
	card := model.newManagementCard()
	if provider == nil {
		card.warning("Status", "No managed provider")
		return card.lines
	}
	card.field("Name", provider.GetFamily())
	card.field("Scope", provider.GetDisplayScope())
	card.policy("Queries", provider.GetQueryPolicy())
	card.policy("Formula", provider.GetFormulaUpgradePolicy())
	card.warning("Casks", "Read only")
	card.optional("Engine", provider.GetIdentity().GetEngineKind())
	if provider.GetIdentity().
		GetEngineVersionEvidence() ==
		v1.PackageEngineVersionEvidence_PACKAGE_ENGINE_VERSION_EVIDENCE_DIAGNOSTIC {
		card.optional("Diag ver", provider.GetIdentity().GetEngineVersion())
	} else {
		card.optional("Version", provider.GetIdentity().GetEngineVersion())
	}
	return card.lines
}

func (model *Model) updateDetailLines() []string {
	card := model.newManagementCard()
	entry := model.selectedUpdate()
	if entry == nil {
		return model.managedProviderLines(model.managedProvider())
	}
	card.field("Name", entry.GetRef().GetCanonicalName())
	if model.upgradeDisabledReason(entry) == "" {
		card.add("Status", "Formula candidate", ui.DescriptionSuccess, 0)
	} else {
		card.warning("Status", updateEligibility(entry))
		card.add("Why", model.updateCardBlockedReason(entry), ui.DescriptionWarning, managementAboutLines)
	}
	card.add(
		"Installed",
		managementVersionsSummary(entry.GetInstalledVersions()),
		ui.Description,
		managementVersionLines,
	)
	card.add("Candidate", entry.GetCurrentVersion(), ui.Description, managementVersionLines)
	card.field("Pinned", optionalBool(entry.GetPinned(), entry.Pinned != nil))
	card.field("HEAD", optionalBool(entry.GetHead(), entry.Head != nil))
	scope := model.managedProvider().GetDisplayScope()
	if scope == "" {
		scope = valueNotEstablished
	}
	card.field("Scope", scope)
	return card.lines
}

func (model *Model) updateCardBlockedReason(entry *v1.PackageUpdateEntry) string {
	switch {
	case model.management.possibleSubmission:
		return "Earlier submission unresolved; use Jobs lookup"
	case entry.GetRef().GetNativeKind() == v1.PackageNativeKind_PACKAGE_NATIVE_KIND_CASK:
		return "Cask execution unsupported"
	case entry.Pinned == nil || entry.Head == nil:
		return "Pin or HEAD evidence unavailable"
	case entry.GetPinned():
		return "Pinned formula"
	case entry.GetHead():
		return "HEAD formula excluded"
	case entry.GetUnsupportedReason() != "":
		return entry.GetUnsupportedReason()
	case !policyAllowed(model.managedProvider().GetFormulaUpgradePolicy()):
		return "Formula upgrades " + strings.ToLower(policyLabel(model.managedProvider().GetFormulaUpgradePolicy()))
	default:
		return "Native eligibility not established; d evidence"
	}
}

func (model *Model) jobDetailLines() []string {
	job := model.selectedJob()
	if job == nil {
		return model.emptyJobCardLines()
	}
	if job.GetStorageQuarantined() {
		return model.quarantinedJobCardLines(job)
	}
	card := model.newManagementCard()
	card.field("Name", job.GetSelection().GetCanonicalName())
	card.field("Phase", strings.TrimPrefix(job.GetPhase().String(), "PACKAGE_JOB_PHASE_"))
	card.warning("Submit", strings.TrimPrefix(job.GetSubmission().String(), "PACKAGE_JOB_SUBMISSION_"))
	card.nativeResult(job.GetNativeResult())
	card.verification(job.GetVerification())
	card.field("Barrier", strconv.FormatBool(job.GetActiveBarrier()))
	card.warning("Effects", "unknown: "+strconv.FormatBool(job.GetContinuingEffectsUnknown()))
	appendJobCardOutput(&card, job.GetOutput())
	if job.GetAmbiguityReason() != "" {
		card.warning("Ambiguity", "Unresolved · d evidence")
	}
	if verification := job.GetVerification(); verification != nil {
		if versions := verification.GetBeforeInstalledVersions(); len(versions) != 0 {
			card.add("Before", managementVersionsSummary(versions), ui.Description, managementVersionLines)
		}
		if versions := verification.GetAfterInstalledVersions(); len(versions) != 0 {
			card.add("After", managementVersionsSummary(versions), ui.Description, managementVersionLines)
		}
		card.optional("Expected", verification.GetExpectedCurrentVersion())
	}
	card.field("Job", job.GetRef().GetJobId())
	return card.lines
}

func (card *managementCard) nativeResult(native *v1.PackageNativeResult) {
	style := ui.DescriptionWarning
	switch native.GetOutcome() {
	case v1.PackageNativeOutcome_PACKAGE_NATIVE_OUTCOME_SUCCEEDED:
		style = ui.DescriptionSuccess
	case v1.PackageNativeOutcome_PACKAGE_NATIVE_OUTCOME_FAILED:
		style = ui.DescriptionDanger
	case v1.PackageNativeOutcome_PACKAGE_NATIVE_OUTCOME_UNSPECIFIED,
		v1.PackageNativeOutcome_PACKAGE_NATIVE_OUTCOME_NOT_STARTED,
		v1.PackageNativeOutcome_PACKAGE_NATIVE_OUTCOME_RUNNING,
		v1.PackageNativeOutcome_PACKAGE_NATIVE_OUTCOME_INDETERMINATE:
	}
	card.add("Native", compactNativeResult(native), style, 0)
}

func (card *managementCard) verification(verification *v1.PackageTargetVerification) {
	style := ui.DescriptionWarning
	switch verification.GetStatus() {
	case v1.PackageVerificationStatus_PACKAGE_VERIFICATION_STATUS_VERIFIED:
		style = ui.DescriptionSuccess
	case v1.PackageVerificationStatus_PACKAGE_VERIFICATION_STATUS_NOT_VERIFIED:
		style = ui.DescriptionDanger
	case v1.PackageVerificationStatus_PACKAGE_VERIFICATION_STATUS_UNSPECIFIED,
		v1.PackageVerificationStatus_PACKAGE_VERIFICATION_STATUS_NOT_RUN,
		v1.PackageVerificationStatus_PACKAGE_VERIFICATION_STATUS_UNAVAILABLE,
		v1.PackageVerificationStatus_PACKAGE_VERIFICATION_STATUS_INDETERMINATE:
	}
	card.add("Verify", compactVerification(verification), style, 0)
}

func compactNativeResult(native *v1.PackageNativeResult) string {
	if native == nil {
		return valueNotObserved
	}
	value := strings.TrimPrefix(native.GetOutcome().String(), "PACKAGE_NATIVE_OUTCOME_")
	if native.ExitCode != nil {
		value += " · exit " + strconv.Itoa(int(native.GetExitCode()))
	}
	if native.Signal != nil {
		value += " · signal " + native.GetSignal()
	}
	return value
}

func compactVerification(verification *v1.PackageTargetVerification) string {
	if verification == nil {
		return valueNotObserved
	}
	return strings.TrimPrefix(verification.GetStatus().String(), "PACKAGE_VERIFICATION_STATUS_")
}

func appendJobCardOutput(card *managementCard, output *v1.PackageJobOutput) {
	if output == nil {
		card.warning("Output", valueNotObserved)
		return
	}
	value := strconv.FormatUint(output.GetDiscardedBytes(), 10) + " B discarded"
	if output.GetTruncated() {
		value += " · truncated"
	}
	if !output.GetComplete() {
		value += " · incomplete"
	}
	card.warning("Output", value)
}

func (model *Model) emptyJobCardLines() []string {
	card := model.newManagementCard()
	if !model.management.possibleSubmission {
		card.field("Status", "No retained job selected")
		return card.lines
	}
	card.warning("Submit", "MAY_HAVE_SUBMITTED")
	card.warning("Recovery", "Read-only key lookup · l")
	card.warning("Replay", "Never resubmit")
	return card.lines
}

func (model *Model) quarantinedJobCardLines(job *v1.PackageJobReceipt) []string {
	card := model.newManagementCard()
	card.warning("Name", "Target unknown")
	card.warning("Storage", "Storage evidence lost")
	card.warning("Submit", "MAY_HAVE_SUBMITTED")
	card.warning("Native", "unknown (INDETERMINATE)")
	card.warning("Verify", "unknown (INDETERMINATE)")
	card.field("Barrier", strconv.FormatBool(job.GetActiveBarrier()))
	card.warning("Effects", "unknown: "+strconv.FormatBool(job.GetContinuingEffectsUnknown()))
	card.field("Job", job.GetRef().GetJobId())
	card.warning("Replay", "Never retry or replay")
	return card.lines
}

func managementVersionsSummary(versions []string) string {
	if len(versions) == 0 {
		return valueNotObserved
	}
	if len(versions) == 1 {
		return versions[0]
	}
	return versions[0] + " (+" + strconv.Itoa(len(versions)-1) + "; d all)"
}
