package app

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/omniviewdev/systems-broker/pkg/filesystem"
	"github.com/omniviewdev/systems-broker/pkg/packagecontrol"

	"github.com/omniviewdev/systems-console/internal/config"
)

func TestLoginNameDropsTheWindowsDomain(t *testing.T) {
	t.Parallel()
	for account, want := range map[string]string{
		`RUNNER-PC\runneradmin`: "runneradmin",
		`CORP\alice`:            "alice",
		"alice":                 "alice",
	} {
		if got := loginName(account); got != want {
			t.Errorf("loginName(%q) = %q, want %q", account, got, want)
		}
	}
}

func TestNewFormResetsFilesystemObservationConsent(t *testing.T) {
	t.Parallel()
	model := testRoot(t)
	model.openForm()
	if model.form[fieldRead].Value() != "no" || model.form[fieldObserve].Value() != "no" {
		t.Fatal("new form inferred filesystem consent")
	}
	model.form[fieldObserve].SetValue("yes")
	model.formKey(tea.KeyPressMsg{Code: tea.KeyEscape})
	model.openForm()
	if model.form[fieldObserve].Value() != "no" {
		t.Fatal("new form retained abandoned observation consent")
	}
	model.form[fieldName].SetValue("Local fixture")
	model.form[fieldConnection].SetValue("local")
	server, err := model.formServer()
	if err != nil {
		t.Fatal(err)
	}
	if len(server.FilesystemRoots) != 0 {
		t.Fatal("rootless form inferred local filesystem authority")
	}
}

func TestFormFilesystemConsentIsIndependent(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		read    bool
		observe bool
	}{
		{name: "metadata only"},
		{name: "content only", read: true},
		{name: "observation only", observe: true},
		{name: "content and observation", read: true, observe: true},
	}
	for _, connection := range []string{"local", "ssh"} {
		for _, test := range cases {
			t.Run(connection+"/"+test.name, func(t *testing.T) {
				t.Parallel()
				checkFormFilesystemConsent(t, connection, test.read, test.observe)
			})
		}
	}
}

func checkFormFilesystemConsent(t *testing.T, connection string, content, observe bool) {
	t.Helper()
	model := testRoot(t)
	model.openForm()
	model.form[fieldName].SetValue("Explicit consent fixture")
	model.form[fieldConnection].SetValue(connection)
	model.form[fieldHost].SetValue("fixture.invalid")
	root := privateTempDir(t)
	model.form[fieldRoot].SetValue(root)
	if content {
		model.form[fieldRead].SetValue("yes")
	}
	if observe {
		model.form[fieldObserve].SetValue("yes")
	}
	server, err := model.formServer()
	if err != nil {
		t.Fatal(err)
	}
	if len(server.FilesystemRoots) != 1 {
		t.Fatal("form changed the explicit root set")
	}
	want := filesystem.RootGrant{ID: "browse", Path: root, ReadContent: content, ObserveMetadata: observe}
	if got := server.FilesystemRoots[0]; got != want {
		t.Fatalf("form inferred or lost consent: got %+v, want %+v", got, want)
	}
	if len(model.settings.Servers) != 0 {
		t.Fatal("form projection mutated saved settings")
	}
}

func TestFormObservationRequiresExactConsentAndRoot(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		value string
		want  string
		root  bool
	}{
		{name: "missing root", value: "yes", want: "requires an explicit native root"},
		{name: "empty", root: true, want: "must be yes or no"},
		{name: "boolean spelling", value: "true", root: true, want: "must be yes or no"},
		{name: "uppercase", value: "YES", root: true, want: "must be yes or no"},
		{name: "padded consent", value: "yes ", root: true, want: "must be yes or no"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			model := testRoot(t)
			model.openForm()
			model.form[fieldName].SetValue("Local fixture")
			model.form[fieldConnection].SetValue("local")
			model.form[fieldObserve].SetValue(test.value)
			if test.root {
				model.form[fieldRoot].SetValue(privateTempDir(t))
			}
			if _, err := model.formServer(); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("form accepted absent or ambiguous observation consent: %v", err)
			}
		})
	}
}

func TestFormObservationConsentIsKeyboardReachableAndVisible(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{60, 18}, {80, 24}, {120, 40}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			t.Parallel()
			model := testRoot(t)
			model.resize(size[0], size[1])
			model.openForm()
			for range fieldObserve {
				model.formKey(tea.KeyPressMsg{Code: tea.KeyTab})
			}
			if model.field != fieldObserve || !model.form[fieldObserve].Focused() {
				t.Fatal("Tab did not reach root observation consent")
			}
			if !strings.Contains(model.formView(), "Allow metadata observation: yes or no") {
				t.Fatal("focused form hid or clipped observation consent")
			}
		})
	}
}

func TestNewFormResetsPackageAuthority(t *testing.T) {
	t.Parallel()
	model := testRoot(t)
	model.openForm()
	for _, field := range []int{fieldPackageQueries, fieldPackageUpgrades, fieldPackageCatalogue} {
		if model.form[field].Value() != "no" {
			t.Fatal("new form inferred package authority")
		}
		model.form[field].SetValue("yes")
	}
	model.form[fieldPackageOwner].SetValue("/private/abandoned-owner.sock")
	model.formKey(tea.KeyPressMsg{Code: tea.KeyEscape})
	model.openForm()
	if model.form[fieldPackageOwner].Value() != "" {
		t.Fatal("new form retained an abandoned owner endpoint")
	}
	for _, field := range []int{fieldPackageQueries, fieldPackageUpgrades, fieldPackageCatalogue} {
		if model.form[field].Value() != "no" {
			t.Fatal("new form retained abandoned package authority")
		}
	}
	model.form[fieldName].SetValue("Local fixture")
	model.form[fieldConnection].SetValue("local")
	server, err := model.formServer()
	if err != nil {
		t.Fatal(err)
	}
	if server.PackageManagement != (packagecontrol.Policy{}) {
		t.Fatal("local form inferred package authority")
	}
}

