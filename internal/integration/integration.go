// Package integration defines what tmux-agentizer needs to know about one
// coding agent.
//
// An agent is one [Integration] value. It lives in a package of its own
// below this one, named after the agent, and is added to the list in
// internal/cli/agents.go. Nothing else in the code knows an agent by name.
//
// How much an integration fills in decides what the list can show:
//
//	{Name: "myagent"}                       the agent, state unknown
//	{Name: "myagent", Detector: ...}        working, blocked or idle, guessed from the screen
//	{Name: "myagent", Hooks: &Hooks{...}}   exact state, the task, and what it waits for
//
// A Detector next to Hooks is still useful: it covers sessions that started
// before the hooks were installed, and notices that a blocked agent works
// again when the agent has no event for that.
//
// There is one package for each way an agent can be connected: claude for
// hook commands in a settings file, codex for an agent that took that
// format over, pi for an agent that loads an extension. Only claude was run
// against its agent. docs/integrations.md walks through writing a new one,
// from recording the agent's events to what a pull request needs.
package integration

import (
	"errors"

	"github.com/cbrgm/tmux-agentizer/internal/agent"
)

// ErrNoHooks is returned for agents that are only detected or read off the
// screen.
var ErrNoHooks = errors.New("this agent has no hook integration")

// Integration describes one agent. Only Name is required.
type Integration struct {
	// Name identifies the agent everywhere: in the list, in
	// "tmux-agentizer install NAME" and in "tmux-agentizer hook NAME".
	//
	// It is also the program name that marks a pane as this agent before
	// any state was reported, so it has to be what tmux prints for
	// #{pane_current_command} while the agent runs. An agent that shows up
	// there as "node" or a version number cannot be found by name and
	// needs Hooks.
	Name string

	// Detector guesses the state from the last lines of the pane. Leave it
	// empty when the agent prints nothing that is unique to one state.
	Detector agent.Detector

	// Hooks lets the agent report its own events. Nil for an agent that
	// offers neither hooks nor plugins.
	Hooks *Hooks
}

// Hooks connects an agent that can tell us about its own events. There are
// two ways an agent does that, and they differ only in Translate:
//
//   - The agent runs a command per event and pipes the event into it. Install
//     registers "tmux-agentizer hook NAME" and Translate maps each event.
//   - The agent loads a plugin or extension. Install writes that file, which
//     calls "tmux-agentizer report" by itself, and Translate stays nil.
//
// Either way the command finds its pane through $TMUX_PANE, which it
// inherits when the agent in the pane runs it. For an agent that runs its
// hooks from another process, see Detached.
//
// Install, Uninstall and Missing are required. They edit a configuration
// that belongs to the user, so they must leave everything that is not ours
// exactly as it was, down to the order of keys. The jsonfile package does
// that for JSON files.
type Hooks struct {
	// Translate maps one event, as the agent wrote it to the hook's stdin,
	// to a state update. See [agent.Update] for the fields and for which
	// state to report when.
	//
	// It returns false for an event that changes nothing, including one it
	// cannot parse: an agent adds events and fields over time, and a hook
	// must never fail because of that. It is called once per event in a
	// process of its own, while the agent waits, so it only looks at the
	// payload: no files, no network, nothing kept between calls.
	//
	// Leave Update.Name empty, it is filled in. Pass text as the agent
	// gives it: it is put on one line, shortened and cleared of secrets
	// before it is stored.
	//
	// Nil when the agent reports by itself through a plugin.
	Translate func(payload []byte) (agent.Update, bool)

	// Install makes the agent call binary on its events and returns the
	// file it changed, which is shown to the user.
	//
	// binary is the tmux-agentizer command, a bare name when that is found
	// on PATH and a full path otherwise. Use it as given, quoted for
	// wherever it ends up.
	//
	// Running it again changes nothing. Running it after an update adds
	// the events that are new and keeps the rest. A configuration that
	// does not exist yet is created.
	Install func(binary string) (path string, err error)

	// Uninstall removes what Install added and nothing else, and returns
	// the file it looked at. A configuration that does not exist, or has
	// nothing of ours in it, is not an error.
	Uninstall func() (path string, err error)

	// Detached says that the agent runs its hooks outside of the pane, for
	// example in a background server, so $TMUX_PANE in a hook is missing or
	// belongs to another pane. The pane is then looked up by the directory
	// the event reports, see agent.Store.Locate.
	Detached bool

	// Note is one sentence printed after install, for a step the user has
	// to take in the agent itself.
	Note string

	// Missing lists the events that do not call us yet and the file that
	// was read. "tmux-agentizer doctor" prints them and suggests install.
	// No events and no error means the install is complete. A
	// configuration that does not exist yet misses all of them.
	Missing func() (path string, events []string, err error)
}

// HasHooks reports whether the agent can be installed.
func (in Integration) HasHooks() bool {
	return in.Hooks != nil
}

// Translate maps one hook event of the agent to a state update. It reports
// false for events that change nothing and for agents without hooks.
func (in Integration) Translate(payload []byte) (agent.Update, bool) {
	if in.Hooks == nil || in.Hooks.Translate == nil {
		return agent.Update{}, false
	}
	u, ok := in.Hooks.Translate(payload)
	u.Name = in.Name
	return u, ok
}

// Install sets the agent up to call binary and returns the file it wrote to.
func (in Integration) Install(binary string) (string, error) {
	if in.Hooks == nil {
		return "", ErrNoHooks
	}
	return in.Hooks.Install(binary)
}

// Uninstall removes the hooks Install added and leaves everything else in
// the agent's configuration alone.
func (in Integration) Uninstall() (string, error) {
	if in.Hooks == nil {
		return "", ErrNoHooks
	}
	return in.Hooks.Uninstall()
}

// Missing reports which of the agent's hook events do not call us yet, and
// the file that was looked at. Nothing missing means the install is complete.
func (in Integration) Missing() (path string, events []string, err error) {
	if in.Hooks == nil {
		return "", nil, ErrNoHooks
	}
	return in.Hooks.Missing()
}
