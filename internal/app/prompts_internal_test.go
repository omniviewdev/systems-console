package app

import (
	"strings"
	"testing"

	"github.com/omniviewdev/systems-broker/pkg/sshauth"
)

// The shared route prompts once per hop; the title must say which hop asks.
func TestAuthenticationPromptNamesItsHop(t *testing.T) {
	t.Parallel()
	model := testRoot(t)
	model.screen = screenPrompt
	model.prompt = &promptRequest{
		prompt: sshauth.Prompt{Kind: sshauth.Password, Title: "Password", Target: "jump-box\x1b[2J"},
	}
	view := model.View().Content
	if !strings.Contains(view, "jump-box") || strings.Contains(view, "\x1b[2J") {
		t.Fatalf("prompt view = %q", view)
	}
}

func TestLongErrorIsReadableToItsEnd(t *testing.T) {
	t.Parallel()
	model := testRoot(t)
	model.resize(80, 24)
	model.err = "session: target SSH authentication: ssh: /home/operator/.cache/some/long/directory (mode 0775) is " +
		"writable by its group; make it private and retry. END-OF-ERROR"
	view := model.View().Content
	if !strings.Contains(view, "END-OF-ERROR") || !strings.Contains(view, "? Help") {
		t.Fatalf("view does not show the whole error:\n%s", view)
	}
	if lines := strings.Count(view, "\n") + 1; lines != 24 {
		t.Fatalf("view has %d lines, want the 24 the terminal has", lines)
	}
}

func TestUnknownHostDialogNamesItsHop(t *testing.T) {
	t.Parallel()
	model := testRoot(t)
	model.resize(100, 30)
	model.screen = screenTrust
	model.unknown = &sshauth.UnknownHostError{
		Host:        "bastion.example\x1b[2J",
		Algorithm:   "ssh-ed25519",
		Fingerprint: "SHA256:x",
	}
	view := model.View().Content
	title := strings.SplitN(view, "\n", 100)
	found := false
	for _, line := range title {
		if strings.Contains(line, "Unknown SSH host key · bastion.example") {
			found = true
		}
	}
	if !found || strings.Contains(view, "\x1b[2J") {
		t.Fatalf("dialog title does not name the hop safely:\n%s", view)
	}
}
