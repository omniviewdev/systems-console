package packages

import (
	"context"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"google.golang.org/protobuf/proto"
)

type managedProviderRows []*v1.PackageManagedProvider

func (rows managedProviderRows) Len() int             { return len(rows) }
func (rows managedProviderRows) Key(index int) string { return rows[index].GetProviderInstanceId() }
func (rows managedProviderRows) Cells(index int, cells []string) {
	provider := rows[index]
	cells[0], cells[1], cells[2] = provider.GetDisplayScope(), policyLabel(
		provider.GetQueryPolicy(),
	), policyLabel(
		provider.GetFormulaUpgradePolicy(),
	)
}

func policyLabel(policy *v1.PackagePolicy) string {
	if policy == nil {
		return "UNAVAILABLE"
	}
	return strings.TrimPrefix(policy.GetStatus().String(), "PACKAGE_POLICY_STATUS_")
}

func (model *Model) managedProvider() *v1.PackageManagedProvider {
	for _, provider := range model.management.discovery.GetProviders() {
		if provider.GetProviderInstanceId() == model.management.providerID {
			return provider
		}
	}
	return nil
}

func (model *Model) selectedManagedProvider() *v1.PackageManagedProvider {
	providers := model.management.discovery.GetProviders()
	if len(providers) == 0 {
		return nil
	}
	return providers[min(model.management.providerTable.Index(), len(providers)-1)]
}

func (model *Model) chooseManagedProvider() tea.Cmd {
	workspace := &model.management
	provider := model.selectedManagedProvider()
	if provider == nil {
		workspace.err = "No managed native provider. Configure and deliberately start an authenticated owner; Console never starts it."
		return nil
	}
	workspace.stop()
	if workspace.providerID != provider.GetProviderInstanceId() {
		workspace.updatesSnapshot, workspace.updatesPage = nil, nil
		workspace.updatesQuery = ""
	}
	workspace.providerID, workspace.selectingProvider = provider.GetProviderInstanceId(), false
	workspace.err = ""
	if workspace.updatesSnapshot != nil {
		return model.pageUpdates("")
	}
	// Selection alone never runs a native command.
	return nil
}

func (model *Model) refreshUpdates() tea.Cmd {
	workspace := &model.management
	if workspace.selectingProvider || workspace.providerID == "" {
		workspace.err = "Select an exact native provider with Enter before requesting a full-prefix native query"
		return nil
	}
	provider := model.managedProvider()
	if provider == nil || !policyAllowed(provider.GetQueryPolicy()) {
		workspace.err = "Native update query disabled: " + policyText(provider.GetQueryPolicy())
		return nil
	}
	workspace.updatesPage, workspace.updatesSnapshot, workspace.proposal = nil, nil, nil
	api, providerID := workspace.api, workspace.providerID
	request := &v1.PackageUpdatesRefreshRequest{ProviderInstanceId: providerID}
	return model.managementCommand(managementUpdatesRefresh, request, func(ctx context.Context) (proto.Message, error) {
		return api.RefreshPackageUpdates(ctx, providerID)
	})
}

func (model *Model) pageUpdates(cursor string) tea.Cmd {
	workspace := &model.management
	if workspace.selectingProvider || workspace.updatesSnapshot.GetSnapshotId() == "" {
		workspace.err = "No native update snapshot. Select a provider, then r explicitly queries its full prefix."
		return nil
	}
	api := workspace.api
	request := &v1.PackageUpdatesPageRequest{
		ProviderInstanceId: workspace.providerID,
		SnapshotId:         workspace.updatesSnapshot.GetSnapshotId(),
		Query:              workspace.updatesQuery,
		Cursor:             cursor,
		PageSize:           managementPageSize,
	}
	return model.managementCommand(managementUpdatesPage, request, func(ctx context.Context) (proto.Message, error) {
		return api.PagePackageUpdates(ctx, request)
	})
}

