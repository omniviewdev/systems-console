package packages

import (
	"strings"
	"testing"

	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/ui"
)

func TestManagementCatalogueFlagsPreserveUnknownFalseAndTrue(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		value *bool
		name  string
		want  string
	}{
		{name: "unknown", want: valueNotObserved},
		{name: "observed false", value: new(false), want: "no"},
		{name: "observed true", value: new(true), want: "yes"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			model, api := managementTestModel(t)
			entry := api.catalogue.GetEntries()[0]
			entry.Deprecated, entry.Disabled, entry.AutoUpdates = test.value, test.value, test.value
			entry.Metadata = &v1.PackageCatalogueMetadata{
				KegOnly: test.value, BottleAvailable: test.value, HasCaveats: test.value,
			}
			runManagementTestCommand(t, model, model.selectSubtab(subtabAvailable))
			managementTestKey(t, model, packageKey('d'))
			assertManagementFlagDescriptions(t, model, test.want)
		})
	}
}

func assertManagementFlagDescriptions(t *testing.T, model *Model, want string) {
	t.Helper()
	lines := strings.Join(model.managementDetailLines(), "\n")
	for _, label := range []string{"Deprecated", "Disabled", "Auto updates", "Keg only", "Bottle", "Caveats"} {
		if !strings.Contains(lines, ui.Description(model.theme, label, want)) {
			t.Errorf("optional flag %s lost presence: wanted %s", label, want)
		}
	}
}
