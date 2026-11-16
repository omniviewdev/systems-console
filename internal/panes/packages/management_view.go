package packages

import (
	"fmt"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/ui"
)

func (model *Model) managementBodyHeight() int {
	height := model.height - managementHeaderLines
	if model.management.err != "" {
		height--
	}
	if model.management.searching || model.managementQuery() != "" {
		height--
	}
	if model.management.approving {
		height -= len(model.requiredApprovalLines()) + 1
	}
	return max(0, height)
}

func (model *Model) resizeManagement() {
	workspace := &model.management
	width := model.width
	if width >= sidebarMinimumWidth && workspace.proposal == nil && !workspace.details {
		width -= sidebarWidth + 1
	}
	height := max(0, model.managementBodyHeight()-frameBorderCells)
	width = max(0, width-frameBorderCells)
	workspace.catalogueTable.Resize(width, height)
	workspace.updatesTable.Resize(width, height)
	workspace.jobsTable.Resize(width, height)
	workspace.providerTable.Resize(width, height)
}

func (model *Model) managementView() string {
	workspace := &model.management
	lines := []string{model.subtabLine(), ui.Clip(model.managementSummary(), model.width)}
	if workspace.err != "" {
		lines = append(lines, ui.Clip(ui.DescriptionDanger(model.theme, "Notice", workspace.err), model.width))
	}
	if workspace.searching || model.managementQuery() != "" {
		query := model.managementQuery()
		if workspace.searching {
			query = workspace.draft + "▏"
		}
		lines = append(lines, ui.Clip(ui.Description(model.theme, "Search", query), model.width))
	}
	lines = append(lines, model.managementBody())
	if workspace.approving {
		lines = append(lines, model.requiredApprovalLines()...)
		lines = append(lines, model.approvalInputLine())
	}
	lines = append(lines, ui.Clip(model.theme.Dim.Render(model.managementFooter()), model.width))
	return lipgloss.NewStyle().MaxWidth(model.width).MaxHeight(model.height).Render(strings.Join(lines, "\n"))
}

func (model *Model) requiredApprovalLines() []string {
	return wrapManagementLines([]string{
		ui.DescriptionWarning(model.theme, "Required", model.management.proposal.GetRequiredConfirmationPhrase()),
	}, max(1, model.width))
}

func (model *Model) approvalFits() bool {
	height := len(model.requiredApprovalLines()) + approvalFixedLines
	if model.management.err != "" {
		height++
	}
	if model.managementQuery() != "" {
		height++
	}
	return model.width >= minimumReviewWidth && model.height >= height
}

func (model *Model) approvalInputLine() string {
	prefix := ui.Description(model.theme, "Approval", "")
	available := model.width - ansi.StringWidth(prefix)
	if available <= 1 {
		return ui.Clip(model.theme.Text.Render("▏"), model.width)
	}
	value := ui.Safe(model.management.approval)
	width := ansi.StringWidth(value)
	if width > available-1 {
		value = "…" + ansi.Cut(value, width-(available-approvalScrollMarkerCells), width)
	}
	return prefix + model.theme.Text.Render(value+"▏")
}

func (model *Model) managementSummary() string {
	prefix := ""
	if model.management.loading {
		prefix = model.theme.Accent.Render("READING") + " · "
	}
	if model.management.discovery == nil {
		return prefix + "Explicit package management · no automatic native or network refresh"
	}
	switch model.subtab {
	case subtabAvailable:
		return prefix + model.managementCatalogueSummary()
	case subtabUpdates:
		return prefix + model.managementUpdatesSummary()
	case subtabJobs:
		return prefix + model.managementJobsSummary()
	case subtabInstalled, subtabProviders, subtabCount:
		return prefix
	}
	return prefix
}

func (model *Model) managementCatalogueSummary() string {
	workspace := &model.management
	snapshot := workspace.catalogueSnapshots[int(workspace.source)]
	state := model.theme.Warning.Render("Catalog only")
	if snapshot.GetSnapshotId() == "" {
		state += " · no cached snapshot"
	} else if !snapshot.GetComplete() {
		state += " · INCOMPLETE"
	}
	if snapshot.GetStale() {
		state += " · STALE"
	}
	return catalogueSourceName(workspace.source) + " · " + state
}

