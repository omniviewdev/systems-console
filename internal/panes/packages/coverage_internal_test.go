package packages

import (
	"context"
	"testing"

	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/pane"
)

type providerFixture struct{ batch *v1.Batch }

func (fixture providerFixture) PackageProviders(context.Context) (*v1.Batch, error) {
	return fixture.batch, nil
}

// TestMappedPackageRecordsAreAcceptedByThePane ties pane.RecordViews to the real page validators.
func TestMappedPackageRecordsAreAcceptedByThePane(t *testing.T) {
	t.Parallel()
	for name, view := range pane.RecordViews() {
		if view.Pane != pane.Packages {
			continue
		}
		switch name {
		case "installed_package":
			batch := &v1.Batch{Records: []*v1.Record{{Id: "i", Value: &v1.Record_InstalledPackage{
				InstalledPackage: &v1.InstalledPackage{Provider: "dpkg", Scope: "system", NativeId: "n", Name: "pkg"},
			}}}}
			if err := validatePage(batch); err != nil {
				t.Errorf("Record.%s is mapped to Packages but its page is rejected: %v", name, err)
			}
		case "package_provider":
			batch := &v1.Batch{Records: []*v1.Record{{Id: "p", Value: &v1.Record_PackageProvider{
				PackageProvider: &v1.PackageProvider{ProviderInstanceId: "p"},
			}}}}
			snapshot, err := readProviderSnapshot(t.Context(), providerFixture{batch})
			if err != nil || snapshot.Len() != 1 {
				t.Errorf("Record.%s is mapped to Packages but is not read: %v", name, err)
			}
		default:
			t.Errorf("Record.%s is mapped to Packages but this test has no handler for it", name)
		}
	}
}
