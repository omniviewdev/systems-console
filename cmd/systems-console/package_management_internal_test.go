package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/omniviewdev/systems-broker/pkg/packagecontrol"

	"github.com/omniviewdev/systems-console/internal/config"
)

func TestPackageFlagsRequireExplicitLocal(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		args []string
	}{
		{name: "catalogue", args: []string{"--package-catalogue"}},
		{name: "owner", args: []string{"--package-owner", "/private/owner.sock"}},
		{name: "queries", args: []string{"--package-queries"}},
		{name: "upgrades", args: []string{"--package-upgrades"}},
	}
	for _, target := range [][]string{nil, {"--connect", "saved-target"}} {
		for _, test := range cases {
			t.Run(fmt.Sprintf("connect=%t/%s", len(target) != 0, test.name), func(t *testing.T) {
				t.Parallel()
				args := append(append([]string(nil), target...), test.args...)
				if _, err := parseArguments(args); err == nil || !strings.Contains(err.Error(), "explicit --local") {
					t.Fatalf("package flag accepted implicit local or remote authority: %v", err)
				}
			})
		}
	}
}

func TestLocalPackageFlagsPreserveIndependentAuthority(t *testing.T) {
	t.Parallel()
	const owner = "/private//operator-owner.sock"
	cases := []struct {
		name   string
		args   []string
		policy packagecontrol.Policy
	}{
		{name: "zero"},
		{
			name: "catalogue", args: []string{"--package-catalogue"},
			policy: packagecontrol.Policy{AllowCatalogue: true},
		},
		{
			name: "owner receipts", args: []string{"--package-owner", owner},
			policy: packagecontrol.Policy{OwnerSocket: owner},
		},
		{
			name: "owner and catalogue", args: []string{"--package-owner", owner, "--package-catalogue"},
			policy: packagecontrol.Policy{OwnerSocket: owner, AllowCatalogue: true},
		},
		{
			name: "queries", args: []string{"--package-owner", owner, "--package-queries"},
			policy: packagecontrol.Policy{OwnerSocket: owner, AllowQueries: true},
		},
		{
			name:   "queries and catalogue",
			args:   []string{"--package-owner", owner, "--package-queries", "--package-catalogue"},
			policy: packagecontrol.Policy{OwnerSocket: owner, AllowQueries: true, AllowCatalogue: true},
		},
		{
			name: "upgrades", args: []string{"--package-owner", owner, "--package-queries", "--package-upgrades"},
			policy: packagecontrol.Policy{OwnerSocket: owner, AllowQueries: true, AllowUpgrades: true},
		},
		{
			name: "all",
			args: []string{"--package-owner", owner, "--package-queries", "--package-upgrades", "--package-catalogue"},
			policy: packagecontrol.Policy{
				OwnerSocket: owner, AllowQueries: true, AllowUpgrades: true, AllowCatalogue: true,
			},
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			args := append([]string{"--local", "--no-filesystem"}, test.args...)
			options, err := parseArguments(args)
			if err != nil {
				t.Fatal(err)
			}
			settings := config.Default("")
			saved := packagecontrol.Policy{OwnerSocket: "/private/saved-owner.sock", AllowQueries: true}
			settings.Servers = []config.Server{{ID: "saved", Name: "Saved", Local: true, PackageManagement: saved}}
			applyOptions(&settings, options)
			server, err := localServer(options)
			if err != nil {
				t.Fatal(err)
			}
			if server.PackageManagement != test.policy {
				t.Fatal("local launch inferred, normalized, or lost explicit package authority")
			}
			options.packageManagement = packagecontrol.Policy{}
			if server.PackageManagement != test.policy {
				t.Fatal("local profile does not own its package policy by value")
			}
			if settings.Servers[0].PackageManagement != saved {
				t.Fatal("command-line package policy mutated a saved profile")
			}
		})
	}
}

func TestPackageFlagsRejectInvalidAuthority(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{"--package-queries"},
		{"--package-upgrades"},
		{"--package-owner", "/private/owner.sock", "--package-upgrades"},
		{"--package-catalogue", "--package-queries"},
		{"--package-catalogue", "--package-upgrades"},
		{"--package-owner", "relative-owner.sock"},
		{"--package-owner", `C:\private\owner.sock`},
		{"--package-owner", "/private/\x00owner.sock"},
		{"--package-owner", "/private/\u0085owner.sock"},
		{"--package-owner", "/private/\xffowner.sock"},
		{"--package-owner", "/" + strings.Repeat("x", 103)},
		{"--package-queries=yes"},
		{"--package-upgrades=yes"},
		{"--package-catalogue=yes"},
		{"--package-owner"},
		{"--connect", "saved-target", "--package-catalogue"},
	} {
		if _, err := parseArguments(append([]string{"--local"}, args...)); err == nil {
			t.Fatal("package flags accepted invalid or ambiguous authority")
		}
	}
}

func TestLocalModeAndExistingFlagsDoNotGrantPackageAuthority(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{"--local"},
		{"--local", "--broker", "/operator/broker", "--process-control"},
		{"--local", "--root", "home=/operator/home", "--read-content", "--observe-metadata"},
		{"--local", "--package-catalogue=false", "--package-queries=false", "--package-upgrades=false"},
	} {
		options, err := parseArguments(args)
		if err != nil {
			t.Fatal(err)
		}
		server, err := localServer(options)
		if err != nil {
			t.Fatal(err)
		}
		if server.PackageManagement != (packagecontrol.Policy{}) {
			t.Fatal("local mode, home root, broker location, or unrelated flags granted package authority")
		}
	}
}
