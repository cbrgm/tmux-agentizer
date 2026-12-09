package cli

import (
	"cmp"
	"os"
	"slices"
	"strings"

	"github.com/cbrgm/tmux-agentizer/internal/tmux"
)

const (
	optPickKey = "@agentizer-pick-key"
	optNextKey = "@agentizer-next-key"
	// noKey as the value of a key option leaves that key unbound.
	noKey     = "none"
	hookIndex = "[870]"
)

func (a app) setup() error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if _, err := a.store.Tmux.Run(setupCommands(self, a.option(optPickKey, "A"), a.option(optNextKey, "N"))...); err != nil {
		return err
	}
	return a.store.Refresh()
}

// Closing a window or a session removes agents without any pane hook, so the
// summary is refreshed on those as well. Every hook here exists on tmux 3.4:
// a name tmux does not know would make the whole setup fail.
//
// window-pane-changed fires however the active pane changes: a key, the
// mouse, or a pane closing. after-select-pane, used before, only covered the
// select-pane command and is still removed on teardown.
var (
	seenHooks    = []string{"session-window-changed", "client-session-changed", "window-pane-changed"}
	refreshHooks = []string{"pane-exited", "after-kill-pane", "window-unlinked", "session-closed"}
	legacyHooks  = []string{"after-select-pane"}
)

func setupCommands(self, pickKey, nextKey string) []string {
	bin := tmux.ShellQuote(self)
	var cmds [][]string
	if pickKey != noKey {
		// -EE keeps the popup open when the picker fails, so its message can be read.
		cmds = append(cmds, []string{"bind-key", pickKey, "display-popup", "-EE", "-w", "80%", "-h", "80%", bin + " pick"})
	}
	if nextKey != noKey {
		cmds = append(cmds, []string{"bind-key", nextKey, "run-shell", bin + " next"})
	}
	for _, hook := range seenHooks {
		cmds = append(cmds, []string{"set-hook", "-g", hook + hookIndex, "run-shell -b \"" + bin + " seen #{pane_id}\""})
	}
	for _, hook := range refreshHooks {
		cmds = append(cmds, []string{"set-hook", "-g", hook + hookIndex, "run-shell -b \"" + bin + " refresh\""})
	}
	return tmux.Chain(cmds...)
}

// teardown undoes setup in the running tmux and removes all agent state.
// Keys are only unbound while they still point at tmux-agentizer.
func (a app) teardown() error {
	run := a.store.Tmux.Run
	if _, err := run("list-sessions"); err != nil {
		return err
	}
	for _, key := range []string{a.option(optPickKey, "A"), a.option(optNextKey, "N")} {
		if key == noKey {
			continue
		}
		if binding, _ := run("list-keys", "-T", "prefix", key); strings.Contains(binding, "tmux-agentizer") {
			_, _ = run("unbind-key", key)
		}
	}
	for _, hook := range slices.Concat(seenHooks, refreshHooks, legacyHooks) {
		_, _ = run("set-hook", "-gu", hook+hookIndex)
	}
	return a.store.Purge()
}

func (a app) option(name, fallback string) string {
	value, _ := a.store.Tmux.Run("display-message", "-p", "#{"+name+"}")
	return cmp.Or(value, fallback)
}