func (model *Model) managementUpdatesSummary() string {
	workspace := &model.management
	if workspace.selectingProvider {
		return "Select native provider"
	}
	if workspace.proposal != nil {
		return model.theme.Warning.Render("EFFECT ENVELOPE · NOT AN EXACT PLAN") +
			fmt.Sprintf(" · reviewed %d/%d lines", workspace.reviewSeen, len(model.upgradeReviewLines()))
	}
	snapshot := workspace.updatesSnapshot
	if snapshot == nil {
		return "Native updates · not queried"
	}
	state := "count not supplied"
	if snapshot.EntryCount != nil {
		state = fmt.Sprintf("%d native outdated targets", snapshot.GetEntryCount())
	}
	if !snapshot.GetComplete() {
		state += " · INCOMPLETE"
	}
	if snapshot.GetStale() {
		state += " · STALE"
	}
	return state
}

func (model *Model) managementJobsSummary() string {
	workspace := &model.management
	if model.selectedJob().GetStorageQuarantined() {
		return model.theme.Warning.Render("Target unknown · storage evidence lost · may have submitted")
	}
	if workspace.possibleSubmission {
		return model.theme.Warning.Render("possible_submission · read-only recovery")
	}
	return strconv.Itoa(len(workspace.jobsPage.GetJobs())) + " jobs on this page"
}

func (model *Model) managementBody() string {
	workspace := &model.management
	height := model.managementBodyHeight()
	if workspace.proposal != nil || workspace.details || workspace.technical {
		lines := model.managementDetailLines()
		available := max(0, height-frameBorderCells)
		offset := min(workspace.detailOffset, max(0, len(lines)-available))
		content := strings.Join(lines[offset:min(len(lines), offset+available)], "\n")
		title := "Details"
		if workspace.technical {
			title = "Technical evidence"
		}
		if workspace.proposal != nil {
			title = "Upgrade review · all targets and effects"
		}
		title += fmt.Sprintf(" · %d/%d", min(offset+1, len(lines)), len(lines))
		return ui.Frame(model.theme, title, content, model.width, height)
	}
	width := model.width
	if width < sidebarMinimumWidth {
		return model.managementTableFrame(width, height)
	}
	width -= sidebarWidth + 1
	lines := model.managementSelectedLines()
	available := max(0, height-frameBorderCells)
	return lipgloss.JoinHorizontal(
		lipgloss.Top,
		model.managementTableFrame(width, height),
		" ",
		ui.Frame(
			model.theme,
			"Selected",
			strings.Join(lines[:min(len(lines), available)], "\n"),
			sidebarWidth,
			height,
		),
	)
}

func (model *Model) managementTableFrame(width, height int) string {
	title, content := helpGroupManagement, ""
	switch model.subtab {
	case subtabAvailable:
		title, content = "Available · "+catalogueSourceName(model.management.source), model.catalogueTableContent()
	case subtabUpdates:
		if model.management.selectingProvider {
			title, content = "Native query providers", model.managedProviderTableContent()
		} else {
			title, content = "Native updates", model.updatesTableContent()
		}
	case subtabJobs:
		title, content = "Durable owner jobs", model.jobsTableContent()
	case subtabInstalled, subtabProviders, subtabCount:
	}
	return ui.Frame(model.theme, title, content, width, height)
}

func (model *Model) catalogueTableContent() string {
	workspace := &model.management
	switch {
	case len(workspace.cataloguePage.GetEntries()) > 0:
		return workspace.catalogueTable.View(model.theme, catalogueRows(workspace.cataloguePage.GetEntries()))
	case workspace.cataloguePage != nil:
		return "No matches in cached catalogue\n/ change search · b first page"
	case !policyAllowed(workspace.discovery.GetPublicCataloguePolicy()):
		return "Catalogue refresh disabled\nd policy and source evidence"
	default:
		return "No cached catalogue\nr refresh official source · / search cache"
	}
}

func (model *Model) managedProviderTableContent() string {
	workspace := &model.management
	if len(workspace.discovery.GetProviders()) > 0 {
		return workspace.providerTable.View(model.theme, managedProviderRows(workspace.discovery.GetProviders()))
	}
	return "No managed native provider\nr rediscover configured owner · d evidence"
}

func (model *Model) updatesTableContent() string {
	workspace := &model.management
	switch {
	case len(workspace.updatesPage.GetEntries()) > 0:
		return workspace.updatesTable.View(model.theme, updateRows(workspace.updatesPage.GetEntries()))
	case !policyAllowed(model.managedProvider().GetQueryPolicy()):
		return "Native query disabled\nd policy evidence · p choose provider"
	case workspace.updatesSnapshot == nil:
		return "No native update snapshot\nr native query · p choose provider"
	case !workspace.updatesSnapshot.GetComplete():
		return "Native evidence incomplete\nUpgrade unavailable · r query again"
	default:
		return "No matching native outdated targets\n/ search this snapshot"
	}
}