func TestFormPackageAuthorityRequiresExactIndependentRoles(t *testing.T) {
	t.Parallel()
	for _, connection := range []string{"local", "ssh"} {
		for flags := range 16 {
			t.Run(fmt.Sprintf("%s/%04b", connection, flags), func(t *testing.T) {
				t.Parallel()
				checkFormPackageAuthority(t, connection, flags)
			})
		}
	}
}

func checkFormPackageAuthority(t *testing.T, connection string, flags int) {
	t.Helper()
	model := testRoot(t)
	saved := packagecontrol.Policy{OwnerSocket: "/private/saved-owner.sock", AllowQueries: true}
	model.settings.Servers = []config.Server{{ID: "saved", Name: "Saved", Local: true, PackageManagement: saved}}
	model.openForm()
	model.form[fieldName].SetValue("Explicit package authority")
	model.form[fieldConnection].SetValue(connection)
	model.form[fieldHost].SetValue("fixture.invalid")
	policy := packagecontrol.Policy{
		AllowCatalogue: flags&1 != 0, AllowQueries: flags&2 != 0, AllowUpgrades: flags&4 != 0,
	}
	if flags&8 != 0 {
		policy.OwnerSocket = "/private//operator-owner.sock"
	}
	setFormPackagePolicy(model, policy)
	server, err := model.formServer()
	invalid := policy.AllowQueries && policy.OwnerSocket == "" ||
		policy.AllowUpgrades && (!policy.AllowQueries || policy.OwnerSocket == "")
	if invalid {
		if err == nil {
			t.Fatal("form accepted package roles without their required owner/query grants")
		}
	} else {
		if err != nil {
			t.Fatal(err)
		}
		if server.PackageManagement != policy {
			t.Fatal("form inferred, normalized, or lost explicit package authority")
		}
	}
	if len(model.settings.Servers) != 1 || model.settings.Servers[0].PackageManagement != saved {
		t.Fatal("form projection changed existing saved package authority")
	}
}

func setFormPackagePolicy(model *Model, policy packagecontrol.Policy) {
	model.form[fieldPackageOwner].SetValue(policy.OwnerSocket)
	if policy.AllowQueries {
		model.form[fieldPackageQueries].SetValue("yes")
	}
	if policy.AllowUpgrades {
		model.form[fieldPackageUpgrades].SetValue("yes")
	}
	if policy.AllowCatalogue {
		model.form[fieldPackageCatalogue].SetValue("yes")
	}
}

func TestFormRejectsAmbiguousPackageConsentAndOwnerPaths(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		value string
		field int
	}{
		{name: "empty queries", field: fieldPackageQueries},
		{name: "boolean queries", field: fieldPackageQueries, value: "true"},
		{name: "uppercase queries", field: fieldPackageQueries, value: "YES"},
		{name: "padded queries", field: fieldPackageQueries, value: "yes "},
		{name: "empty upgrades", field: fieldPackageUpgrades},
		{name: "uppercase upgrades", field: fieldPackageUpgrades, value: "YES"},
		{name: "empty catalogue", field: fieldPackageCatalogue},
		{name: "padded catalogue", field: fieldPackageCatalogue, value: "yes "},
		{name: "relative owner", field: fieldPackageOwner, value: "owner.sock"},
		{name: "Windows owner", field: fieldPackageOwner, value: `C:\private\owner.sock`},
		{name: "overlong owner", field: fieldPackageOwner, value: "/" + strings.Repeat("x", 103)},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			model := testRoot(t)
			model.openForm()
			model.form[fieldName].SetValue("Package fixture")
			model.form[fieldConnection].SetValue("local")
			setFormPackagePolicy(model, packagecontrol.Policy{
				OwnerSocket: "/private/owner.sock", AllowQueries: true, AllowUpgrades: true, AllowCatalogue: true,
			})
			model.form[test.field].SetValue(test.value)
			if _, err := model.formServer(); err == nil {
				t.Fatal("form accepted ambiguous package consent or invalid owner endpoint")
			}
			if len(model.settings.Servers) != 0 {
				t.Fatal("invalid form projection mutated saved profiles")
			}
		})
	}
}

func TestFormPackageRolesAreKeyboardReachableAndDisclosed(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{60, 18}, {80, 24}, {120, 40}} {
		for _, field := range []int{fieldPackageOwner, fieldPackageQueries, fieldPackageUpgrades, fieldPackageCatalogue} {
			t.Run(fmt.Sprintf("%dx%d/%d", size[0], size[1], field), func(t *testing.T) {
				t.Parallel()
				checkFormPackageRoleDisclosure(t, size, field)
			})
		}
	}
}

func checkFormPackageRoleDisclosure(t *testing.T, size [2]int, field int) {
	t.Helper()
	model := testRoot(t)
	model.resize(size[0], size[1])
	model.openForm()
	for range field {
		model.formKey(tea.KeyPressMsg{Code: tea.KeyTab})
	}
	if model.field != field || !model.form[field].Focused() {
		t.Fatal("Tab did not reach package authority field")
	}
	view := model.formView()
	for _, text := range []string{
		formLabel(field), "Owner never auto-starts", "socket reads receipts only",
		"Queries run code", "owner owns upgrade writes", "dependency/script effects", "not a frozen plan",
	} {
		if !strings.Contains(view, text) {
			t.Fatalf("form hid package authority or effect warning: %s", text)
		}
	}
}
