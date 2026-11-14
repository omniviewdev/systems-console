package app

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/omniviewdev/systems-console/internal/sshauth"
)

func TestCompactTrustDialogPreservesFullFingerprint(t *testing.T) {
	t.Parallel()
	fingerprint := "SHA256:" + strings.Repeat("a", 43)
	for _, size := range [][2]int{{60, 18}, {80, 24}, {120, 40}} {
		model := testRoot(t)
		model.resize(size[0], size[1])
		model.screen = screenTrust
		model.unknown = &sshauth.UnknownHostError{
			Host:           "lab.example:22",
			Algorithm:      "ssh-ed25519",
			Fingerprint:    fingerprint,
			KnownHostsPath: "/private/known_hosts",
		}
		content := ansi.Strip(model.View().Content)
		if !strings.Contains(content, fingerprint) {
			t.Fatal("trust dialog clipped the fingerprint required for verification")
		}
		lines := strings.Split(content, "\n")
		if len(lines) > size[1] {
			t.Fatal("trust dialog exceeded terminal height")
		}
		for _, line := range lines {
			if ansi.StringWidth(line) > size[0] {
				t.Fatal("trust dialog exceeded terminal width")
			}
		}
	}
}