type updateRows []*v1.PackageUpdateEntry

func (rows updateRows) Len() int             { return len(rows) }
func (rows updateRows) Key(index int) string { return updateRefKey(rows[index].GetRef()) }
func (rows updateRows) Cells(index int, cells []string) {
	entry := rows[index]
	cells[0] = entry.GetRef().GetCanonicalName()
	if separator := strings.LastIndexByte(cells[0], '/'); separator >= 0 {
		cells[0] = cells[0][separator+1:]
	}
	installed := valueNotObserved
	if versions := entry.GetInstalledVersions(); len(versions) != 0 {
		installed = versions[0]
		if len(versions) > 1 {
			installed = strconv.Itoa(len(versions)) + " installed"
		}
	}
	cells[1] = installed + " → " + entry.GetCurrentVersion()
	cells[2] = updateEligibility(entry)
}

func updateEligibility(entry *v1.PackageUpdateEntry) string {
	if entry.GetPinned() {
		return "pinned"
	}
	if entry.GetHead() {
		return "HEAD excluded"
	}
	if entry.GetRef().GetNativeKind() == v1.PackageNativeKind_PACKAGE_NATIVE_KIND_CASK {
		return "cask: read only"
	}
	switch entry.GetEligibility() {
	case v1.PackageUpdateEligibility_PACKAGE_UPDATE_ELIGIBILITY_FORMULA_CANDIDATE:
		return "formula candidate"
	case v1.PackageUpdateEligibility_PACKAGE_UPDATE_ELIGIBILITY_INFORMATION_ONLY:
		return "information only"
	case v1.PackageUpdateEligibility_PACKAGE_UPDATE_ELIGIBILITY_INELIGIBLE:
		return "ineligible"
	case v1.PackageUpdateEligibility_PACKAGE_UPDATE_ELIGIBILITY_UNSPECIFIED:
		return valueNotEstablished
	}
	return valueNotEstablished
}

func (model *Model) selectedUpdate() *v1.PackageUpdateEntry {
	entries := model.management.updatesPage.GetEntries()
	if model.management.selectingProvider || len(entries) == 0 {
		return nil
	}
	return entries[min(model.management.updatesTable.Index(), len(entries)-1)]
}

func (model *Model) upgradeDisabledReason(entry *v1.PackageUpdateEntry) string {
	if model.management.possibleSubmission {
		return "An earlier submission remains unresolved. Open Jobs and use read-only lookup; never resubmit."
	}
	if entry == nil {
		return "Select an exact native update target"
	}
	if entry.GetRef().GetNativeKind() != v1.PackageNativeKind_PACKAGE_NATIVE_KIND_FORMULA {
		return "Cask upgrades unavailable: installer, privilege, auto_updates and greedy policy are not supported"
	}
	if entry.Pinned == nil || entry.Head == nil || entry.GetPinned() || entry.GetHead() ||
		entry.GetEligibility() != v1.PackageUpdateEligibility_PACKAGE_UPDATE_ELIGIBILITY_FORMULA_CANDIDATE {
		if entry.GetUnsupportedReason() != "" {
			return entry.GetUnsupportedReason()
		}
		return "Formula upgrade requires native candidate eligibility and explicitly false pin and HEAD evidence"
	}
	workspace := &model.management
	if entry.GetRef().GetProviderInstanceId() != workspace.providerID ||
		entry.GetRef().
			GetSnapshotId() !=
			workspace.updatesPage.GetSnapshot().
				GetSnapshotId() ||
		!workspace.updatesPage.GetSnapshot().GetComplete() {
		return "Selection is not bound to the current complete native provider snapshot"
	}
	provider := model.managedProvider()
	if provider == nil || !policyAllowed(provider.GetFormulaUpgradePolicy()) {
		return "Formula upgrade disabled: " + policyText(provider.GetFormulaUpgradePolicy())
	}
	return ""
}