func (model *Model) jobsTableContent() string {
	workspace := &model.management
	switch {
	case len(workspace.jobsPage.GetJobs()) > 0:
		return workspace.jobsTable.View(model.theme, jobRows(workspace.jobsPage.GetJobs()))
	case workspace.possibleSubmission:
		return "Submission may have reached the owner\nl read-only key lookup · never resubmit"
	case workspace.discovery.GetOwner() == nil:
		return "No authenticated durable owner\nr rediscover configured owner · d evidence"
	default:
		return "No retained jobs on this page\nr read configured owner"
	}
}

func (model *Model) managementFooter() string {
	workspace := &model.management
	if workspace.searching {
		return "Enter search cached snapshot · Esc cancel · Ctrl+U clear · max 256 bytes / eight terms"
	}
	if workspace.approving {
		return "Enter submits only exact typed phrase · Esc leaves approval · owner write cannot be cancelled"
	}
	if workspace.proposal != nil {
		if workspace.reviewSeen >= len(model.upgradeReviewLines()) {
			return "a type exact approval phrase · Enter alone never applies · Esc close · Tab leave review"
		}
		return "↑/↓ PgUp/PgDn read every target and effect · a locked until full review · Esc close"
	}
	if workspace.technical {
		return "d main facts · Esc back to details · ↑/↓ scroll"
	}
	if workspace.details {
		return "d technical evidence · Enter/Esc back · ↑/↓ scroll"
	}
	switch model.subtab {
	case subtabAvailable:
		if !policyAllowed(workspace.discovery.GetPublicCataloguePolicy()) {
			return "Refresh disabled · Enter details · d technical · f/c sources"
		}
		return "Enter details · d technical · f/c sources · / search · r HTTPS refresh · n next"
	case subtabUpdates:
		return model.managementUpdatesFooter()
	case subtabJobs:
		return model.managementJobsFooter()
	case subtabInstalled, subtabProviders, subtabCount:
		return ""
	}
	return ""
}

func (model *Model) managementUpdatesFooter() string {
	workspace := &model.management
	switch {
	case workspace.discovery.GetOwner() == nil || len(workspace.discovery.GetProviders()) == 0:
		return "r rediscover owner · d technical · no automatic startup"
	case workspace.selectingProvider:
		return "Enter choose provider · d technical · Tab next"
	case !policyAllowed(model.managedProvider().GetQueryPolicy()):
		return "Query disabled · Enter details · d technical · p provider"
	case model.upgradeDisabledReason(model.selectedUpdate()) != "":
		return "Upgrade unavailable · Enter details · d technical · r native query · p provider"
	default:
		return "u review formula · Enter details · d technical · r native query · p provider"
	}
}

func (model *Model) managementJobsFooter() string {
	workspace := &model.management
	if model.selectedJob().GetStorageQuarantined() {
		if workspace.possibleSubmission {
			return "l read-only lookup · Enter details · d technical · never retry or replay"
		}
		return "Enter details · d technical · r read-only jobs · never retry or replay"
	}
	if workspace.possibleSubmission {
		return "l read-only lookup · Enter details · d technical · never resubmit"
	}
	if workspace.discovery.GetOwner() == nil {
		return "r rediscover owner · d technical · no automatic startup"
	}
	return "Enter details · d technical · r refresh · n next"
}

func catalogueSourceName(source v1.PackageCatalogueSource) string {
	if source == v1.PackageCatalogueSource_PACKAGE_CATALOGUE_SOURCE_HOMEBREW_CASK {
		return "Homebrew cask"
	}
	return "Homebrew formula"
}

func (model *Model) managementDetailLines() []string {
	if model.management.proposal != nil {
		return model.upgradeReviewLines()
	}
	if model.management.technical {
		return wrapManagementLines(
			model.managementTechnicalLines(),
			max(minimumDetailWidth, model.width-frameBorderCells),
		)
	}
	return model.managementSelectedLines()
}

// Values are escaped by Description before styling. This wrapper preserves trusted ANSI.
func wrapManagementLines(values []string, width int) []string {
	lines := make([]string, 0, len(values))
	for _, value := range values {
		for line := range strings.SplitSeq(ansi.Hardwrap(value, max(1, width), true), "\n") {
			lines = append(lines, line)
		}
	}
	return lines
}

