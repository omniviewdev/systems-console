package session_test

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/omniviewdev/systems-broker/pkg/packagecontrol"

	"github.com/omniviewdev/systems-console/internal/config"
	"github.com/omniviewdev/systems-console/internal/session"
)

func TestOpenRejectsInvalidPackageAuthorityBeforeLaunchOrAuthentication(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		policy packagecontrol.Policy
	}{
		{name: "queries without owner", policy: packagecontrol.Policy{AllowQueries: true}},
		{name: "upgrades without owner", policy: packagecontrol.Policy{AllowUpgrades: true}},
		{
			name:   "upgrades without queries",
			policy: packagecontrol.Policy{OwnerSocket: "/private/owner.sock", AllowUpgrades: true},
		},
		{name: "relative owner", policy: packagecontrol.Policy{OwnerSocket: "relative-owner.sock"}},
		{name: "Windows owner", policy: packagecontrol.Policy{OwnerSocket: `C:\private\owner.sock`}},
		{name: "control in owner", policy: packagecontrol.Policy{OwnerSocket: "/private/\x00owner.sock"}},
		{name: "invalid UTF-8 owner", policy: packagecontrol.Policy{OwnerSocket: "/private/\xffowner.sock"}},
		{name: "overlong owner", policy: packagecontrol.Policy{OwnerSocket: "/" + strings.Repeat("x", 103)}},
	}
	for _, local := range []bool{false, true} {
		for _, test := range cases {
			name := "ssh/" + test.name
			if local {
				name = "local/" + test.name
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				checkInvalidPackageAuthorityRejectedBeforeLaunch(t, local, test.policy)
			})
		}
	}
}

func checkInvalidPackageAuthorityRejectedBeforeLaunch(t *testing.T, local bool, policy packagecontrol.Policy) {
	t.Helper()
	settings := config.Settings{}
	server := config.Server{
		Local: local, Host: "never-dial.invalid", Port: 22,
		PackageManagement: policy,
	}
	opened, err := session.Open(t.Context(), &settings, &server, nil)
	if opened != nil {
		_ = opened.Close()
		t.Fatal("invalid package authority opened a session")
	}
	if !errors.Is(err, os.ErrInvalid) || !strings.Contains(err.Error(), "package management authority") {
		t.Fatalf("invalid policy was not rejected before launch/authentication: %v", err)
	}
	if owner := policy.OwnerSocket; owner != "" && strings.Contains(err.Error(), owner) {
		t.Fatal("policy validation disclosed owner endpoint")
	}
	if server.PackageManagement != policy {
		t.Fatal("failed session open mutated caller package authority")
	}
}
