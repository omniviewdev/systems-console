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
