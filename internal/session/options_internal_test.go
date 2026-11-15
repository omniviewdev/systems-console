package session

import (
	"testing"

	"github.com/omniviewdev/systems-broker/pkg/filesystem"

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
