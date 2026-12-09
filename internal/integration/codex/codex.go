// Package codex integrates Codex. It takes Claude Code's hook format, so
// the events and the hooks file are handled by the claude package. What is
// its own is where the file lives and how a hook finds its pane.
package codex

import (
	"os"
	"path/filepath"

	"github.com/cbrgm/tmux-agentizer/internal/integration"
	"github.com/cbrgm/tmux-agentizer/internal/integration/claude"
)

// Integration is what the registry lists for Codex.
var Integration = integration.Integration{
	Name:  "codex",
	Hooks: hooks(),
}

var events = []string{"SessionStart", "UserPromptSubmit", "PostToolUse", "PermissionRequest", "Stop", "Interrupt", "SessionEnd"}

func hooks() *integration.Hooks {
	h := claude.Hooks("codex", hooksPath, events)
	// Codex usually runs a session in a background server shared by all
	// its terminals, so a hook does not inherit the environment of the
	// pane it reports for.
	h.Detached = true
	h.Note = "Codex asks once whether it may run a new or changed hook. Approve it there, or nothing is reported."
	return h
}

func hooksPath() (string, error) {
	if dir := os.Getenv("CODEX_HOME"); dir != "" {
		return filepath.Join(dir, "hooks.json"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".codex", "hooks.json"), nil
}
