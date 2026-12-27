package config_test

import (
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
