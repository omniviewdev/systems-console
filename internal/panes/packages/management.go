package packages

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"
	"google.golang.org/protobuf/proto"

	"github.com/omniviewdev/systems-console/internal/pane"
	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	managementPageSize        = 50
	managementMaxRows         = 512
	managementMaxBytes        = 1 << 20
	managementTimeout         = 125 * time.Second
	managementPollInterval    = time.Second
	catalogueVersionWidth     = 20
	updateTransitionWidth     = 29
	updateEligibilityWidth    = 17
	jobPhaseWidth             = 15
	jobSubmissionWidth        = 19
	managementPolicyWidth     = 13
	maxQueryTerms             = 8
	maxApprovalBytes          = 4096
	minimumReviewWidth        = 40
	minimumDetailWidth        = 20
	managementHeaderLines     = packageHeaderLines + 1
	approvalFixedLines        = managementHeaderLines + 1 + frameBorderCells
	approvalScrollMarkerCells = 2
)

type packageSubtab uint8

const (
	subtabInstalled packageSubtab = iota
	subtabAvailable
	subtabUpdates
	subtabJobs
	subtabProviders
	subtabCount
)

func (tab packageSubtab) managed() bool {
	return tab == subtabAvailable || tab == subtabUpdates || tab == subtabJobs
}

type managementClient interface {
	DiscoverPackageManagement(context.Context) (*v1.PackageManagementDiscoverResult, error)
	RefreshPackageCatalogue(context.Context, v1.PackageCatalogueSource) (*v1.PackageCatalogueSnapshot, error)
	SearchPackageCatalogue(context.Context, *v1.PackageCatalogueSearchRequest) (*v1.PackageCataloguePage, error)
	PagePackageCatalogue(context.Context, *v1.PackageCataloguePageRequest) (*v1.PackageCataloguePage, error)
	RefreshPackageUpdates(context.Context, string) (*v1.PackageUpdateSnapshot, error)
	PagePackageUpdates(context.Context, *v1.PackageUpdatesPageRequest) (*v1.PackageUpdatesPage, error)
	ProposePackageUpgrade(context.Context, *v1.PackageUpdateRef) (*v1.PackageUpgradeProposal, error)
	SubmitPackageUpgrade(context.Context, *v1.PackageUpgradeSubmitRequest) (*v1.PackageJobReceipt, error)
	GetPackageJob(context.Context, *v1.PackageJobGetRequest) (*v1.PackageJobReceipt, error)
	ListPackageJobs(context.Context, *v1.PackageJobsListRequest) (*v1.PackageJobsPage, error)
}

type managementOperation uint8

const (
	managementDiscover managementOperation = iota
	managementCatalogueRefresh
	managementCataloguePage
	managementUpdatesRefresh
	managementUpdatesPage
	managementPropose
	managementSubmit
	managementGetJob
	managementListJobs
	managementRecoverJob
)

type managementMsg struct {
	result       proto.Message
	err          error
	sessionEpoch uint64
	viewEpoch    viewEpoch
	requestEpoch uint64
	tab          packageSubtab
	operation    managementOperation
}

type managementWorkspace struct {
	api                managementClient
	request            proto.Message
	cancel             context.CancelFunc
	pollCancel         context.CancelFunc
	discovery          *v1.PackageManagementDiscoverResult
	catalogueSnapshots [3]*v1.PackageCatalogueSnapshot
	cataloguePage      *v1.PackageCataloguePage
	updatesSnapshot    *v1.PackageUpdateSnapshot
	updatesPage        *v1.PackageUpdatesPage
	jobsPage           *v1.PackageJobsPage
	proposal           *v1.PackageUpgradeProposal
	recovery           *v1.PackageJobKey
	recoveryOwner      *v1.PackageOwnerIdentity
	catalogueTable     *ui.Table
	updatesTable       *ui.Table
	jobsTable          *ui.Table
	providerTable      *ui.Table
	providerID         string
	catalogueQuery     string
	updatesQuery       string
	draft              string
	err                string
	approval           string
	epoch              uint64
	pollEpoch          uint64
	detailOffset       int
	reviewSeen         int
	source             v1.PackageCatalogueSource
	operation          managementOperation
	loading            bool
	searching          bool
	approving          bool
	details            bool
	selectingProvider  bool
	possibleSubmission bool
	technical          bool
}