func (model *Model) scrollManagementDetail(key string, count int) {
	workspace := &model.management
	visible := max(1, model.managementBodyHeight()-frameBorderCells)
	switch key {
	case keyUp, "k":
		workspace.detailOffset--
	case keyDown, "j":
		workspace.detailOffset++
	case keyPageUp, keyControlU:
		workspace.detailOffset -= visible
	case keyPageDown, keyControlD:
		workspace.detailOffset += visible
	case keyHome, "g":
		workspace.detailOffset = 0
	case keyEnd, "G":
		workspace.detailOffset = count
	}
	workspace.detailOffset = min(max(0, workspace.detailOffset), max(0, count-visible))
}

func (model *Model) managementSelectedLines() []string {
	switch model.subtab {
	case subtabAvailable:
		return model.catalogueDetailLines()
	case subtabUpdates:
		if model.management.selectingProvider {
			return model.managedProviderLines(model.selectedManagedProvider())
		}
		return model.updateDetailLines()
	case subtabJobs:
		return model.jobDetailLines()
	case subtabInstalled, subtabProviders, subtabCount:
		return nil
	}
	return nil
}

func (model *Model) managementTechnicalLines() []string {
	var lines []string
	switch model.subtab {
	case subtabAvailable:
		lines = model.catalogueTechnicalLines()
	case subtabUpdates:
		if model.management.selectingProvider {
			lines = model.managedProviderTechnicalLines(model.selectedManagedProvider())
		} else {
			lines = model.updateTechnicalLines()
		}
	case subtabJobs:
		lines = model.jobTechnicalLines()
	case subtabInstalled, subtabProviders, subtabCount:
	}
	if model.management.err != "" {
		lines = append(lines, ui.DescriptionDanger(model.theme, "Error", model.management.err))
	}
	return lines
}

func (model *Model) catalogueTechnicalLines() []string {
	workspace, theme := &model.management, model.theme
	lines := []string{
		ui.Description(theme, "Source", catalogueSourceName(workspace.source)+" official HTTPS API"),
		ui.DescriptionWarning(
			theme,
			"Authority",
			"Catalogue only: not installed, installable or native upgrade evidence",
		),
		ui.Description(theme, "Refresh", policyText(workspace.discovery.GetPublicCataloguePolicy())),
	}
	if entry := model.selectedCatalogue(); entry != nil {
		lines = appendCatalogueEntryLines(theme, lines, entry)
	}
	if snapshot := workspace.catalogueSnapshots[int(workspace.source)]; snapshot != nil {
		lines = appendCatalogueSnapshotLines(theme, lines, snapshot)
	}
	return lines
}

func appendCatalogueEntryLines(theme *ui.Theme, lines []string, entry *v1.PackageCatalogueEntry) []string {
	lines = append(lines,
		ui.Description(theme, "Name", entry.GetRef().GetCanonicalName()),
		ui.Description(theme, "Full name", entry.GetFullName()),
		ui.Description(theme, "Kind", nativeKind(entry.GetRef().GetNativeKind())),
		ui.Description(theme, "Version", entry.GetNativeVersion()),
	)
	if entry.Revision != nil {
		lines = append(lines, ui.Description(theme, "Revision", strconv.FormatUint(uint64(entry.GetRevision()), 10)))
	}
	lines = append(lines,
		ui.Description(theme, "About", entry.GetDescription()),
		ui.Description(theme, "Homepage", entry.GetHomepage()),
		ui.Description(theme, "License", entry.GetLicense()),
		ui.Description(theme, "Deprecated", optionalBool(entry.GetDeprecated(), entry.Deprecated != nil)),
		ui.Description(theme, "Disabled", optionalBool(entry.GetDisabled(), entry.Disabled != nil)),
		ui.Description(theme, "Auto updates", optionalBool(entry.GetAutoUpdates(), entry.AutoUpdates != nil)),
	)
	if metadata := entry.GetMetadata(); metadata != nil {
		lines = appendCatalogueMetadataLines(theme, lines, metadata)
	}
	return lines
}

func appendCatalogueMetadataLines(theme *ui.Theme, lines []string, metadata *v1.PackageCatalogueMetadata) []string {
	return append(lines,
		ui.Description(theme, "Aliases", strings.Join(metadata.GetAliases(), ", ")),
		ui.Description(theme, "Old names", strings.Join(metadata.GetOldNames(), ", ")),
		ui.Description(theme, "Tap", metadata.GetTap()),
		ui.Description(theme, "Keg only", optionalBool(metadata.GetKegOnly(), metadata.KegOnly != nil)),
		ui.Description(theme, "Bottle", optionalBool(metadata.GetBottleAvailable(), metadata.BottleAvailable != nil)),
		ui.Description(theme, "Caveats", optionalBool(metadata.GetHasCaveats(), metadata.HasCaveats != nil)),
	)
}

