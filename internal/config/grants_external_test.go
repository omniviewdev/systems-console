package config_test

import (
	"testing"

	"github.com/omniviewdev/systems-console/internal/config"
)

// The SDK's local launcher cannot grant device details; a local profile asking for them must fail
// at load instead of silently running without the grant.
func TestValidateRejectsLocalDeviceDetailsAndKeepsEveryGrantOffByDefault(t *testing.T) {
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
		server.DeviceDetails {
		t.Fatal("a profile without fields must not carry any observation grant")
	}
	server.DeviceDetails = true
	if err := config.Validate(&settings); err == nil {
		t.Fatal("local device_details was accepted")
	}
	server.Local, server.Host, server.Port = false, "lab.example", 22
	if err := config.Validate(&settings); err != nil {
		t.Fatalf("SSH device_details must validate: %v", err)
	}
}