func newManagementWorkspace() managementWorkspace {
	return managementWorkspace{
		source:            v1.PackageCatalogueSource_PACKAGE_CATALOGUE_SOURCE_HOMEBREW_FORMULA,
		selectingProvider: true,
		catalogueTable: ui.NewTable(
			ui.Column{Title: "Name"},
			ui.Column{Title: "Native version", Width: catalogueVersionWidth},
		),
		updatesTable: ui.NewTable(
			ui.Column{Title: "Native target"},
			ui.Column{Title: "Installed → candidate", Width: updateTransitionWidth},
			ui.Column{Title: "Eligibility", Width: updateEligibilityWidth},
		),
		jobsTable: ui.NewTable(
			ui.Column{Title: "Target"},
			ui.Column{Title: "Phase", Width: jobPhaseWidth},
			ui.Column{Title: "Submission", Width: jobSubmissionWidth},
		),
		providerTable: ui.NewTable(
			ui.Column{Title: "Native scope"},
			ui.Column{Title: "Queries", Width: managementPolicyWidth},
			ui.Column{Title: "Formula apply", Width: managementPolicyWidth},
		),
	}
}

func (workspace *managementWorkspace) stopRequest() {
	if workspace.cancel != nil {
		workspace.cancel()
		workspace.cancel = nil
	}
	workspace.epoch++
	workspace.request = nil
	workspace.loading = false
}

func (workspace *managementWorkspace) stopPoll() {
	if workspace.pollCancel != nil {
		workspace.pollCancel()
		workspace.pollCancel = nil
	}
	workspace.pollEpoch++
}

func (workspace *managementWorkspace) stop() {
	workspace.stopRequest()
	workspace.stopPoll()
	workspace.proposal = nil
	workspace.searching, workspace.approving, workspace.details, workspace.technical = false, false, false, false
	workspace.approval, workspace.draft = "", ""
	workspace.detailOffset, workspace.reviewSeen = 0, 0
}

func (model *Model) bindManagement(previousEpoch uint64) {
	previous := &model.management
	workspace := newManagementWorkspace()
	if previousEpoch == model.sessionEpoch {
		workspace.recovery, workspace.recoveryOwner = previous.recovery, previous.recoveryOwner
		workspace.possibleSubmission = previous.possibleSubmission
	}
	workspace.api, _ = model.sdk.(managementClient)
	model.management = workspace
}

func managementHelp() []pane.HelpBinding {
	return []pane.HelpBinding{
		{Keys: "f / c", Action: "Available: formula / cask cache; no refresh", Group: helpGroupManagement},
		{Keys: "n / b", Action: "Next cached page / first cached page", Group: helpGroupManagement},
		{
			Keys:   "Enter / d",
			Action: "Selected facts / technical evidence; Esc returns one level",
			Group:  helpGroupManagement,
		},
		{Keys: "p", Action: "Updates: select exact native provider", Group: helpGroupManagement},
		{Keys: "r", Action: "Available: explicit HTTPS refresh; Updates: native query", Group: helpGroupManagement},
		{Keys: "u", Action: "Updates: review exact eligible formula effect envelope", Group: helpGroupManagement},
		{Keys: "a", Action: "Review: type required phrase after reading every line", Group: helpGroupManagement},
		{Keys: "l", Action: "Jobs: read-only lookup after possible submission", Group: helpGroupManagement},
	}
}

func (model *Model) updateSubtabKey(key string) (bool, tea.Cmd) {
	switch key {
	case "tab", "]":
		return true, model.selectSubtab((model.subtab + 1) % subtabCount)
	case "shift+tab", "[":
		return true, model.selectSubtab((model.subtab + subtabCount - 1) % subtabCount)
	case "m":
		return true, model.selectSubtab(subtabAvailable)
	case "v":
		if model.subtab == subtabProviders || model.providerView {
			return true, model.selectSubtab(subtabInstalled)
		}
		return true, model.selectSubtab(subtabProviders)
	default:
		return false, nil
	}
}