func appendCatalogueSnapshotLines(theme *ui.Theme, lines []string, snapshot *v1.PackageCatalogueSnapshot) []string {
	lines = append(lines, "",
		ui.Description(theme, "Snapshot", snapshot.GetSnapshotId()),
		ui.Description(theme, "Digest", snapshot.GetContentDigest()),
		ui.Description(theme, "Generation", strconv.FormatUint(snapshot.GetGeneration(), 10)),
		ui.Description(theme, "Retrieved", managementTime(snapshot.GetRetrievedUnixNano())),
		ui.Description(theme, "Last attempt", managementTime(snapshot.GetLastAttemptUnixNano())),
		ui.Description(theme, "Complete", strconv.FormatBool(snapshot.GetComplete())),
		ui.Description(theme, "Stale", strconv.FormatBool(snapshot.GetStale())),
		ui.Description(theme, "Last error", snapshot.GetLastError()),
		ui.DescriptionWarning(theme, "Verified", "HTTPS transport origin only; digest is not a signature"),
	)
	if limits := snapshot.GetLimits(); limits != nil {
		lines = append(lines,
			ui.Description(theme, "Cache limits", fmt.Sprintf("%d entries · decoded %d B · projection %d B",
				limits.GetMaxEntries(), limits.GetMaxDecodedBytes(), limits.GetMaxProjectionBytes())),
			ui.Description(theme, "Page limits", fmt.Sprintf("%d rows / %d B; UI retains <=512 rows / 1 MiB",
				limits.GetMaxPageEntries(), limits.GetMaxPageBytes())),
		)
	}
	return lines
}

func (model *Model) managedProviderTechnicalLines(provider *v1.PackageManagedProvider) []string {
	theme := model.theme
	if provider == nil {
		return []string{
			ui.DescriptionWarning(
				theme,
				"Unavailable",
				"No managed native provider; owner is never started automatically",
			),
		}
	}
	lines := []string{
		ui.Description(
			theme,
			"Scope",
			provider.GetDisplayScope(),
		),
		ui.Description(theme, "Provider", provider.GetProviderInstanceId()),
		ui.Description(
			theme,
			"Family",
			provider.GetFamily(),
		),
		ui.Description(theme, "Queries", policyText(provider.GetQueryPolicy())),
		ui.Description(theme, "Formula", policyText(provider.GetFormulaUpgradePolicy())),
		ui.DescriptionWarning(theme, "Casks", "Native outdated facts only; all cask execution is unsupported"),
	}
	return appendExecutionIdentity(theme, lines, provider.GetIdentity())
}

func appendExecutionIdentity(theme *ui.Theme, lines []string, identity *v1.PackageExecutionIdentity) []string {
	owner := identity.GetOwner()
	engineVersion := valueNotEstablished
	if identity != nil && identity.EngineVersion != nil {
		engineVersion = identity.GetEngineVersion()
	}
	return append(
		lines,
		ui.Description(theme, "Owner", owner.GetOwnerId()),
		ui.Description(theme, "Store epoch", owner.GetStoreEpoch()),
		ui.Description(
			theme,
			"Owner auth",
			strings.TrimPrefix(owner.GetAuthentication().String(), "PACKAGE_OWNER_AUTHENTICATION_"),
		),
		ui.Description(
			theme,
			"Policy rev",
			owner.GetPolicyRevision(),
		),
		ui.Description(theme, "Provider", identity.GetProviderInstanceId()),
		ui.Description(theme, "Engine", identity.GetEngineKind()),
		ui.Description(theme, "Version", engineVersion),
		ui.Description(
			theme,
			"Evidence",
			strings.TrimPrefix(identity.GetEngineVersionEvidence().String(), "PACKAGE_ENGINE_VERSION_EVIDENCE_"),
		),
		ui.Description(
			theme,
			"Profile",
			identity.GetExecutionProfileId(),
		),
		ui.Description(theme, "Code digest", identity.GetCodeDigest()),
		ui.Description(
			theme,
			"Config",
			identity.GetConfigDigest(),
		),
		ui.Description(theme, "Context", identity.GetContextDigest()),
	)
}

