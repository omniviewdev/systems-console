package packages

import (
	"context"
	"fmt"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"google.golang.org/protobuf/proto"
)

func validCatalogueSource(source v1.PackageCatalogueSource) bool {
	return source == v1.PackageCatalogueSource_PACKAGE_CATALOGUE_SOURCE_HOMEBREW_FORMULA ||
		source == v1.PackageCatalogueSource_PACKAGE_CATALOGUE_SOURCE_HOMEBREW_CASK
}

func (model *Model) selectCatalogueSource(source v1.PackageCatalogueSource) tea.Cmd {
	workspace := &model.management
	if !validCatalogueSource(source) || workspace.source == source {
		return nil
	}
	workspace.stop()
	workspace.source, workspace.catalogueQuery = source, ""
	workspace.cataloguePage = nil
	return model.searchCatalogue("")
}

func (model *Model) refreshCatalogue() tea.Cmd {
	workspace := &model.management
	if !policyAllowed(workspace.discovery.GetPublicCataloguePolicy()) {
		workspace.err = "Public catalogue refresh disabled: " + policyText(
			workspace.discovery.GetPublicCataloguePolicy(),
		)
		return nil
	}
	workspace.cataloguePage = nil
	api, source := workspace.api, workspace.source
	request := &v1.PackageCatalogueRefreshRequest{Source: source}
	return model.managementCommand(
		managementCatalogueRefresh,
		request,
		func(ctx context.Context) (proto.Message, error) {
			return api.RefreshPackageCatalogue(ctx, source)
		},
	)
}

// Search and page calls only read Broker-owned snapshots. Only r may refresh HTTPS data.
func (model *Model) searchCatalogue(cursor string) tea.Cmd {
	workspace := &model.management
	api, source, query := workspace.api, workspace.source, workspace.catalogueQuery
	if api == nil {
		return nil
	}
	if cursor == "" {
		request := &v1.PackageCatalogueSearchRequest{Source: source, Query: query, PageSize: managementPageSize}
		return model.managementCommand(
			managementCataloguePage,
			request,
			func(ctx context.Context) (proto.Message, error) {
				return api.SearchPackageCatalogue(ctx, request)
			},
		)
	}
	snapshot := workspace.cataloguePage.GetSnapshot()
	if snapshot.GetSnapshotId() == "" {
		workspace.err = "No current catalogue snapshot; r explicitly refreshes the selected official source"
		return nil
	}
	request := &v1.PackageCataloguePageRequest{
		Source:     source,
		SnapshotId: snapshot.GetSnapshotId(),
		Query:      query,
		Cursor:     cursor,
		PageSize:   managementPageSize,
	}
	return model.managementCommand(managementCataloguePage, request, func(ctx context.Context) (proto.Message, error) {
		return api.PagePackageCatalogue(ctx, request)
	})
}

type catalogueRows []*v1.PackageCatalogueEntry

func (rows catalogueRows) Len() int { return len(rows) }
func (rows catalogueRows) Key(index int) string {
	ref := rows[index].GetRef()
	return fmt.Sprintf(
		"%d\x00%s\x00%d\x00%s",
		ref.GetSource(),
		ref.GetSnapshotId(),
		ref.GetNativeKind(),
		ref.GetCanonicalName(),
	)
}

func (rows catalogueRows) Cells(index int, cells []string) {
	entry := rows[index]
	cells[0], cells[1] = entry.GetRef().GetCanonicalName(), entry.GetNativeVersion()
}

func (model *Model) selectedCatalogue() *v1.PackageCatalogueEntry {
	entries := model.management.cataloguePage.GetEntries()
	if len(entries) == 0 {
		return nil
	}
	return entries[min(model.management.catalogueTable.Index(), len(entries)-1)]
}
