# Adding an agent

Each agent has a package of its own under `internal/integration/`. The rest of the code does not know any agent by name, it only sees the list in `internal/cli/agents.go`.

```
internal/integration/           the Integration type every agent fills in
internal/integration/claude/    hook commands in a JSON settings file. The only one tested with its agent
internal/integration/codex/     an agent that took over that hook format, and runs hooks outside the pane
internal/integration/pi/        an agent that loads an extension, which reports by itself
internal/jsonfile/              helper to edit a JSON config without reshuffling it
internal/cli/agents.go          the list of agents
```

Three integrations exist, one for each way an agent can be connected. Start from the one that is closest to yours, see [Hooks](#hooks).

There are three levels, each one builds on the one before. Pick the lowest that works for your agent.

| Level | You add | The list shows |
|---|---|---|
| detect | the agent's name | the agent, state `unknown` |
| screen | two patterns | `working`, `blocked` or `idle`, guessed from the pane |
| hooks | a translate function, install and uninstall | exact state, the task and why it is blocked |

No code at all is also an option: an agent or a wrapper script can call `tmux-agentizer report` itself, see the README.

## Detect

One entry in the list in `internal/cli/agents.go`:

```go
var agents = []integration.Integration{
	claude.Integration,
	codex.Integration,
	pi.Integration,
	{Name: "myagent"},
}
```

`Name` has to be the program name tmux reports for the pane. Check it in a pane where the agent runs:

```sh
tmux display-message -p '#{pane_current_command}'
```

If that prints `node` or a version number instead of the agent's name, detection by name will not work for it. Go for hooks then.

## Screen

Add a `Detector` to the entry:

```go
{
	Name: "myagent",
	Detector: agent.Detector{
		Working: regexp.MustCompile(`esc to interrupt`),
		Blocked: regexp.MustCompile(`(?i)esc to cancel`),
	},
},
```

How it is used:

- matched against the last 15 lines of the pane
- `Blocked` wins over `Working`, neither means `idle`
- only consulted when hooks gave no state, and to notice that a blocked agent is working again (agents rarely report that a question was answered)

Pick text the agent prints in exactly one situation, e.g. the footer of its permission dialog. This is a guess and breaks when the agent changes its interface, so keep the patterns narrow.

## Hooks

For exact state the agent has to tell us about its own events. How it can do that decides where to start:

| Your agent | Start from | You write |
|---|---|---|
| runs a command per event, with its own events and its own configuration file | [`claude`](../internal/integration/claude): [`claude.go`](../internal/integration/claude/claude.go) for the events, [`settings.go`](../internal/integration/claude/settings.go) for the file | translate, install, uninstall, missing |
| took over Claude Code's hook format: the same event names, fields and file layout | [`codex`](../internal/integration/codex/codex.go), which is 40 lines | a name, a path and the list of events |
| loads a plugin or extension | [`pi`](../internal/integration/pi) | the plugin, and the three functions that install it |

The real thing is always the better reference than the snippets here. Keep in mind that only `claude` was run against its agent. `codex` and `pi` were written from source and docs, so they show the structure, not proven behavior.

### Before you start: look at what the agent sends

You cannot write the translation without seeing real events. Point the agent's hook at a command that only records its input, use the agent for a minute, and read the file:

```sh
cat >> /tmp/myagent-events.jsonl
```

Do a prompt, something it has to ask permission for, an answer to that, and quit. Note for each event its name and the fields worth keeping: the prompt text, the tool or command it asks for, the working directory. Those lines are also your test data.

### Two ways an agent reports

- **It runs a command per event** and pipes the event into it. You write `translate`, and `install` registers `tmux-agentizer hook myagent` in the agent's configuration.
- **It loads a plugin or extension.** There is nothing to translate: `install` writes a small plugin file that calls `tmux-agentizer report working`, `report done` and so on by itself. `report` takes the same details as flags: `--subject`, `--reason`, `--result`, `--mode`, `--path` and `--session`. Leave `Translate` out.

Everything below applies to both, except the translate step.

Two shortcuts:

- **The agent took over Claude Code's hook format.** Do not copy that package. `claude.Hooks(name, path, events)` gives you translate, install, uninstall and missing, and the rest of this section does not apply to you.
- **The agent runs its hooks outside of the pane**, for example in a background server. `$TMUX_PANE` in the hook is then missing or belongs to another pane. Set `Detached: true` on the hooks and report the event's directory as `Path`: the pane is looked up as the one that runs the agent in that directory. `Note` is a sentence shown after install, for a step the user has to take in the agent.

### Translate

A function that turns one event into a state update:

```go
func translate(payload []byte) (agent.Update, bool) {
	var e struct {
		Event  string `json:"event"`
		Prompt string `json:"prompt"`
	}
	if err := json.Unmarshal(payload, &e); err != nil {
		return agent.Update{}, false
	}
	switch e.Event {
	case "prompt":
		return agent.Update{State: agent.Working, Subject: e.Prompt}, true
	case "needs_approval":
		return agent.Update{State: agent.Blocked, Reason: "waits for approval"}, true
	case "turn_end":
		return agent.Update{State: agent.Done}, true
	case "exit":
		return agent.Update{Clear: true}, true
	}
	return agent.Update{}, false
}
```

The fields of `agent.Update`:

| Field | Meaning |
|---|---|
| `State` | `agent.Working`, `agent.Blocked`, `agent.Error`, `agent.Done` or `agent.Idle` |
| `Session` | the id of the agent session the event comes from, if the agent has one. It keeps a nested agent from speaking for its parent's pane |
| `Subject` | what the agent works on, shown as the task. Leave empty to keep the current one |
| `Reason` | what it is blocked on, or the error it stopped with. Only kept while blocked or in error |
| `Result` | what the agent said when it finished, one line. Shown for done and idle agents in place of the task |
| `Mode` | how the agent may act, a short word like `plan` or `bypass`. Report `agent.DefaultMode` for the normal mode, it is not shown |
| `Path` | the directory the agent works in. The branch column is read there, so it follows an agent into a worktree |
| `KeepReason` | do not replace the reason of an agent that is already blocked. For a late, generic event that follows a specific one |
| `From` | apply the update only if the agent is in this state right now |
| `Clear` | the session ended, remove all state from the pane |

Return `false` for events that change nothing. The agent name is filled in for you.

Two things to know:

- Report `Done` when a turn ends, not `Idle`. `Done` becomes `Idle` on its own once the pane was looked at.
- The pane is found through `$TMUX_PANE`, which a hook inherits when the agent in the pane runs it. If the agent runs its hooks from a background process, that variable is missing or wrong: set `Detached` as described above. The lookup by directory cannot tell two sessions in one directory apart, so say so in the agent's section of [agents.md](agents.md).

### Install and uninstall

Three functions around the agent's configuration:

```go
func install(binary string) (path string, err error)
func uninstall() (path string, err error)
func missing() (path string, events []string, err error)
```

`binary` is how to call tmux-agentizer: the bare name when it is on `PATH`, the full path otherwise. Build your command from it, e.g. `binary + " hook myagent"`, and quote it for wherever it ends up. All three return the file they looked at. `missing` lists what is not installed yet, `tmux-agentizer doctor` shows it. The rules:

- add only your own entries, and only once. Running install twice changes nothing
- uninstall removes exactly those entries and leaves the file as it was before
- never rewrite a file you cannot parse
- a configuration that does not exist yet is created by install, is no error for uninstall, and misses every event for `missing`
- find the configuration through the user's home directory (`os.UserHomeDir`), not a fixed path. The shared test below points the home at a temp directory and fails if install writes anywhere else

For JSON configuration, `jsonfile.Edit` in `internal/jsonfile` does the heavy part: it keeps the order of all keys, writes only when something changed and refuses a broken file.

### Register

In your package:

```go
var Integration = integration.Integration{
	Name: "myagent",
	// optional: screen patterns as a fallback, see above
	Detector: agent.Detector{Working: working, Blocked: blocked},
	Hooks: &integration.Hooks{
		Translate: translate, // leave out if a plugin reports by itself
		Install:   install,
		Uninstall: uninstall,
		Missing:   missing,
	},
}
```

and add `myagent.Integration` to the list in `internal/cli/agents.go`. `tmux-agentizer install myagent` and `tmux-agentizer hook myagent` work from then on, `uninstall` and `doctor` pick it up as well.

## Test it

Unit tests, as in `claude_test.go`, or `pi_test.go` for a plugin, which runs the plugin itself with a stand-in for the agent:

- a table of sample events and the update each one should produce
- install into a temp directory that already has foreign settings, check they survive, then uninstall and compare the file byte for byte

Once the agent is in the list, `TestInstallRoundTrip` in `internal/cli` runs it without any code from you: uninstall on nothing, install, install again, `missing`, uninstall, all in an empty home. It does not know your file format, so the test with foreign settings stays yours.

Then run the real agent. This is the part that finds the surprises. Watch what lands on the pane while you use it:

```sh
while sleep 0.5; do clear; tmux show-options -p -t %13 | grep @agentizer; done
```

Walk through at least: start, a prompt, a question the agent asks you, answering it, finishing, quitting.

The hook itself never prints and never fails. To see what it received and what it made of it, start the agent with `TMUX_AGENTIZER_DEBUG=/tmp/agentizer.log` set and read that file.

## Before you open a pull request

- [ ] `make test` and `make lint` pass
- [ ] sample events from the real agent are in the tests
- [ ] install twice changes nothing, uninstall restores the file. `TestInstallRoundTrip` runs the basics of that for every listed agent in an empty home, a test with a configuration that has other content in it is yours to add
- [ ] you ran the walk-through above against the real agent, and say in the pull request which version
- [ ] the agent's row in the README table and its section in [agents.md](agents.md) say what is covered and what is not

Not every box has to be ticked for a first draft. A translation that covers working and done is already worth a pull request, and so is an issue with the recorded events.