func (model *Model) proposeSelectedUpgrade() tea.Cmd {
	workspace := &model.management
	entry := model.selectedUpdate()
	if reason := model.upgradeDisabledReason(entry); reason != "" {
		workspace.err = reason
		return nil
	}
	api := workspace.api
	selection := proto.CloneOf(entry.GetRef())
	return model.managementCommand(managementPropose, selection, func(ctx context.Context) (proto.Message, error) {
		return api.ProposePackageUpgrade(ctx, selection)
	})
}

type effectDisclosure struct {
	boundary *v1.PackageEffectBoundary
	label    string
}

func proposalDisclosures(proposal *v1.PackageUpgradeProposal) []effectDisclosure {
	envelope := proposal.GetEffectEnvelope()
	return []effectDisclosure{
		{boundary: envelope.GetCode(), label: "Code"},
		{boundary: envelope.GetNetwork(), label: "Network"},
		{boundary: envelope.GetCache(), label: "Cache"},
		{boundary: envelope.GetDependencies(), label: "Dependencies"},
		{boundary: envelope.GetScripts(), label: "Scripts"},
		{boundary: envelope.GetCleanup(), label: "Cleanup"},
		{boundary: envelope.GetElevation(), label: "Elevation"},
		{boundary: envelope.GetExternalRaces(), label: "External races"},
	}
}

func (model *Model) proposalReady() bool {
	proposal := model.management.proposal
	if proposal == nil || proposal.GetProposalId() == "" || proposal.GetIntentDigest() == "" ||
		proposal.GetAttemptToken() == "" || proposal.GetRequiredConfirmationPhrase() == "" ||
		proposal.GetSelection().GetNativeKind() != v1.PackageNativeKind_PACKAGE_NATIVE_KIND_FORMULA ||
		!sameUpdateRef(proposal.GetSelection(), model.selectedUpdate().GetRef()) ||
		!sameOwner(proposal.GetIdentity().GetOwner(), model.management.discovery.GetOwner()) ||
		proposal.GetEffectEnvelope().
			GetQuality() !=
			v1.PackageEffectEnvelopeQuality_PACKAGE_EFFECT_ENVELOPE_QUALITY_NATIVE_CURRENT_POLICY {
		return false
	}
	if model.proposalScope() == "" {
		return false
	}
	for _, disclosure := range proposalDisclosures(proposal) {
		if disclosure.boundary.GetControl() == v1.PackageEffectControl_PACKAGE_EFFECT_CONTROL_UNSPECIFIED ||
			disclosure.boundary.GetDisclosure() == "" {
			return false
		}
	}
	now := time.Now().UnixNano()
	return proposal.GetExpiresUnixNano() > now && proposal.GetAttemptTokenExpiresUnixNano() > now
}

func (model *Model) proposalScope() string {
	proposal, provider := model.management.proposal, model.managedProvider()
	if proposal == nil || provider == nil ||
		provider.GetProviderInstanceId() != proposal.GetSelection().GetProviderInstanceId() ||
		!sameOwner(provider.GetIdentity().GetOwner(), proposal.GetIdentity().GetOwner()) {
		return ""
	}
	return provider.GetDisplayScope()
}

// Only explicit review input establishes visible exposure; resize, render and async results do not.
// Contiguous credit prevents jumping straight to End from bypassing unread disclosures.
func (model *Model) recordReviewInput() {
	workspace := &model.management
	if workspace.proposal == nil || model.width < minimumReviewWidth || workspace.approving {
		return
	}
	visible := max(0, model.managementBodyHeight()-frameBorderCells)
	if visible == 0 {
		return
	}
	lines := model.upgradeReviewLines()
	offset := min(workspace.detailOffset, max(0, len(lines)-visible))
	if offset <= workspace.reviewSeen {
		workspace.reviewSeen = min(len(lines), max(workspace.reviewSeen, offset+visible))
	}
}

