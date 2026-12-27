package config_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/omniviewdev/systems-broker/pkg/filesystem"

	"github.com/omniviewdev/systems-console/internal/config"
)

func TestLoadMissingDoesNotCreateAuthorityOrFiles(t *testing.T) {
	t.Parallel()

	path := filepath.Join(privateTempDir(t), "not-created", "config.json")
	settings, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	if settings.Version != config.Version || settings.Theme != "auto" ||
		settings.SSHConfig != filepath.Join(home, ".ssh", "config") {
		t.Fatalf(
			"missing-file presentation defaults are incorrect: version=%d theme=%q",
			settings.Version,
			settings.Theme,
		)
	}
	if len(settings.Servers) != 0 || settings.LocalBroker != "" || settings.ArtifactDir != "" ||
		settings.Manifest != "" {
		t.Fatal("missing file introduced a target or unresolved artifact location")
	}
	if _, err = os.Lstat(filepath.Dir(path)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing-file load created its directory: %v", err)
	}
}

func TestSaveReplacesAtomicallyAndPreservesOnInvalidSettings(t *testing.T) {
	t.Parallel()

	path := filepath.Join(privateTempDir(t), "private", "config.json")
	settings := profileSettings()
	if err := config.Save(path, &settings); err != nil {
		t.Fatal(err)
	}
	originalInfo, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	settings.Servers = append(settings.Servers, settings.Servers[0])
	if err = config.Save(path, &settings); err == nil {
		t.Fatal("save accepted duplicate profile identifiers")
	}
	preserved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	preservedInfo, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(original, preserved) || !os.SameFile(originalInfo, preservedInfo) {
		t.Fatal("invalid save changed the existing configuration")
	}
	settings.Servers = settings.Servers[:1]
	settings.Theme = "dark"
	if err = config.Save(path, &settings); err != nil {
		t.Fatal(err)
	}
	replacementInfo, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if os.SameFile(originalInfo, replacementInfo) {
		t.Fatal("save rewrote the existing inode instead of replacing a completed temporary file")
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != filepath.Base(path) {
		t.Fatal("save left temporary files behind")
	}
}

func TestLoadRejectsUnknownAuthorityAndSecretFields(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		doc  string
	}{
		{name: "settings permission", doc: `{"version":1,"authorize_all":true}`},
		{
			name: "server permission",
			doc:  `{"version":1,"servers":[{"id":"local","name":"Local","local":true,"service_control":true}]}`,
		},
		{
			name: "filesystem permission",
			doc:  `{"version":1,"servers":[{"id":"local","name":"Local","local":true,"filesystem_roots":[{"id":"data","path":"C:\\Data","write_content":true}]}]}`,
		},
		{
			name: "service permission",
			doc:  `{"version":1,"servers":[{"id":"local","name":"Local","local":true,"service_grants":[{"manager":"systemd","scope":"system","all_units":true}]}]}`,
		},
		{
			name: "password",
			doc:  `{"version":1,"servers":[{"id":"local","name":"Local","local":true,"password":"do-not-log-secret"}]}`,
		},
		{
			name: "private key",
			doc:  `{"version":1,"servers":[{"id":"local","name":"Local","local":true,"private_key":"do-not-log-secret"}]}`,
		},
		{name: "passphrase", doc: `{"version":1,"passphrase":"do-not-log-secret"}`},
		{
			name: "source metadata",
			doc:  `{"version":1,"servers":[{"id":"local","name":"Local","local":true,"source":"injected"}]}`,
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			path := configurationFixture(t, test.doc)
			_, err := config.Load(path)
			if err == nil || !strings.Contains(err.Error(), "unknown field") {
				t.Fatalf("load must reject unknown schema fields: %v", err)
			}
			if strings.Contains(err.Error(), "do-not-log-secret") {
				t.Fatal("load error disclosed a secret value")
			}
		})
	}
}

