package packages

import (
	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
)

func (model *Model) applyManagementResult(message *managementMsg) tea.Cmd {
	switch result := message.result.(type) {
	case *v1.PackageManagementDiscoverResult:
		return model.acceptManagementDiscovery(result)
	case *v1.PackageCatalogueSnapshot:
		return model.acceptCatalogueSnapshot(result)
	case *v1.PackageCataloguePage:
		model.acceptCataloguePage(result)
	case *v1.PackageUpdateSnapshot:
		return model.acceptUpdatesSnapshot(result)
	case *v1.PackageUpdatesPage:
		model.acceptUpdatesPage(result)
	case *v1.PackageUpgradeProposal:
		model.acceptUpgradeProposal(result)
	case *v1.PackageJobReceipt:
		return model.acceptManagementJob(result, message.operation == managementRecoverJob)
	case *v1.PackageJobsPage:
		return model.acceptManagementJobsPage(result)
	default:
		model.management.err = "Package management returned unexpected typed evidence"
	}
	return nil
}

func (model *Model) acceptManagementDiscovery(result *v1.PackageManagementDiscoverResult) tea.Cmd {
	workspace := &model.management
	workspace.discovery = result
	workspace.providerTable.Sync(managedProviderRows(result.GetProviders()))
	for _, snapshot := range result.GetCatalogues() {
		if validCatalogueSource(snapshot.GetSource()) {
			workspace.catalogueSnapshots[int(snapshot.GetSource())] = snapshot
		}
	}
	return model.enterManagement()
}

func (model *Model) acceptCatalogueSnapshot(result *v1.PackageCatalogueSnapshot) tea.Cmd {
	workspace := &model.management
	if result.GetSource() != workspace.source {
		return nil
	}
	workspace.catalogueSnapshots[int(workspace.source)] = result
	return model.searchCatalogue("")
}

func (model *Model) acceptCataloguePage(result *v1.PackageCataloguePage) {
	workspace := &model.management
	if result.GetSnapshot().GetSource() != workspace.source {
		return
	}
	workspace.cataloguePage = result
	workspace.catalogueSnapshots[int(workspace.source)] = result.GetSnapshot()
	workspace.catalogueTable.Sync(catalogueRows(result.GetEntries()))
}

func (model *Model) acceptUpdatesSnapshot(result *v1.PackageUpdateSnapshot) tea.Cmd {
	workspace := &model.management
	if result.GetIdentity().GetProviderInstanceId() != workspace.providerID {
		return nil
	}
	workspace.updatesSnapshot = result
	if !result.GetComplete() {
		return nil
	}
	return model.pageUpdates("")
}

func (model *Model) acceptUpdatesPage(result *v1.PackageUpdatesPage) {
	workspace := &model.management
	if result.GetSnapshot().GetIdentity().GetProviderInstanceId() != workspace.providerID {
		return
	}
	workspace.updatesPage, workspace.updatesSnapshot = result, result.GetSnapshot()
	workspace.updatesTable.Sync(updateRows(result.GetEntries()))
}

func (model *Model) acceptUpgradeProposal(result *v1.PackageUpgradeProposal) {
	workspace := &model.management
	if !sameUpdateRef(result.GetSelection(), model.selectedUpdate().GetRef()) {
		return
	}
	workspace.proposal = result
	workspace.details, workspace.approving, workspace.technical = false, false, false
	workspace.detailOffset, workspace.reviewSeen = 0, 0
}

func (model *Model) acceptManagementJobsPage(result *v1.PackageJobsPage) tea.Cmd {
	workspace := &model.management
	if !sameOwner(result.GetOwner(), workspace.discovery.GetOwner()) {
		return nil
	}
	workspace.jobsPage = result
	workspace.jobsTable.Sync(jobRows(result.GetJobs()))
	return model.pollSelectedJob()
}