func (model *Model) updateTechnicalLines() []string {
	workspace, theme := &model.management, model.theme
	entry := model.selectedUpdate()
	lines := []string{
		ui.DescriptionWarning(
			theme,
			"Authority",
			"Structured native full-prefix outdated evidence, never catalogue or SemVer inference",
		),
	}
	if entry != nil {
		lines = append(
			lines,
			ui.Description(theme, "Target", entry.GetRef().GetCanonicalName()),
			ui.Description(theme, "Full name", entry.GetFullName()),
			ui.Description(
				theme,
				"Kind",
				nativeKind(entry.GetRef().GetNativeKind()),
			),
			ui.Description(theme, "Installed", strings.Join(entry.GetInstalledVersions(), ", ")),
			ui.Description(
				theme,
				"Candidate",
				entry.GetCurrentVersion(),
			),
			ui.Description(theme, "Pinned", optionalBool(entry.GetPinned(), entry.Pinned != nil)),
			ui.Description(theme, "HEAD", optionalBool(entry.GetHead(), entry.Head != nil)),
			ui.Description(
				theme,
				"Eligibility",
				updateEligibility(entry),
			),
			ui.Description(theme, "Native reason", entry.GetUnsupportedReason()),
			ui.Description(theme, "Definition", entry.GetDefinitionDigest()),
		)
	}
	if reason := model.upgradeDisabledReason(entry); reason != "" {
		lines = append(lines, ui.DescriptionWarning(theme, "Upgrade", reason))
	} else {
		lines = append(
			lines,
			ui.Description(theme, "Upgrade", "u opens a complete effect-envelope review; Enter never applies"),
		)
	}
	if snapshot := workspace.updatesSnapshot; snapshot != nil {
		lines = append(
			lines,
			"",
			ui.Description(theme, "Snapshot", snapshot.GetSnapshotId()),
			ui.Description(theme, "Started", managementTime(snapshot.GetCollectionStartUnixNano())),
			ui.Description(
				theme,
				"Collected",
				managementTime(snapshot.GetCollectionEndUnixNano()),
			),
			ui.Description(theme, "Complete", strconv.FormatBool(snapshot.GetComplete())),
			ui.Description(
				theme,
				"Stale",
				strconv.FormatBool(snapshot.GetStale()),
			),
			ui.Description(theme, "Last error", snapshot.GetLastError()),
		)
		lines = appendExecutionIdentity(theme, lines, snapshot.GetIdentity())
	} else {
		lines = append(lines, model.managedProviderTechnicalLines(model.managedProvider())...)
	}
	return lines
}

func (model *Model) upgradeReviewLines() []string {
	proposal, theme := model.management.proposal, model.theme
	if proposal == nil {
		return nil
	}
	lines := []string{
		ui.DescriptionWarning(
			theme,
			"Approval",
			"Homebrew native current-policy effect envelope; NOT a frozen solver, dependency or version changeset",
		),
		ui.Description(
			theme,
			"Target",
			proposal.GetSelection().GetCanonicalName(),
		),
		ui.Description(theme, "Scope", model.proposalScope()),
		ui.Description(theme, "Kind", nativeKind(proposal.GetSelection().GetNativeKind())),
		ui.Description(
			theme,
			"Installed",
			strings.Join(proposal.GetObservedInstalledVersions(), ", "),
		),
		ui.Description(theme, "Candidate", proposal.GetObservedCurrentVersion()),
		ui.Description(
			theme,
			"Snapshot",
			proposal.GetSelection().GetSnapshotId(),
		),
		ui.Description(theme, "Definition", proposal.GetDefinitionDigest()),
		ui.Description(
			theme,
			"Proposal",
			proposal.GetProposalId(),
		),
		ui.Description(theme, "Intent", proposal.GetIntentDigest()),
		ui.Description(
			theme,
			"Actor",
			proposal.GetAuthenticatedActor(),
		),
		ui.Description(theme, "Created", managementTime(proposal.GetCreatedUnixNano())),
		ui.Description(
			theme,
			"Expires",
			managementTime(proposal.GetExpiresUnixNano()),
		),
		ui.Description(theme, "Token expiry", managementTime(proposal.GetAttemptTokenExpiresUnixNano())),
	}
	lines = appendExecutionIdentity(theme, lines, proposal.GetIdentity())
	lines = append(
		lines,
		"",
		ui.DescriptionWarning(
			theme,
			"Effects",
			"Review all eight boundaries. Provider controls are not a sandbox; no automatic retry or rollback.",
		),
	)
	for _, disclosure := range proposalDisclosures(proposal) {
		control := strings.TrimPrefix(disclosure.boundary.GetControl().String(), "PACKAGE_EFFECT_CONTROL_")
		lines = append(
			lines,
			"",
			ui.DescriptionWarning(theme, disclosure.label, control),
			ui.Description(theme, "Disclosure", disclosure.boundary.GetDisclosure()),
		)
	}
	lines = append(
		lines,
		"",
		ui.DescriptionWarning(
			theme,
			"Lifetime",
			"Native writes continue under the durable owner if Console closes or disconnects. Cancellation is unsupported or too late.",
		),
		ui.DescriptionWarning(
			theme,
			"Recovery",
			"A lost acknowledgement is possible_submission. Read the original key + digest; never resubmit or infer safety from NOT_FOUND.",
		),
		ui.Description(theme, "Exact phrase", proposal.GetRequiredConfirmationPhrase()),
		ui.DescriptionWarning(
			theme,
			"Confirm",
			"Read every target and disclosure, then a to type the exact phrase. Enter alone never updates.",
		),
	)
	return wrapManagementLines(lines, max(minimumDetailWidth, model.width-frameBorderCells))
}

