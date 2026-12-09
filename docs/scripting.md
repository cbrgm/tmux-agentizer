# Building on tmux-agentizer

How to read agent state, change it and send input from your own scripts and tools.

There is no server and no socket. The interface is the command line, and underneath it plain tmux options on each pane.

## What you can rely on

- the commands and flags in `tmux-agentizer help`, except those listed there as plumbing
- the exit codes of `send`
- the fields of `list --json`, guarded by its `version`
- the names and values of the `@agentizer-*` options

The plain and `--tree` output of `list` is for people and changes freely. Until 1.0 anything on this list may still change in a minor release, and the release notes will say so.

## Read state

```sh
tmux-agentizer list --json
```

```json
{
  "version": 1,
  "agents": [
    {
      "pane": "%13",
      "agent": "claude",
      "state": "blocked",
      "since": "2026-12-08T15:07:36+01:00",
      "subject": "add coupon codes to the checkout",
      "reason": "Bash: npm test -- checkout",
      "session": "acme/webshop",
      "window": "1.1",
      "target": "acme/webshop:1.1",
      "path": "/home/me/src/acme/webshop",
      "branch": "feature/coupons"
    }
  ]
}
```

| Field | Content |
|---|---|
| `pane` | the tmux pane id. Use it for `send`, `report --pane` and any tmux command |
| `agent` | the agent's name |
| `state` | `blocked`, `error`, `done`, `working`, `idle` or `unknown` |
| `since` | when that state began. Missing for agents that never reported |
| `subject`, `reason` | the task and what it is blocked on. Missing when empty |
| `result` | the first line of what the agent said when it finished. Gone once it works again |
| `mode` | how the agent may act, e.g. `plan` or `bypass`. Missing for the default |
| `session`, `window` | the tmux session name, and the window and pane index in it, e.g. `1.2` |
| `target` | both as one tmux target, `session:window.pane` |
| `path`, `branch` | where the agent works, and the git branch there if any. The directory is the one the agent reports, e.g. a worktree it changed into, otherwise the pane's. A detached checkout shows its short commit id as branch |

Agents are sorted most urgent first: blocked, error, done, working, idle, unknown, and within a state the one that has been in it longest. `--filter TEXT` keeps only agents whose row contains the text, `--pane ID` only the agent in that pane.

`version` goes up when a field changes meaning or disappears. New fields can appear without a bump.

A pane id is only valid while the tmux server runs. After a tmux restart the ids are different.

### Straight from tmux

The JSON is built from options on the pane. A tool that already talks to tmux can read them without the binary:

```sh
tmux list-panes -a -f '#{@agentizer-state}' \
  -F '#{pane_id} #{@agentizer-agent} #{@agentizer-state} #{@agentizer-since}'
```

The option names are listed in the README. This way you only see agents that reported through hooks or `report`. State guessed from the screen is computed by `list` and never stored.

## Wait for a state

There is no wait command, poll the list:

```sh
wait_for() { # pane state...
	pane=$1; shift
	while :; do
		state=$(tmux-agentizer list --json --pane "$pane" | jq -r '.agents[0].state // "gone"')
		case " $* gone " in *" $state "*) echo "$state"; return ;; esac
		sleep 2
	done
}

wait_for %13 done blocked
```

## React to changes

For the two changes that usually matter, an agent becoming blocked or done while nobody looks at it, tmux-agentizer runs a command of yours:

```tmux
set -g @agentizer-notify-command '~/bin/on-agent-change'
```

It gets `AGENT_PANE`, `AGENT_NAME`, `AGENT_STATE`, `AGENT_TARGET` and `AGENT_TEXT` in its environment. Anything else needs polling.

## Send input

```sh
echo "CI failed on main, check the test job" | tmux-agentizer send %13
```

The text is pasted into the pane and submitted. `send` protects the agent from input at the wrong moment:

| Exit | Meaning | What to do |
|---|---|---|
| `0` | typed, and the agent started working | done |
| `2` | busy: the agent is working | retry later |
| `3` | blocked: the agent waits for an answer | retry later, a human has to answer first |
| `4` | unconfirmed: typed, but the agent did not start working within 5 seconds | do not send again, check by hand |
| `1` | anything else, e.g. the pane does not exist or reports no state | read the message on stderr |

Only an agent at rest gets the text: `idle`, `done` or `error`. `--force` skips all checks, including the one that keeps you from typing into a permission dialog, so use it for panes you control.

Not covered: `send` does not see a half-typed draft in the agent's input box. The text is appended to it.

## Write state

Agents without an integration, or your own long-running scripts, can show up in the list too:

```sh
tmux-agentizer report --agent nightly --subject "rebuild the index" working
tmux-agentizer report done
tmux-agentizer report clear
```

It marks the pane it runs in. From outside, name the pane with `--pane %13`. Flags come before the state.

More flags for what the list shows: `--reason` with `blocked` or `error`, `--result` with `done`, `--mode` and `--path`. `--session ID` names the agent session the report comes from: while one session works in a pane, reports from another are dropped.
