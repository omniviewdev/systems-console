package config_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/omniviewdev/systems-console/internal/config"
)

// Enclosure queries add SES commands to the passive drive listing; a profile asking for them alone
// must fail at load instead of silently running without the listing or widening it.
func TestValidateRejectsEnclosureQueriesWithoutDriveTopologyAndKeepsEveryGrantOffByDefault(t *testing.T) {
	t.Parallel()
	settings := config.Settings{
		Version: config.Version, Theme: "auto",
		Servers: []config.Server{{ID: "lab", Name: "Lab", Local: true}},
	}
	if err := config.Validate(&settings); err != nil {
		t.Fatalf("a profile without grants must validate: %v", err)
	}
	server := &settings.Servers[0]
	if server.ProcessDetail || server.ProcessInventory || server.ServiceProcesses || server.Logs ||
		server.DeviceDetails || server.DriveTopology || server.EnclosureQueries {
		t.Fatal("a profile without fields must not carry any observation grant")
	}
	server.DeviceDetails = true
	if err := config.Validate(&settings); err != nil {
		t.Fatalf("local device_details must validate now that the local launcher grants it: %v", err)
	}
	server.EnclosureQueries = true
	if err := config.Validate(&settings); err == nil {
		t.Fatal("enclosure_queries without drive_topology was accepted")
	}
	server.DriveTopology = true
	if err := config.Validate(&settings); err != nil {
		t.Fatalf("enclosure_queries with drive_topology must validate: %v", err)
	}
}

// LaunchFlags must name exactly the broker flag of every launch grant a profile sets, so an error about
// options an older broker may not know lists the real ones.
func TestLaunchFlagsNameEachGrantedPermission(t *testing.T) {
	t.Parallel()
	var none config.Server
	if flags := none.LaunchFlags(); len(flags) != 0 {
		t.Fatalf("a profile without grants has launch flags %v", flags)
	}
	for _, grant := range config.LaunchGrants() {
		var server config.Server
		found := false
		for field := range reflect.TypeFor[config.Server]().Fields() {
			if field.Tag.Get("json") == grant.Profile {
				reflect.ValueOf(&server).Elem().FieldByName(field.Name).SetBool(true)
				found = true
			}
		}
		if !found {
			t.Fatalf("no profile field %q", grant.Profile)
		}
		if flags := server.LaunchFlags(); len(flags) != 1 || flags[0] != grant.BrokerFlag() {
			t.Errorf("%s: launch flags %v, want [%s]", grant.Profile, flags, grant.BrokerFlag())
		}
	}
	topology := config.LaunchGrant{Broker: "AllowDriveTopology"}
	if got := topology.BrokerFlag(); got != "--allow-drive-topology" {
		t.Errorf("broker flag = %q", got)
	}
}

// A profile names its collection grants file by an absolute path; the file must be the broker's format, and
// an error names its line without passing terminal controls through.
func TestCollectionGrantsFileIsAbsoluteAndValidated(t *testing.T) {
	t.Parallel()
	settings := config.Settings{
		Version: config.Version, Theme: "auto",
		Servers: []config.Server{{ID: "lab", Name: "Lab", Local: true, CollectionGrants: "grants.yaml"}},
	}
	if err := config.Validate(&settings); err == nil {
		t.Fatal("a relative collection_grants path was accepted")
	}
	directory := t.TempDir()
	path := filepath.Join(directory, "grants.yaml")
	if err := os.WriteFile(
		path,
		[]byte("sources:\n  - kind: file\n    owners: [\"\\e[2Jroot\"]\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	_, err := config.LoadCollectionGrants(path)
	if err == nil || strings.Contains(err.Error(), "\x1b") {
		t.Fatalf("an invalid grant was accepted or echoed a control: %q", err)
	}
	valid := "sources:\n  - kind: ceph_admin_socket\n    path_globs: ['/var/run/ceph/{cluster:name}-osd.{osd:uint}.asok']\n" +
		"    owners: [ceph]\n    data_classes: [read, read_sensitive]\n    min_interval: 30s\n"
	if err = os.WriteFile(path, []byte(valid), 0o600); err != nil {
		t.Fatal(err)
	}
	grants, err := config.LoadCollectionGrants(path)
	if err != nil || len(grants.GetSources()) != 1 || len(grants.GetSources()[0].GetDataClasses()) != 2 {
		t.Fatalf("a valid grant was not read: %v %v", grants, err)
	}
}