func TestLoadRejectsInvalidAndOversizedDocuments(t *testing.T) {
	t.Parallel()

	const configLimit = 1 << 20
	cases := []struct {
		name string
		doc  string
	}{
		{
			name: "duplicate IDs",
			doc:  `{"version":1,"servers":[{"id":"same","name":"First","local":true},{"id":"same","name":"Second","local":true}]}`,
		},
		{name: "future version", doc: `{"version":2}`},
		{name: "missing version", doc: `{}`},
		{name: "null document", doc: `null`},
		{name: "second document", doc: `{"version":1} {"version":1}`},
		{name: "trailing malformed data", doc: `{"version":1} {`},
		{name: "invalid UTF-8", doc: "{\"version\":1,\"theme\":\"\xff\"}"},
		{name: "oversized whitespace", doc: `{"version":1}` + strings.Repeat(" ", configLimit)},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			if _, err := config.Load(configurationFixture(t, test.doc)); err == nil {
				t.Fatal("load accepted an invalid or oversized configuration")
			}
		})
	}
	t.Run("exact byte limit", func(t *testing.T) {
		t.Parallel()

		const document = `{"version":1}`
		path := configurationFixture(t, document+strings.Repeat(" ", configLimit-len(document)))
		if _, err := config.Load(path); err != nil {
			t.Fatalf("document at the byte limit should load: %v", err)
		}
	})
}

func TestSavePreservesTargetNativeRootsAndOmitsImportMetadata(t *testing.T) {
	t.Parallel()

	settings := profileSettings()
	settings.Servers[0].Source = "source-must-not-persist"
	settings.Servers[0].SourceLine = 937
	settings.Servers[0].FilesystemRoots = []filesystem.RootGrant{
		{ID: "drive", Path: `C:\Program Files\Demo\..\Data`, ReadContent: true},
		{ID: "unc", Path: `\\fileserver\share\root`, ObserveMetadata: true},
		{ID: "drive-relative", Path: `C:operator-selected`, ReadContent: true, ObserveMetadata: true},
		{ID: "posix", Path: `/var//lib/../data`},
	}
	path := filepath.Join(privateTempDir(t), "private", "config.json")
	if err := config.Save(path, &settings); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("source-must-not-persist")) || bytes.Contains(data, []byte("source_line")) {
		t.Fatal("save persisted discovery provenance")
	}
	loaded, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Servers) != 1 || len(loaded.Servers[0].FilesystemRoots) != len(settings.Servers[0].FilesystemRoots) {
		t.Fatal("save lost explicit native grants")
	}
	for index := range settings.Servers[0].FilesystemRoots {
		if loaded.Servers[0].FilesystemRoots[index] != settings.Servers[0].FilesystemRoots[index] {
			t.Fatalf("grant %d changed target-native spelling or authority", index)
		}
	}
	if loaded.Servers[0].Source != "" || loaded.Servers[0].SourceLine != 0 {
		t.Fatal("load invented import provenance")
	}
}

func TestLoadFilesystemObservationRequiresExplicitIndependentConsent(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		fields  string
		read    bool
		observe bool
	}{
		{name: "existing metadata grant"},
		{name: "existing content grant", fields: `,"read_content":true`, read: true},
		{name: "observation only", fields: `,"observe_metadata":true`, observe: true},
		{
			name: "content and observation", fields: `,"read_content":true,"observe_metadata":true`,
			read: true, observe: true,
		},
		{name: "explicit observation off", fields: `,"read_content":true,"observe_metadata":false`, read: true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			document := `{"version":1,"servers":[{"id":"local","name":"Local","local":true,` +
				`"filesystem_roots":[{"id":"data","path":"/operator-selected"` + test.fields + `}]}]}`
			settings, err := config.Load(configurationFixture(t, document))
			if err != nil {
				t.Fatal(err)
			}
			if len(settings.Servers) != 1 || len(settings.Servers[0].FilesystemRoots) != 1 {
				t.Fatal("load changed the explicit root set")
			}
			want := filesystem.RootGrant{
				ID: "data", Path: "/operator-selected", ReadContent: test.read, ObserveMetadata: test.observe,
			}
			if got := settings.Servers[0].FilesystemRoots[0]; got != want {
				t.Fatalf("load inferred or lost filesystem consent: got %+v, want %+v", got, want)
			}
		})
	}
}

