# Agents

What tmux-agentizer knows about each agent, and how to set it up.

| Agent | Status | What you get |
|---|---|---|
| [Claude Code](#claude-code) | supported, tested | working, blocked with the command it asks for, done, idle, the task and the branch it works on |
| [Codex](#codex) | experimental, untested | working, blocked with the command it asks for, done, idle and the task, once someone confirms it |
| [Gemini CLI](#gemini-cli) | listed only | shows up as `unknown` |
| [OpenCode](#opencode) | listed only | shows up as `unknown` |
| [Aider](#aider) | listed only | shows up as `unknown` |
| [Goose](#goose) | listed only | shows up as `unknown` |
| [Amp](#amp) | listed only | shows up as `unknown` |
| [Pi](#pi) | experimental, untested | working, blocked on a question, done with what it said, error, idle and the task, once someone confirms it |
| [anything else](#any-agent-the-wrapper) | wrapper | working while it runs |

**Help wanted.** I only have a subscription for Claude Code, so that is the only integration I can build and test myself. Every other row is waiting for someone who runs that agent. An integration is small, [docs/integrations.md](integrations.md) walks through it, and a pull request with one is very welcome. If you are not up for code, an issue with a sample of the agent's hook events or a copy of its screen while it works and while it asks for permission already helps a lot.

"Listed only" means the agent is recognized by its process name and appears in the list, but tmux-agentizer cannot tell whether it works or waits. The [wrapper](#any-agent-the-wrapper) improves that for any of them today.

## Claude Code

```sh
tmux-agentizer install claude
```

Adds one hook command to `~/.claude/settings.json` (or `$CLAUDE_CONFIG_DIR`) for the events it listens to. Nothing else in the file is touched. Run it again after updating tmux-agentizer, it only adds what is missing.

What is covered:

- **working**: from your prompt until the turn ends, including while background tasks of that turn still run
- **blocked**: the moment a permission question appears, with the tool and command, e.g. `Bash: npm test`
- **done**: the turn ended and you have not looked at the pane yet. After that it is **idle**. Both show the first line of what the agent said last
- **error**: the turn ended on an API error such as a rate limit, with the error text. It counts as waiting for you until the next turn
- **mode**: `plan`, `edits` or `bypass` next to the agent's name, when it is not the default
- **nested agents**: a pane belongs to one session. An agent that starts another one in the same pane, e.g. `claude -p` from a tool call, keeps its own state
- **branch**: read where the agent works, so it follows the agent into a worktree

Known gaps:

- Approving a permission is not reported by the agent. Until the tool finishes, the screen is checked to notice that it works again.
- An agent started over ssh or in a container from a pane is not seen.

Remove it with `tmux-agentizer uninstall claude`.

## Codex

```sh
tmux-agentizer install codex
```

**Experimental.** This was written from Codex's source code and its hook schemas, and tested against made-up events and a simulated setup. Nobody has run it with a real Codex yet. If you do, please open an issue and say what works.

It adds one hook command to `~/.codex/hooks.json` (or `$CODEX_HOME`) per event. Codex takes the same hook format as Claude Code, so the two share their code here.

Two things are different:

- **Codex has to trust the hook.** It asks once whether it may run a new or changed hook. Until you approve it there, nothing is reported.
- **A hook does not run in the agent's pane.** Codex usually keeps its sessions in a background server shared by all its terminals, so a hook cannot tell which pane it belongs to. tmux-agentizer looks for the pane that runs `codex` in the directory the event names. With exactly one, that pane gets the report. With two Codex sessions in the same directory it cannot tell them apart and drops the event. `codex --no-daemon` keeps the session in the pane and makes it exact.

Not covered: Codex has no event for an API error, so there is no `error` state, and it does not say that work goes on in the background after a turn. If Codex is started through a launcher that shows up in tmux as `node`, the pane is not found.

Remove it with `tmux-agentizer uninstall codex`.

## Gemini CLI

Listed as `unknown`. It has a hooks system in its settings file. Untested.

Wanted: an integration. Until then, use the [wrapper](#any-agent-the-wrapper).

## OpenCode

Listed as `unknown`. OpenCode has a plugin system with events, which other dashboards use for exact state. Untested.

Wanted: an integration. Until then, use the [wrapper](#any-agent-the-wrapper).

## Aider

Listed as `unknown`. Aider has no hook system that I know of, so this one would be screen patterns: two regular expressions, see [the screen level](integrations.md#screen).

Wanted: the two patterns. Until then, use the [wrapper](#any-agent-the-wrapper).

## Goose

Listed as `unknown`. Untested, I do not know what it offers for hooks.

Wanted: an integration or screen patterns. Until then, use the [wrapper](#any-agent-the-wrapper).

## Amp

Listed as `unknown`. Untested, I do not know what it offers for hooks.

Wanted: an integration or screen patterns. Until then, use the [wrapper](#any-agent-the-wrapper).

## Pi

```sh
tmux-agentizer install pi
```

**Experimental.** The extension was written from Pi's extension docs and type definitions, and tested by running it under Node with a stand-in for Pi that fires the events of a session. Nobody has loaded it in a real Pi yet. If you do, please open an issue and say what works.

Pi has no hook commands. It loads extensions, and install writes one: `~/.pi/agent/extensions/tmux-agentizer.ts` (or under `$PI_CODING_AGENT_DIR`). It is about sixty lines, listens to Pi's events and calls `tmux-agentizer report` for each. Read it before you use it, or take it as a starting point for your own: [`extension.ts`](../internal/integration/pi/extension.ts).

What it reports:

| Pi event | Reported |
|---|---|
| `session_start` | idle |
| `before_agent_start`, `agent_start` | working, with the prompt as the task |
| `ui_prompt_start` / `ui_prompt_end` | blocked with the question, then working again. Pi itself asks no permissions, this covers extensions that do |
| `agent_settled` | done with the first line of what Pi said, error with the message if the run failed, idle if you aborted it |
| `session_shutdown` on quit | clear |

A pane running Pi shows up once the extension has reported. Before that it does not: Pi is a Node program, so tmux does not know it by name.

Remove it with `tmux-agentizer uninstall pi`. A file at that path that install did not write is left alone.

## Any agent: the wrapper

Works for every program, with no integration. A shell function reports before the agent starts and clears when it exits:

```sh
codex() {
	tmux-agentizer report --agent codex --subject "$*" working
	command codex "$@"
	tmux-agentizer report clear
}
```

Put it in your shell's startup file, once per agent. The agent then shows as `working` for as long as it runs, with its arguments as the task, and disappears from the list when it exits.

It is coarse: the whole run counts as working, there is no blocked or done. If the agent can run a command on its own events, call `report` from there for the real thing:

```sh
tmux-agentizer report working
tmux-agentizer report --reason "wants to run the tests" blocked
tmux-agentizer report --result "all tests pass" done
```
