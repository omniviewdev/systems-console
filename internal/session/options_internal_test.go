package session

import (
	"testing"

	"github.com/omniviewdev/systems-broker/pkg/filesystem"
	"github.com/omniviewdev/systems-broker/pkg/packagecontrol"

	"github.com/omniviewdev/systems-console/internal/config"
)

func TestSnapshotServerOwnsIndependentFilesystemConsent(t *testing.T) {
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
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			want := filesystem.RootGrant{
				ID: "chosen", Path: t.TempDir(), ReadContent: test.read, ObserveMetadata: test.observe,
			}
			server := config.Server{FilesystemRoots: []filesystem.RootGrant{want}}
			snapshot := snapshotServer(&server)
			server.FilesystemRoots[0].Path = "changed-after-snapshot"
			server.FilesystemRoots[0].ReadContent = !test.read
			server.FilesystemRoots[0].ObserveMetadata = !test.observe
			if len(snapshot.FilesystemRoots) != 1 || snapshot.FilesystemRoots[0] != want {
				t.Fatalf("session snapshot changed exact filesystem consent: %+v", snapshot.FilesystemRoots)
			}
		})
	}
	if roots := snapshotServer(&config.Server{}).FilesystemRoots; len(roots) != 0 {
		t.Fatalf("rootless session snapshot inferred filesystem authority: %+v", roots)
	}
}

func TestSnapshotServerOwnsPackagePolicyByValue(t *testing.T) {
	t.Parallel()
	for flags := range 8 {
		policy := packagecontrol.Policy{
			OwnerSocket:    "/private//operator-owner.sock",
			AllowCatalogue: flags&1 != 0, AllowQueries: flags&2 != 0, AllowUpgrades: flags&4 != 0,
		}
		server := config.Server{PackageManagement: policy}
		snapshot := snapshotServer(&server)
		server.PackageManagement = packagecontrol.Policy{}
		if snapshot.PackageManagement != policy {
			t.Fatal("session snapshot changed explicit package authority")
		}
		snapshot.PackageManagement = packagecontrol.Policy{}
		if server.PackageManagement != (packagecontrol.Policy{}) {
			t.Fatal("session snapshot aliases caller package authority")
		}
	}
	for _, local := range []bool{false, true} {
		server := config.Server{Local: local, Broker: "/operator/broker"}
		if snapshotServer(&server).PackageManagement != (packagecontrol.Policy{}) {
			t.Fatal("profile location or broker path inferred package authority")
		}
	}
}
