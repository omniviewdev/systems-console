package config_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/omniviewdev/systems-broker/pkg/packagecontrol"

	"github.com/omniviewdev/systems-console/internal/config"
)

func TestPackageManagementPolicyPersistsOnlyExplicitAuthority(t *testing.T) {
	t.Parallel()
	const owner = "/private//operator-owner.sock"
	cases := []struct {
		name   string
		policy packagecontrol.Policy
	}{
		{name: "zero"},
		{name: "catalogue", policy: packagecontrol.Policy{AllowCatalogue: true}},
		{name: "owner receipts", policy: packagecontrol.Policy{OwnerSocket: owner}},
		{name: "owner and catalogue", policy: packagecontrol.Policy{OwnerSocket: owner, AllowCatalogue: true}},
		{name: "queries", policy: packagecontrol.Policy{OwnerSocket: owner, AllowQueries: true}},
		{
			name:   "queries and catalogue",
			policy: packagecontrol.Policy{OwnerSocket: owner, AllowQueries: true, AllowCatalogue: true},
		},
		{
			name:   "upgrades",
			policy: packagecontrol.Policy{OwnerSocket: owner, AllowQueries: true, AllowUpgrades: true},
		},
		{
			name: "all",
			policy: packagecontrol.Policy{
				OwnerSocket: owner, AllowCatalogue: true, AllowQueries: true, AllowUpgrades: true,
			},
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			checkPackageManagementPolicyPersistence(t, test.policy)
		})
	}
}

func checkPackageManagementPolicyPersistence(t *testing.T, policy packagecontrol.Policy) {
	t.Helper()
	settings := profileSettings()
	settings.Servers[0].PackageManagement = policy
	path := filepath.Join(privateTempDir(t), "private", "config.json")
	if err := config.Save(path, &settings); err != nil {
		t.Fatal(err)
	}
	if settings.Servers[0].PackageManagement != policy {
		t.Fatal("save mutated caller package authority")
	}
	loaded, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Servers[0].PackageManagement != policy {
		t.Fatal("save/load inferred, normalized, or lost package authority")
	}
	if policy == (packagecontrol.Policy{}) {
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if bytes.Contains(data, []byte(`"package_management"`)) {
			t.Fatal("saving an existing profile added package settings")
		}
	}
}

func TestExistingProfilesDoNotGainPackageAuthority(t *testing.T) {
	t.Parallel()
	for _, local := range []bool{false, true} {
		t.Run(fmt.Sprintf("local=%t", local), func(t *testing.T) {
			t.Parallel()
			document := fmt.Sprintf(
				`{"version":1,"servers":[{"id":"target","name":"Target","local":%t,`+
					`"host":"fixture.invalid","port":22,"broker":"/operator/broker","process_control":true,`+
					`"filesystem_roots":[{"id":"home","path":"/operator/home","read_content":true}],`+
					`"service_grants":[{"manager":"systemd","scope":"system",`+
					`"units":["fixture.service"],"actions":["start"]}]}]}`,
				local,
			)
			settings, err := config.Load(configurationFixture(t, document))
			if err != nil {
				t.Fatal(err)
			}
			if settings.Servers[0].PackageManagement != (packagecontrol.Policy{}) {
				t.Fatal("existing profile authority or local/SSH selection implied package authority")
			}
		})
	}
}

func TestLoadRejectsMalformedPackagePolicyJSON(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		policy string
	}{
		{name: "null policy", policy: `null`},
		{name: "boolean policy", policy: `true`},
		{name: "array policy", policy: `[]`},
		{name: "string policy", policy: `"{}"`},
		{name: "null owner", policy: `{"owner_socket":null}`},
		{name: "null catalogue", policy: `{"allow_catalogue":null}`},
		{name: "null queries", policy: `{"allow_queries":null}`},
		{name: "null upgrades", policy: `{"allow_upgrades":null}`},
		{name: "boolean owner", policy: `{"owner_socket":false}`},
		{name: "string catalogue", policy: `{"allow_catalogue":"true"}`},
		{name: "number queries", policy: `{"allow_queries":1}`},
		{name: "array upgrades", policy: `{"allow_upgrades":[]}`},
		{name: "duplicate grant", policy: `{"allow_catalogue":true,"allow_catalogue":false}`},
		{name: "escaped duplicate grant", policy: `{"allow_catalogue":true,"allow_\u0063atalogue":false}`},
		{name: "case alias", policy: `{"Allow_Catalogue":true}`},
		{name: "unknown field", policy: `{"allow_install":true}`},
		{name: "mixed service authority", policy: `{"service_grants":[]}`},
		{name: "command path", policy: `{"executable":"/operator/brew"}`},
		{name: "launch envelope version", policy: `{"version":1}`},
		{name: "queries without owner", policy: `{"allow_queries":true}`},
		{name: "upgrades without queries", policy: `{"owner_socket":"/private/owner.sock","allow_upgrades":true}`},
		{name: "relative owner", policy: `{"owner_socket":"owner.sock"}`},
		{name: "Windows owner", policy: `{"owner_socket":"C:\\private\\owner.sock"}`},
		{name: "control in owner", policy: `{"owner_socket":"/private/owner\u0000.sock"}`},
		{name: "Unicode control in owner", policy: `{"owner_socket":"/private/owner\u0085.sock"}`},
		{name: "overlong owner", policy: `{"owner_socket":"/` + strings.Repeat("x", 103) + `"}`},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			document := `{"version":1,"servers":[{"id":"target","name":"Target",` +
				`"local":true,"package_management":` + test.policy + `}]}`
			if _, err := config.Load(configurationFixture(t, document)); err == nil {
				t.Fatal("load accepted malformed or implicit package authority")
			}
		})
	}
}

func TestValidateRejectsPackagePolicyWithoutMutatingSettings(t *testing.T) {
	t.Parallel()
	for _, policy := range []packagecontrol.Policy{
		{AllowQueries: true},
		{AllowUpgrades: true},
		{OwnerSocket: "/private/owner.sock", AllowUpgrades: true},
		{OwnerSocket: "relative.sock"},
		{OwnerSocket: `C:\private\owner.sock`},
		{OwnerSocket: "/private/\x00owner.sock"},
		{OwnerSocket: "/private/\x85owner.sock"},
		{OwnerSocket: "/" + strings.Repeat("x", 103)},
	} {
		settings := profileSettings()
		settings.Servers[0].PackageManagement = policy
		if err := config.Validate(&settings); !errors.Is(err, os.ErrInvalid) {
			t.Fatalf("invalid package authority lost os.ErrInvalid: %v", err)
		}
		if settings.Servers[0].PackageManagement != policy {
			t.Fatal("validation mutated caller package authority")
		}
	}
}