func (model *Model) jobTechnicalLines() []string {
	job := model.selectedJob()
	if job == nil {
		return model.emptyJobDetailLines()
	}
	if job.GetStorageQuarantined() {
		return model.quarantinedJobLines(job)
	}
	theme := model.theme
	lines := []string{
		ui.Description(theme, "Job", job.GetRef().GetJobId()),
		ui.Description(theme, "Target", job.GetSelection().GetCanonicalName()),
		ui.Description(theme, "Kind", nativeKind(job.GetSelection().GetNativeKind())),
		ui.Description(theme, "Intent", job.GetIntentDigest()),
		ui.Description(theme, "Sequence", strconv.FormatUint(job.GetSequence(), 10)),
		ui.Description(theme, "Phase", strings.TrimPrefix(job.GetPhase().String(), "PACKAGE_JOB_PHASE_")),
		ui.DescriptionWarning(
			theme,
			"Submission",
			strings.TrimPrefix(job.GetSubmission().String(), "PACKAGE_JOB_SUBMISSION_"),
		),
		ui.Description(theme, "Created", managementTime(job.GetCreatedUnixNano())),
	}
	if job.StartedUnixNano != nil {
		lines = append(lines, ui.Description(theme, "Started", managementTime(job.GetStartedUnixNano())))
	}
	if job.EndedUnixNano != nil {
		lines = append(lines, ui.Description(theme, "Ended", managementTime(job.GetEndedUnixNano())))
	}
	lines = appendNativeResultLines(theme, lines, job.GetNativeResult())
	lines = appendVerificationLines(theme, lines, job.GetVerification())
	lines = appendJobRecoveryLines(theme, lines, job)
	return appendExecutionIdentity(theme, lines, job.GetIdentity())
}

func (model *Model) emptyJobDetailLines() []string {
	theme := model.theme
	if !model.management.possibleSubmission {
		return []string{ui.Description(theme, "Jobs", "r reads retained jobs; no native command or owner startup")}
	}
	return []string{
		ui.DescriptionWarning(theme, "Submission", "possible_submission; native effects may have begun"),
		ui.DescriptionWarning(
			theme,
			"Recovery",
			"l performs read-only GetJob using original attempt token + digest against the same authenticated owner",
		),
		ui.DescriptionWarning(
			theme,
			"Absent job",
			"NOT_FOUND, expired lookup or owner loss never proves safe replay. Never resubmit.",
		),
	}
}

func appendNativeResultLines(theme *ui.Theme, lines []string, native *v1.PackageNativeResult) []string {
	if native == nil {
		return append(lines, ui.Description(theme, "Native", valueNotObserved))
	}
	lines = append(lines, "",
		ui.Description(theme, "Native", strings.TrimPrefix(native.GetOutcome().String(), "PACKAGE_NATIVE_OUTCOME_")),
		ui.Description(theme, "Started", strconv.FormatBool(native.GetStarted())),
		ui.Description(theme, "Exited", strconv.FormatBool(native.GetExited())),
	)
	if native.ExitCode != nil {
		lines = append(lines, ui.Description(theme, "Exit code", strconv.Itoa(int(native.GetExitCode()))))
	}
	if native.Signal != nil {
		lines = append(lines, ui.Description(theme, "Signal", native.GetSignal()))
	}
	return lines
}