func (model *Model) selectSubtab(tab packageSubtab) tea.Cmd {
	if tab >= subtabCount || tab == model.subtab {
		return nil
	}
	if model.cancel != nil {
		model.cancel()
		model.cancel = nil
	}
	model.loading = false
	model.resetInspection()
	model.providers.stop()
	model.management.stop()
	// Keep only the active bounded page, never a frontend catalogue cache.
	model.management.cataloguePage = nil
	model.management.updatesPage = nil
	model.management.jobsPage = nil
	model.viewEpoch++
	model.subtab, model.providerView = tab, tab == subtabProviders
	model.details, model.diagnostics, model.searching = false, false, false
	model.detailOffset = 0
	model.resizeTable()
	switch tab {
	case subtabInstalled:
		return nil
	case subtabProviders:
		return model.refreshProviders()
	case subtabAvailable, subtabUpdates, subtabJobs:
		return model.enterManagement()
	case subtabCount:
		return nil
	}
	return nil
}

func (model *Model) enterManagement() tea.Cmd {
	workspace := &model.management
	if workspace.api == nil {
		workspace.err = "Package management unavailable from this broker SDK connection"
		return nil
	}
	if workspace.discovery == nil {
		return model.discoverManagement()
	}
	switch model.subtab {
	case subtabAvailable:
		return model.searchCatalogue("")
	case subtabUpdates:
		if workspace.providerID != "" && workspace.updatesSnapshot != nil {
			workspace.selectingProvider = false
			return model.pageUpdates("")
		}
		workspace.selectingProvider = true
	case subtabJobs:
		return model.listManagementJobs("")
	case subtabInstalled, subtabProviders, subtabCount:
	}
	return nil
}

func (model *Model) discoverManagement() tea.Cmd {
	api := model.management.api
	request := &v1.PackageManagementDiscoverRequest{}
	return model.managementCommand(managementDiscover, request, func(ctx context.Context) (proto.Message, error) {
		return api.DiscoverPackageManagement(ctx)
	})
}

func (model *Model) managementCommand(
	operation managementOperation,
	request proto.Message,
	run func(context.Context) (proto.Message, error),
) tea.Cmd {
	workspace := &model.management
	if !model.active || workspace.api == nil || model.ctx == nil || !model.subtab.managed() {
		return nil
	}
	if workspace.loading && workspace.operation == operation && proto.Equal(workspace.request, request) {
		return nil
	}
	workspace.stopRequest()
	workspace.stopPoll()
	workspace.operation, workspace.request = operation, request
	workspace.loading, workspace.err = true, ""
	ctx, cancel := context.WithTimeout(model.ctx, managementTimeout)
	workspace.cancel = cancel
	sessionEpoch, epoch, requestEpoch, tab := model.sessionEpoch, model.viewEpoch, workspace.epoch, model.subtab
	return func() tea.Msg {
		defer cancel()
		result, err := run(ctx)
		return managementMsg{
			result: result, err: err, sessionEpoch: sessionEpoch, viewEpoch: epoch,
			requestEpoch: requestEpoch, tab: tab, operation: operation,
		}
	}
}

func (model *Model) updateManagementMessage(message tea.Msg) (bool, tea.Cmd) {
	switch result := message.(type) {
	case managementMsg:
		return true, model.acceptManagement(&result)
	case managementPollMsg:
		return true, model.acceptManagementPoll(&result)
	default:
		return false, nil
	}
}

func (model *Model) acceptManagement(message *managementMsg) tea.Cmd {
	workspace := &model.management
	if !model.active || !model.subtab.managed() || message.tab != model.subtab ||
		message.sessionEpoch != model.sessionEpoch || message.viewEpoch != model.viewEpoch || message.requestEpoch != workspace.epoch {
		return nil
	}
	workspace.loading = false
	workspace.request = nil
	if workspace.cancel != nil {
		workspace.cancel()
		workspace.cancel = nil
	}
	if message.operation == managementSubmit {
		return model.acceptManagementSubmission(message)
	}
	if message.err != nil {
		workspace.err = boundedSafe(message.err.Error(), maxMetadataBytes)
		return nil
	}
	if message.result == nil || !message.result.ProtoReflect().IsValid() {
		workspace.err = "Package management returned no typed evidence"
		return nil
	}
	if !workspace.fits(message.result) {
		workspace.err = "Management response exceeds retained UI budget (512 rows / 1 MiB)"
		return nil
	}
	return model.applyManagementResult(message)
}