func TestLoadRejectsMalformedObservationConsent(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		member string
	}{
		{name: "string instead of boolean", member: `"observe_metadata":"yes"`},
		{name: "number instead of boolean", member: `"observe_metadata":1`},
		{name: "unknown observation authority", member: `"observe_contents":true`},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			document := `{"version":1,"servers":[{"id":"local","name":"Local","local":true,` +
				`"filesystem_roots":[{"id":"data","path":"/operator-selected",` + test.member + `}]}]}`
			if _, err := config.Load(configurationFixture(t, document)); err == nil {
				t.Fatal("load accepted malformed observation consent")
			}
		})
	}
}

func TestValidateRejectsBroadOrMalformedServiceAuthority(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		grant config.ServiceGrant
	}{
		{name: "manager", grant: config.ServiceGrant{Manager: "launchd", Scope: "system"}},
		{name: "scope", grant: config.ServiceGrant{Manager: "systemd", Scope: "user"}},
		{
			name:  "wildcard",
			grant: config.ServiceGrant{Manager: "systemd", Scope: "system", Units: []string{"*.service"}},
		},
		{
			name:  "slash",
			grant: config.ServiceGrant{Manager: "systemd", Scope: "system", Units: []string{"path/unit.service"}},
		},
		{
			name:  "NUL",
			grant: config.ServiceGrant{Manager: "systemd", Scope: "system", Units: []string{"unit\x00.service"}},
		},
		{
			name: "length",
			grant: config.ServiceGrant{
				Manager: "systemd",
				Scope:   "system",
				Units:   []string{strings.Repeat("u", 256) + ".service"},
			},
		},
		{name: "unit count", grant: config.ServiceGrant{Manager: "systemd", Scope: "system", Units: repeatedUnits(65)}},
		{
			name: "operation",
			grant: config.ServiceGrant{
				Manager: "systemd",
				Scope:   "system",
				Units:   []string{"sshd.service"},
				Actions: []string{"enable"},
			},
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			settings := profileSettings()
			settings.Servers[0].ServiceGrants = []config.ServiceGrant{test.grant}
			if err := config.Validate(&settings); err == nil {
				t.Fatal("validation accepted unsupported or broad service authority")
			}
		})
	}
}

func TestValidateAcceptsExactEscapedUnitWithoutLocalBroker(t *testing.T) {
	t.Parallel()

	settings := profileSettings()
	settings.Servers[0].ServiceGrants = []config.ServiceGrant{
		{Manager: "systemd", Scope: "system"},
		{
			Manager: "systemd",
			Scope:   "system",
			Units:   []string{`worker\x2dblue@node.service`},
			Actions: []string{"start", "stop", "restart", "reload"},
		},
	}
	if err := config.Validate(&settings); err != nil {
		t.Fatalf("valid native unit and deferred local broker path were rejected: %v", err)
	}
}

func profileSettings() config.Settings {
	settings := config.Default("")
	settings.Servers = []config.Server{{ID: "local", Name: "Local", Local: true}}

	return settings
}

func configurationFixture(t *testing.T, document string) string {
	t.Helper()

	path := filepath.Join(privateTempDir(t), "private", "config.json")
	settings := config.Default("")
	if err := config.Save(path, &settings); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(document), 0o600); err != nil {
		t.Fatal(err)
	}

	return path
}

func repeatedUnits(count int) []string {
	units := make([]string, count)
	for index := range units {
		units[index] = "sshd.service"
	}

	return units
}
