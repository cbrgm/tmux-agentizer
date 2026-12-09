# tmux-agentizer

[![GitHub release](https://img.shields.io/github/release/cbrgm/tmux-agentizer.svg)](https://github.com/cbrgm/tmux-agentizer/releases/latest)
[![Go Version](https://img.shields.io/github/go-mod/go-version/cbrgm/tmux-agentizer)](https://github.com/cbrgm/tmux-agentizer/blob/main/go.mod)
[![License](https://img.shields.io/github/license/cbrgm/tmux-agentizer)](https://github.com/cbrgm/tmux-agentizer/blob/main/LICENSE)
[![go-lint-test](https://github.com/cbrgm/tmux-agentizer/actions/workflows/go-lint-test.yml/badge.svg)](https://github.com/cbrgm/tmux-agentizer/actions/workflows/go-lint-test.yml)

**Agent dashboard for tmux. Shows which coding agents run in which pane, what they are doing and which one is waiting for you.** `prefix A` opens it, enter jumps to the agent.

A thin layer on top of tmux: no daemon, no second multiplexer, all state kept in tmux itself. It is lightweight, a single binary written in Go with no dependencies beyond the standard library.

It started as a fix for my own workflow. Then I decided to make a project out of it.

![The picker: agents grouped by tmux session, with a live view of the selected pane](docs/demo.png)

Sessions where an agent needs you are on top, the lower half is a live view of the selected pane.

## Why

[Herdr](https://herdr.dev), [Orca](https://github.com/stablyai/orca) and [Rex](https://www.superlogical.com/rex/) give you this overview and a lot more. But each one is its own terminal or app, and your agents have to move in there. I want to keep tmux.

tmux already does the hard part: it keeps the terminals alive, splits them and lets you jump between them. What it does not know is what the agents inside are doing. tmux-agentizer adds only that, built from what tmux has (options, hooks, key bindings, a popup):

- Agents stay in the panes where you started them. Your sessions, keys and config stay as they are.
- No daemon. The binary runs when something happens and exits again.
- State is stored as tmux options on the pane -> `tmux show-options -p` shows it, your own formats can use it, closing the pane removes it.
- Agents report their own state through hooks, so it is exact and instant. Panes that only look like an agent still show up, as `unknown`.

### Scope

In scope:

- show which agents run where, what they do and which one waits for you
- jump to an agent, and to the one that has waited longest
- tell you when an agent needs you, through tmux or a command you set
- let scripts read that state and send a prompt to an agent that is ready for one

Out of scope, on purpose:

- starting agents, or managing panes, windows and layouts -> that is tmux
- bringing sessions back after a restart
- agents on other machines, in containers or sandboxes
- git worktrees, a sidebar that is always there, a phone app

If you want something from the second list, Herdr, Orca and Rex cover most of it between them. If tmux is where you work and all you miss is knowing what your agents are doing, this is enough.

## Install

Needs tmux (tested on 3.4 and 3.8, popups need 3.2+) and `fzf` for the picker.

**As a tmux plugin**, with [TPM](https://github.com/tmux-plugins/tpm):

```tmux
set -g @plugin 'cbrgm/tmux-agentizer'
```

On first start the plugin downloads the binary for your platform from the latest release with `curl` (`tmux-agentizer_<os>-<arch>`), checks it against the published `.sha256` and keeps it in the plugin directory. Updating the plugin (`prefix + U`) fetches the latest binary again. A `tmux-agentizer` on your `PATH` or in `~/go/bin` is used instead if there is one.

**Manually**, with Go:

```sh
go install github.com/cbrgm/tmux-agentizer/cmd/tmux-agentizer@latest
```

```tmux
run-shell '~/go/bin/tmux-agentizer setup'
```

The full path is needed since tmux does not know your shell `PATH`.

Either way, the counts for the status line are opt-in:

```tmux
set -ag status-right ' #{@agentizer-status}'
```

Then add the hooks for your agent, see [Agents](#agents) for what each one supports:

```sh
tmux-agentizer install claude
```

## Use

| Key | Does |
|---|---|
| `prefix A` | open the picker: agents grouped by session, live preview of the selected one below |
| `prefix N` | jump straight to the agent that has waited longest |

The session with the most urgent agent comes first, and Enter on a session line jumps to that agent.

Inside the picker, typing filters right away, like any fzf popup:

| Key | Does |
|---|---|
| type | filter by text. Agents that do not match drop out, the tree stays a tree |
| `↑` / `↓` or `ctrl-k` / `ctrl-j` | up / down |
| `enter` | jump to the agent |
| `tab` | show or hide the preview |
| `ctrl-r` | mark a finished agent read or unread, without jumping to it |
| `shift-up` / `shift-down` | scroll the preview |
| `esc` | close |

### Dashboard

The popup is for a quick look. To keep the list on screen, run `tmux-agentizer` without arguments in a pane, a split or a window of its own:

```tmux
bind-key D new-window -n agents 'tmux-agentizer'
```

Start it with `--no-preview` for the list only, which suits a narrow split. `tab` brings the preview back.

It is the same list, but it stays: enter jumps to the agent and the dashboard keeps running where you left it, `esc` clears the filter, `ctrl-c` quits. It is an ordinary program in a pane you opened, nothing runs when you close it. If your tmux switches panes on `ctrl-h/j/k/l`, in the style of vim-tmux-navigator, that keeps working from there: `ctrl-h` and `ctrl-l` switch to the pane left and right of it, `ctrl-j` and `ctrl-k` to the one below and above once the cursor is on the last or first agent.

### Keys, status line, scripts

Change the keys with `set -g @agentizer-pick-key` and `@agentizer-next-key` before the `setup` line. The value `none` leaves a key unbound, for a binding of your own such as `bind -n M-a display-popup -E 'tmux-agentizer pick'`.

If you added `#{@agentizer-status}` to your status line, it shows counts, e.g. `●1 ✓2 ◐1` for one blocked, two done, one working.

From scripts:

```sh
tmux-agentizer list          # flat, most urgent first
tmux-agentizer list --tree   # grouped by session, as in the picker
tmux-agentizer list --json
echo "CI failed on main, check the test job" | tmux-agentizer send %13
tmux-agentizer version
```

`tmux-agentizer help` lists all commands.

`send` only types when the agent is at rest (`idle`, `done` or `error`), then waits until it reports `working`. Exit codes: `2` busy, `3` blocked, `4` typed but unconfirmed (do not retry blindly). `--force` skips the check.

The JSON format, the exit codes and what scripts can rely on are in [docs/scripting.md](docs/scripting.md).

## Agents

| Agent | Status | Setup |
|---|---|---|
| Claude Code | supported: exact state, the command it asks for, task, branch | [`tmux-agentizer install claude`](docs/agents.md#claude-code) |
| Codex | experimental: built from its source, not yet run against a real Codex | [`tmux-agentizer install codex`](docs/agents.md#codex) |
| Gemini CLI | listed as `unknown` | [wanted](docs/agents.md#gemini-cli) |
| OpenCode | listed as `unknown` | [wanted](docs/agents.md#opencode) |
| Aider | listed as `unknown` | [wanted](docs/agents.md#aider) |
| Goose | listed as `unknown` | [wanted](docs/agents.md#goose) |
| Amp | listed as `unknown` | [wanted](docs/agents.md#amp) |
| Pi | experimental: an extension built from its docs, not yet run in a real Pi | [`tmux-agentizer install pi`](docs/agents.md#pi) |
| anything else | working while it runs | [a three-line shell wrapper](docs/agents.md#any-agent-the-wrapper) |

**Contributions are welcome here.** I only have a subscription for Claude Code, so that is the one integration I can build and test. If you run one of the others, an integration is a small file, [docs/integrations.md](docs/integrations.md) walks through it. Even an issue with a sample of the agent's hook events, or its screen while it works and while it asks for permission, gets it most of the way.

How state gets in:

- **Hooks.** `tmux-agentizer install AGENT` adds one command to the agent's configuration, the agent then pipes its events to `tmux-agentizer hook AGENT`. The command never prints and never fails, so it cannot disturb the agent. Only our own entries are added, the rest of the file keeps its order and content, and a file that does not parse is left alone. After an update, run `install` again: it only adds what is missing.
- **Screen.** For a session without hooks, and to notice that a question was answered (agents do not report that), the last lines of the pane are matched against a pattern per agent. This is a guess and breaks when an agent changes its interface, so hooks always win.
- **By hand.** Any program can call `tmux-agentizer report working`, `report done` or `report clear` from its pane. The wrapper in [docs/agents.md](docs/agents.md#any-agent-the-wrapper) does that around an agent.

If something does not work, `tmux-agentizer doctor` checks tmux, fzf, the keys, the tmux hooks and the agent hooks, and says what to fix.

If an agent with hooks still does not show up, set `TMUX_AGENTIZER_DEBUG=/tmp/agentizer.log` in the environment the agent starts from. The hook then writes one line per event to that file: what arrived and what it did with it.

## Notifications

When an agent you are not looking at becomes blocked, stops with an error or is done, every attached tmux client gets a message. It comes two seconds late on purpose: a question you answer at once, or a turn that resumes right away, stays quiet. For a desktop notification, set a command. It runs with `AGENT_NAME`, `AGENT_STATE`, `AGENT_TARGET`, `AGENT_PANE` and `AGENT_TEXT` in its environment:

```tmux
set -g @agentizer-notify-command 'osascript -e "display notification \"$AGENT_TEXT\" with title \"tmux-agentizer\""'
```

## Uninstall

```sh
tmux-agentizer uninstall
```

Removes the hooks from every agent configuration, unbinds the two keys (only if they still point at tmux-agentizer), removes the tmux hooks and wipes all agent state from the running tmux. Two things are left for you, and the command prints them: the lines in your `tmux.conf` and the binary itself.

`tmux-agentizer uninstall claude` removes only that agent's hooks.

## How it works

Each agent pane carries these tmux options:

| Option | Content |
|---|---|
| `@agentizer-agent` | `claude`, `codex`, ... |
| `@agentizer-state` | `working`, `blocked`, `error`, `done` or `idle` |
| `@agentizer-since` | when that state began, in seconds since the epoch |
| `@agentizer-subject` | the last prompt, shortened |
| `@agentizer-reason` | what it is blocked on, or the error it stopped with |
| `@agentizer-path` | the directory the agent works in, if it reports one |
| `@agentizer-result` | the first line of what the agent said when it finished |
| `@agentizer-mode` | how the agent may act, e.g. `plan` or `bypass`. `default` is stored but not shown |
| `@agentizer-session` | the id of the agent session the pane belongs to, so an agent started from inside it cannot overwrite its state |

They are plain values, so they work in your own tmux formats, for example a red dot in the pane border of a blocked agent:

```tmux
set -g pane-border-format '#{?#{==:#{@agentizer-state},blocked},#[fg=red]● ,}#{pane_index} #{@agentizer-agent}'
```

Hooks write them, everything else reads them with one `tmux list-panes` call. `done` turns into `idle` once you have looked at the pane.

A pane whose agent exited without saying so is cleaned up on the next refresh.

## Limits

- Only Claude Code is tested. Codex and Pi have untested integrations, for the others see [docs/agents.md](docs/agents.md). Integrations are welcome.
- An agent started over ssh or inside a container from a pane is not listed: its hooks run where tmux cannot be reached.
- State lives in the tmux server. After a tmux restart the list is empty until the agents report again, sessions are not resumed.
- `send` does not notice a half-typed draft in the agent's input box.
- Commands and prompts are shown in the list and in notifications. Common shapes of secrets (tokens, passwords, bearer headers, credentials in URLs) are replaced by `***` before anything is stored, but that is a best effort, not a guarantee.

## Development

```sh
make build   # bin/tmux-agentizer
make test
make lint
```

The tests start a private tmux server and never touch your own. `tmux-agentizer version` prints the version, revision and build date of a binary.

## License

Apache 2.0, see [LICENSE](LICENSE).