func (workspace *managementWorkspace) fits(message proto.Message) bool {
	rows, bytes := 0, proto.Size(message)
	_, catalogueReplacement := message.(*v1.PackageCataloguePage)
	_, updatesReplacement := message.(*v1.PackageUpdatesPage)
	_, jobsReplacement := message.(*v1.PackageJobsPage)
	_, discoveryReplacement := message.(*v1.PackageManagementDiscoverResult)
	_, proposalReplacement := message.(*v1.PackageUpgradeProposal)
	switch result := message.(type) {
	case *v1.PackageCataloguePage:
		rows += len(result.GetEntries())
	case *v1.PackageUpdatesPage:
		rows += len(result.GetEntries())
	case *v1.PackageJobsPage:
		rows += len(result.GetJobs())
	case *v1.PackageManagementDiscoverResult:
		rows += len(result.GetProviders())
	}
	if !catalogueReplacement && workspace.cataloguePage != nil {
		bytes += proto.Size(workspace.cataloguePage)
		rows += len(workspace.cataloguePage.GetEntries())
	}
	if !updatesReplacement && workspace.updatesPage != nil {
		bytes += proto.Size(workspace.updatesPage)
		rows += len(workspace.updatesPage.GetEntries())
	}
	if !jobsReplacement && workspace.jobsPage != nil {
		bytes += proto.Size(workspace.jobsPage)
		rows += len(workspace.jobsPage.GetJobs())
	}
	if !discoveryReplacement && workspace.discovery != nil {
		bytes += proto.Size(workspace.discovery)
		rows += len(workspace.discovery.GetProviders())
	}
	if !proposalReplacement && workspace.proposal != nil {
		bytes += proto.Size(workspace.proposal)
	}
	return rows <= managementMaxRows && bytes <= managementMaxBytes
}

func (model *Model) refreshManagement() tea.Cmd {
	workspace := &model.management
	if workspace.loading {
		return nil
	}
	if model.management.discovery == nil {
		return model.enterManagement()
	}
	if model.management.proposal != nil {
		return nil
	}
	if (model.subtab == subtabUpdates || model.subtab == subtabJobs) &&
		(workspace.discovery.GetOwner() == nil || len(workspace.discovery.GetProviders()) == 0) {
		// Explicit rediscovery may recover an operator-started owner, never query native state.
		// The original ambiguous key and its owner binding remain unchanged.
		workspace.updatesSnapshot, workspace.updatesPage = nil, nil
		workspace.providerID, workspace.selectingProvider = "", true
		return model.discoverManagement()
	}
	switch model.subtab {
	case subtabAvailable:
		return model.refreshCatalogue()
	case subtabUpdates:
		return model.refreshUpdates()
	case subtabJobs:
		return model.listManagementJobs("")
	case subtabInstalled, subtabProviders, subtabCount:
		return nil
	}
	return nil
}

func (model *Model) updateManagement(message tea.Msg) tea.Cmd {
	workspace := &model.management
	if workspace.searching {
		return model.updateManagementSearch(message)
	}
	if workspace.approving {
		return model.updateManagementApproval(message)
	}
	key, isKey := message.(tea.KeyPressMsg)
	if workspace.proposal != nil {
		if isKey {
			return model.updateUpgradeReview(key.String())
		}
		return nil
	}
	if isKey && workspace.details {
		model.updateManagementDetailKey(key.String())
		return nil
	}
	if isKey {
		return model.updateManagementBrowseKey(key)
	}
	return model.updateManagementTable(message)
}

func (model *Model) updateManagementDetailKey(key string) {
	workspace := &model.management
	switch key {
	case "d":
		workspace.technical = !workspace.technical
		workspace.detailOffset = 0
	case keyEnter, keyEscape:
		if workspace.technical {
			workspace.technical, workspace.detailOffset = false, 0
		} else {
			workspace.details, workspace.detailOffset = false, 0
		}
	default:
		model.scrollManagementDetail(key, len(model.managementDetailLines()))
	}
}