func (model *Model) updateUpgradeReview(key string) tea.Cmd {
	workspace := &model.management
	switch key {
	case keyEscape:
		workspace.proposal, workspace.approval, workspace.reviewSeen = nil, "", 0
		workspace.detailOffset = 0
		return nil
	case "a":
		model.recordReviewInput()
		if workspace.reviewSeen < len(model.upgradeReviewLines()) {
			workspace.err = "Read every target and disclosure before typing approval; scroll without skipping unread lines"
			return nil
		}
		if !model.proposalReady() {
			workspace.err = "Proposal is incomplete, mismatched or expired; close review and request a new proposal"
			return nil
		}
		workspace.err = ""
		if !model.approvalFits() {
			workspace.err = "Resize to show the full required phrase and approval input before typing confirmation"
			return nil
		}
		workspace.approval, workspace.approving = "", true
		return nil
	case keyEnter:
		model.recordReviewInput()
		workspace.err = "Enter alone never applies updates. Read the complete effect envelope, then a to type its exact phrase."
		return nil
	case keyUp, "k", keyDown, "j", keyPageUp, keyControlU, keyPageDown, keyControlD, keyHome, "g", keyEnd, "G":
		model.recordReviewInput()
		model.scrollManagementDetail(key, len(model.upgradeReviewLines()))
	}
	return nil
}

func (model *Model) updateManagementApproval(message tea.Msg) tea.Cmd {
	workspace := &model.management
	switch event := message.(type) {
	case tea.KeyPressMsg:
		switch event.String() {
		case keyEscape:
			workspace.approving, workspace.approval = false, ""
			return nil
		case keyEnter:
			if !model.proposalReady() || workspace.reviewSeen < len(model.upgradeReviewLines()) {
				workspace.err = "Approval unavailable: proposal expired, changed or lacks complete review"
				return nil
			}
			if workspace.approval != workspace.proposal.GetRequiredConfirmationPhrase() {
				workspace.err = "Approval phrase must match exactly, including case and spaces"
				return nil
			}
			return model.submitReviewedUpgrade()
		case keyControlU:
			workspace.approval = ""
		case keyBackspace:
			workspace.approval = trimLastRune(workspace.approval)
		default:
			workspace.approval = appendManagementText(workspace.approval, event.Key().Text, maxApprovalBytes)
		}
	case tea.PasteMsg:
		workspace.approval = appendManagementText(workspace.approval, event.Content, maxApprovalBytes)
	}
	return nil
}

func (model *Model) submitReviewedUpgrade() tea.Cmd {
	workspace := &model.management
	proposal, api := workspace.proposal, workspace.api
	request := &v1.PackageUpgradeSubmitRequest{
		ProposalId: proposal.GetProposalId(), IntentDigest: proposal.GetIntentDigest(),
		AttemptToken: proposal.GetAttemptToken(), ApprovalPhrase: workspace.approval,
	}
	workspace.recovery = &v1.PackageJobKey{
		AttemptToken: proposal.GetAttemptToken(),
		IntentDigest: proposal.GetIntentDigest(),
	}
	workspace.recoveryOwner = proto.CloneOf(proposal.GetIdentity().GetOwner())
	// Until an acknowledgement arrives, only a read-only lookup may resolve submission.
	workspace.possibleSubmission = true
	workspace.proposal, workspace.approval, workspace.approving = nil, "", false
	return model.managementCommand(managementSubmit, request, func(ctx context.Context) (proto.Message, error) {
		return api.SubmitPackageUpgrade(ctx, request)
	})
}

func trimLastRune(value string) string {
	if value == "" {
		return value
	}
	_, size := utf8.DecodeLastRuneInString(value)
	return value[:len(value)-size]
}

func appendManagementText(value, text string, limit int) string {
	for offset, character := range text {
		if offset >= limit {
			break
		}
		if !unicode.IsGraphic(character) || len(value)+utf8.RuneLen(character) > limit {
			continue
		}
		value += string(character)
	}
	return value
}