func appendVerificationLines(theme *ui.Theme, lines []string, verification *v1.PackageTargetVerification) []string {
	if verification == nil {
		return append(lines, ui.Description(theme, "Verification", "not observed; never inferred from native exit"))
	}
	return append(
		lines,
		"",
		ui.Description(
			theme,
			"Verification",
			strings.TrimPrefix(verification.GetStatus().String(), "PACKAGE_VERIFICATION_STATUS_"),
		),
		ui.Description(theme, "Before", strings.Join(verification.GetBeforeInstalledVersions(), ", ")),
		ui.Description(theme, "After", strings.Join(verification.GetAfterInstalledVersions(), ", ")),
		ui.Description(theme, "Expected", verification.GetExpectedCurrentVersion()),
		ui.Description(theme, "Verified at", managementTime(verification.GetCollectionEndUnixNano())),
		ui.Description(theme, "Reason", verification.GetReason()),
	)
}

func appendJobRecoveryLines(theme *ui.Theme, lines []string, job *v1.PackageJobReceipt) []string {
	return append(
		lines,
		"",
		ui.Description(theme, "Output", outputSummary(job.GetOutput())),
		ui.DescriptionWarning(
			theme,
			"Raw output",
			"Never rendered as terminal text; counters distinguish drainage from diagnostic loss",
		),
		ui.DescriptionWarning(
			theme,
			"Cancellation",
			strings.TrimPrefix(job.GetCancellation().String(), "PACKAGE_CANCELLATION_SUPPORT_"),
		),
		ui.DescriptionWarning(theme, "Ambiguity", job.GetAmbiguityReason()),
		ui.DescriptionWarning(theme, "Recovery", job.GetRecoveryReason()),
		ui.DescriptionWarning(theme, "Effects unknown", strconv.FormatBool(job.GetContinuingEffectsUnknown())),
		ui.DescriptionWarning(theme, "Active barrier", strconv.FormatBool(job.GetActiveBarrier())),
		ui.Description(theme, "Actor", job.GetAuthenticatedActor()),
		ui.Description(theme, "Token expiry", managementTime(job.GetAttemptTokenExpiresUnixNano())),
		ui.DescriptionWarning(
			theme,
			"Quality",
			strings.TrimPrefix(job.GetEffectEnvelopeQuality().String(), "PACKAGE_EFFECT_ENVELOPE_QUALITY_"),
		),
	)
}

func (model *Model) quarantinedJobLines(job *v1.PackageJobReceipt) []string {
	theme := model.theme
	identity := job.GetIdentity()
	return []string{
		ui.DescriptionWarning(theme, "Storage", "Target unknown · storage evidence lost · may have submitted"),
		ui.DescriptionWarning(theme, "Target", "unknown; no installation, catalogue or name match can reconstruct it"),
		ui.Description(theme, "Job", job.GetRef().GetJobId()),
		ui.Description(theme, "Owner", job.GetRef().GetOwnerId()),
		ui.Description(theme, "Store epoch", job.GetRef().GetStoreEpoch()),
		ui.Description(theme, "Provider", identity.GetProviderInstanceId()),
		ui.Description(theme, "Intent", job.GetIntentDigest()),
		ui.Description(theme, "Sequence", strconv.FormatUint(job.GetSequence(), 10)),
		ui.DescriptionWarning(theme, "Phase", strings.TrimPrefix(job.GetPhase().String(), "PACKAGE_JOB_PHASE_")),
		ui.DescriptionWarning(
			theme,
			"Submission",
			strings.TrimPrefix(job.GetSubmission().String(), "PACKAGE_JOB_SUBMISSION_"),
		),
		ui.DescriptionWarning(
			theme,
			"Native",
			"unknown (INDETERMINATE); native start, exit and completion evidence lost",
		),
		ui.DescriptionWarning(
			theme,
			"Verification",
			"unknown (INDETERMINATE); no requested-target before/after evidence",
		),
		ui.DescriptionWarning(
			theme,
			"Output",
			"storage evidence lost; native drainage and retained diagnostics not established",
		),
		ui.DescriptionWarning(
			theme,
			"Code context",
			"execution profile, code, configuration and context evidence lost; no execution authority",
		),
		ui.DescriptionWarning(theme, "Effects unknown", strconv.FormatBool(job.GetContinuingEffectsUnknown())),
		ui.DescriptionWarning(theme, "Active barrier", strconv.FormatBool(job.GetActiveBarrier())),
		ui.DescriptionWarning(theme, "Ambiguity", job.GetAmbiguityReason()),
		ui.DescriptionWarning(theme, "Recovery", job.GetRecoveryReason()),
		ui.Description(theme, "Actor", job.GetAuthenticatedActor()),
		ui.Description(theme, "Token expiry", managementTime(job.GetAttemptTokenExpiresUnixNano())),
		ui.DescriptionWarning(
			theme,
			"Read only",
			"No native action, retry, replay, cancellation or inferred settlement. Missing storage evidence is not non-submission.",
		),
	}
}