func (model *Model) updateManagementBrowseKey(key tea.KeyPressMsg) tea.Cmd {
	switch key.String() {
	case "d":
		model.management.technical, model.management.details = true, true
		model.management.detailOffset = 0
		return nil
	case "r":
		return model.refreshManagement()
	case "/":
		if model.subtab == subtabAvailable || (model.subtab == subtabUpdates && !model.management.selectingProvider) {
			model.management.searching, model.management.draft = true, model.managementQuery()
		}
		return nil
	case "n":
		return model.nextManagementPage()
	case "b":
		return model.firstManagementPage()
	case keyEnter:
		return model.openManagementSelection()
	case keyEscape:
		return model.leaveManagementSelection()
	default:
		return model.updateManagementTabKey(key)
	}
}

func (model *Model) openManagementSelection() tea.Cmd {
	if model.subtab == subtabUpdates && model.management.selectingProvider {
		return model.chooseManagedProvider()
	}
	model.management.details, model.management.technical, model.management.detailOffset = true, false, 0
	return nil
}

func (model *Model) leaveManagementSelection() tea.Cmd {
	workspace := &model.management
	if model.managementQuery() != "" {
		model.setManagementQuery("")
		return model.firstManagementPage()
	}
	if model.subtab == subtabUpdates && !workspace.selectingProvider {
		workspace.selectingProvider = true
		workspace.stopRequest()
	}
	return nil
}

func (model *Model) updateManagementTabKey(key tea.KeyPressMsg) tea.Cmd {
	switch model.subtab {
	case subtabAvailable:
		switch key.String() {
		case "f":
			return model.selectCatalogueSource(v1.PackageCatalogueSource_PACKAGE_CATALOGUE_SOURCE_HOMEBREW_FORMULA)
		case "c":
			return model.selectCatalogueSource(v1.PackageCatalogueSource_PACKAGE_CATALOGUE_SOURCE_HOMEBREW_CASK)
		}
	case subtabUpdates:
		switch key.String() {
		case "p":
			model.management.stop()
			model.management.selectingProvider = true
			model.management.updatesPage = nil
			return nil
		case "u":
			return model.proposeSelectedUpgrade()
		}
	case subtabJobs:
		if key.String() == "l" {
			return model.lookupPossibleSubmission()
		}
	case subtabInstalled, subtabProviders, subtabCount:
	}
	return model.updateManagementTable(key)
}

func (model *Model) updateManagementTable(message tea.Msg) tea.Cmd {
	workspace := &model.management
	switch model.subtab {
	case subtabAvailable:
		workspace.catalogueTable.Update(message, catalogueRows(workspace.cataloguePage.GetEntries()))
	case subtabUpdates:
		if workspace.selectingProvider {
			workspace.providerTable.Update(message, managedProviderRows(workspace.discovery.GetProviders()))
		} else {
			workspace.updatesTable.Update(message, updateRows(workspace.updatesPage.GetEntries()))
		}
	case subtabJobs:
		if workspace.jobsTable.Update(message, jobRows(workspace.jobsPage.GetJobs())) {
			workspace.stopRequest()
			workspace.detailOffset = 0
			return model.pollSelectedJob()
		}
	case subtabInstalled, subtabProviders, subtabCount:
	}
	return nil
}

func (model *Model) managementQuery() string {
	switch model.subtab {
	case subtabAvailable:
		return model.management.catalogueQuery
	case subtabUpdates:
		return model.management.updatesQuery
	case subtabInstalled, subtabJobs, subtabProviders, subtabCount:
		return ""
	}
	return ""
}

func (model *Model) setManagementQuery(query string) {
	switch model.subtab {
	case subtabAvailable:
		model.management.catalogueQuery = query
	case subtabUpdates:
		model.management.updatesQuery = query
	case subtabInstalled, subtabJobs, subtabProviders, subtabCount:
	}
}

func (model *Model) updateManagementSearch(message tea.Msg) tea.Cmd {
	workspace := &model.management
	switch event := message.(type) {
	case tea.KeyPressMsg:
		switch event.String() {
		case keyEscape:
			workspace.searching, workspace.draft = false, ""
			return nil
		case keyEnter:
			if len(strings.Fields(workspace.draft)) > maxQueryTerms {
				workspace.err = "Search permits at most eight literal terms"
				return nil
			}
			model.setManagementQuery(workspace.draft)
			workspace.searching = false
			return model.firstManagementPage()
		case keyControlU:
			workspace.draft = ""
		case keyBackspace:
			workspace.draft = trimLastRune(workspace.draft)
		default:
			workspace.draft = appendManagementText(workspace.draft, event.Key().Text, maxQueryBytes)
		}
	case tea.PasteMsg:
		workspace.draft = appendManagementText(workspace.draft, event.Content, maxQueryBytes)
	}
	return nil
}

func (model *Model) firstManagementPage() tea.Cmd {
	model.management.details, model.management.technical, model.management.detailOffset = false, false, 0
	switch model.subtab {
	case subtabAvailable:
		model.management.cataloguePage = nil
		return model.searchCatalogue("")
	case subtabUpdates:
		model.management.updatesPage = nil
		return model.pageUpdates("")
	case subtabJobs:
		model.management.jobsPage = nil
		return model.listManagementJobs("")
	case subtabInstalled, subtabProviders, subtabCount:
	}
	return nil
}

func (model *Model) nextManagementPage() tea.Cmd {
	workspace := &model.management
	switch model.subtab {
	case subtabAvailable:
		if cursor := workspace.cataloguePage.GetNextCursor(); cursor != "" {
			return model.searchCatalogue(cursor)
		}
	case subtabUpdates:
		if !workspace.selectingProvider {
			if cursor := workspace.updatesPage.GetNextCursor(); cursor != "" {
				return model.pageUpdates(cursor)
			}
		}
	case subtabJobs:
		if cursor := workspace.jobsPage.GetNextCursor(); cursor != "" {
			return model.listManagementJobs(cursor)
		}
	case subtabInstalled, subtabProviders, subtabCount:
	}
	return nil
}

func (model *Model) subtabLine() string {
	labels := [...]string{"Installed", "Available", "Updates", "Jobs", "Providers"}
	parts := make([]string, 0, len(labels))
	for index, label := range labels {
		if packageSubtab(index) == model.subtab {
			parts = append(parts, model.theme.Selected.Render(" "+label+" "))
		} else {
			parts = append(parts, model.theme.Dim.Render(label))
		}
	}
	return ui.Clip(strings.Join(parts, " · ")+"  Tab ⇥", model.width)
}

func managementTime(value int64) string {
	if value <= 0 {
		return valueNotObserved
	}
	return time.Unix(0, value).UTC().Format(time.RFC3339)
}

func sameOwner(first, second *v1.PackageOwnerIdentity) bool {
	return first != nil && second != nil && first.GetOwnerId() != "" && first.GetStoreEpoch() != "" &&
		first.GetOwnerId() == second.GetOwnerId() && first.GetStoreEpoch() == second.GetStoreEpoch()
}

func policyAllowed(policy *v1.PackagePolicy) bool {
	return policy.GetStatus() == v1.PackagePolicyStatus_PACKAGE_POLICY_STATUS_ALLOWED
}

func policyText(policy *v1.PackagePolicy) string {
	if policy == nil {
		return "unavailable: no policy evidence"
	}
	return strings.TrimPrefix(policy.GetStatus().String(), "PACKAGE_POLICY_STATUS_") + ": " + policy.GetReason()
}

func nativeKind(kind v1.PackageNativeKind) string {
	switch kind {
	case v1.PackageNativeKind_PACKAGE_NATIVE_KIND_FORMULA:
		return "formula"
	case v1.PackageNativeKind_PACKAGE_NATIVE_KIND_CASK:
		return "cask"
	case v1.PackageNativeKind_PACKAGE_NATIVE_KIND_UNSPECIFIED:
		return "unknown"
	}
	return "unknown"
}

func optionalBool(value, present bool) string {
	if !present {
		return valueNotObserved
	}
	if value {
		return "yes"
	}
	return "no"
}

func updateRefKey(ref *v1.PackageUpdateRef) string {
	if ref == nil {
		return ""
	}
	return fmt.Sprintf(
		"%s\x00%s\x00%d\x00%s",
		ref.GetProviderInstanceId(),
		ref.GetSnapshotId(),
		ref.GetNativeKind(),
		ref.GetCanonicalName(),
	)
}

func sameUpdateRef(first, second *v1.PackageUpdateRef) bool {
	return first != nil && second != nil && updateRefKey(first) == updateRefKey(second)
}

var _ managementClient = (*client.Client)(nil)
