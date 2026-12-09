package cli

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/cbrgm/tmux-agentizer/internal/agent"
	"github.com/cbrgm/tmux-agentizer/internal/tmux"
)

// pick opens the list, jumps to the chosen agent and ends.
func (a app) pick(args []string) error {
	preview, err := a.previewFlag("pick", args)
	if err != nil {
		return err
	}
	out, err := a.runPicker(false, preview)
	if err != nil {
		return err
	}
	pane, _, _ := strings.Cut(out, "\t")
	return a.jump(pane)
}

// dashboard keeps the list open: a choice jumps to the agent while the list
// keeps running in its pane, until it is quit.
func (a app) dashboard(args []string) error {
	preview, err := a.previewFlag("dashboard", args)
	if err != nil {
		return err
	}
	_, err = a.runPicker(true, preview)
	return err
}

func (a app) previewFlag(name string, args []string) (bool, error) {
	fs := a.flags(name)
	hide := fs.Bool("no-preview", false, "start with the live preview hidden, tab shows it")
	err := fs.Parse(args)
	return !*hide, err
}

func (a app) runPicker(keep, preview bool) (string, error) {
	if os.Getenv("TMUX") == "" {
		return "", errors.New("the dashboard runs inside tmux, see tmux-agentizer help for everything else")
	}
	if _, err := exec.LookPath("fzf"); err != nil {
		return "", errors.New("the picker needs fzf, use list and next without it")
	}
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	agents, err := a.store.List()
	if err != nil {
		return "", err
	}

	var leave []string
	if keep {
		leave = a.paneKeys()
	}
	fzf := exec.Command("fzf", pickerOptions(tmux.ShellQuote(self), keep, preview, leave)...)
	fzf.Stdin = strings.NewReader(renderTree(agents, true, time.Now()))
	fzf.Stderr = os.Stderr
	out, err := fzf.Output()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		switch exit.ExitCode() {
		case fzfNoMatch, fzfAborted:
			return "", nil
		case fzfUsage:
			return "", errors.New("fzf rejected the picker options, it is probably too old (tested with 0.75)")
		}
	}
	return string(out), err
}

// reload is how often the list refreshes, in seconds.
const reload = "2"

const (
	fzfNoMatch = 1
	fzfUsage   = 2
	fzfAborted = 130
)

const (
	pickHelp      = "type to filter · ↑/↓ move · enter jump · tab preview · ctrl-r read/unread · esc close"
	dashboardHelp = "type to filter · ↑/↓ move · enter jump · tab preview · ctrl-r read/unread · esc clear · ctrl-c quit"
)

var leaveBinds = map[string]string{
	"ctrl-h": "execute-silent(tmux select-pane -L)",
	"ctrl-l": "execute-silent(tmux select-pane -R)",
	// The titles are row 1, so the list starts at row 2.
	"ctrl-j": `transform:[ "$FZF_POS" -ge "$FZF_MATCH_COUNT" ] && echo "execute-silent(tmux select-pane -D)" || echo down`,
	"ctrl-k": `transform:[ "$FZF_POS" -le 2 ] && echo "execute-silent(tmux select-pane -U)" || echo up`,
}

// paneKeys lists which of ctrl-h, j, k and l the user's tmux binds to
// switching panes, as fzf names them. Only those are taken over, so a setup
// without such bindings keeps what fzf does with the keys.
func (a app) paneKeys() []string {
	bound, _ := a.store.Tmux.Run("list-keys", "-T", "root")
	return paneKeys(bound)
}

// paneKeys reads the output of list-keys -T root. The key is the word after
// the table name, wherever flags such as -r put that.
func paneKeys(bound string) []string {
	var keys []string
	for line := range strings.SplitSeq(bound, "\n") {
		f := strings.Fields(line)
		i := slices.Index(f, "root")
		if i < 0 || i+1 >= len(f) || !strings.Contains(line, "select-pane") {
			continue
		}
		if key := "ctrl-" + strings.ToLower(strings.TrimPrefix(f[i+1], "C-")); leaveBinds[key] != "" {
			keys = append(keys, key)
		}
	}
	return keys
}

// pickerOptions sets up the list like any other fzf popup: typing filters,
// the arrow keys or ctrl-j and ctrl-k move. Many tmux setups switch panes on
// ctrl-h, j, k and l and pass those keys on to fzf, as they do for vim,
// which would lock the user into the dashboard's pane. So for the keys in
// leave, see paneKeys, the dashboard leaves its pane itself: on ctrl-h and
// ctrl-l at once, on ctrl-j and ctrl-k once the cursor is on the last or
// first agent. The column titles are an ordinary first row, so
// they sit directly above the agents, and the focus binding keeps the cursor
// off them.
//
// A border carries one label only. The key hints take the bottom border of
// the list, so the panel is named by the prompt above it.
//
// fzf's own matching is off. It would filter row by row and tear the tree
// apart, so the query goes to list --filter, which drops agents and keeps
// the session line of those that remain.
//
// With keep the list is a dashboard: enter jumps without ending fzf, escape
// only clears the filter, and a pane too short for it drops the preview.
// Tab shows and hides the preview, preview says how it starts.
func pickerOptions(self string, keep, preview bool, leave []string) []string {
	tree := self + " list --color --tree --filter "
	help, window := pickHelp, "down,65%,noinfo"
	if keep {
		help, window = dashboardHelp, "down,65%,noinfo,<8(hidden)"
	}
	if !preview {
		window = "down,65%,noinfo,hidden"
	}
	opts := []string{
		"--ansi", "--disabled", "--layout=reverse", "--delimiter", "\t", "--with-nth", "2..",
		"--info=hidden", "--highlight-line", "--gutter", " ", "--prompt", "agents> ",
		"--list-border", "--list-label", " " + help + " ", "--list-label-pos", "3:bottom",
		"--preview-label", " live ", "--preview-label-pos", "3",
		"--color", "list-label:bright-black:dim",
		"--preview", "case {1} in %*) tmux capture-pane -ep -t {1} | tail -n \"$FZF_PREVIEW_LINES\" ;; *) echo 'no agent matches' ;; esac",
		"--preview-window", window,
		"--bind", "focus:transform:[ {1} = " + titlesID + " ] && echo down",
		"--bind", "load:reload-sync(sleep " + reload + "; " + tree + `"$FZF_QUERY")`,
		"--bind", "change:reload(" + tree + "{q})",
		"--bind", "tab:toggle-preview",
		"--bind", "ctrl-r:execute-silent(" + self + " mark {1})+reload(" + tree + "{q})",
	}
	if keep {
		jump := "execute-silent(" + self + " jump {1})"
		opts = append(opts, "--bind", "enter:"+jump+",esc:clear-query")
		for _, key := range leave {
			opts = append(opts, "--bind", key+":"+leaveBinds[key])
		}
	}
	return opts
}

func (a app) next() error {
	agents, err := a.store.List()
	if err != nil {
		return err
	}
	here, _ := a.store.Tmux.Run("display-message", "-p", "#{pane_id}")
	pane := nextWaiting(agents, here)
	if pane == "" {
		_, err := a.store.Tmux.Run("display-message", "no other agent is waiting")
		return err
	}
	return a.jump(pane)
}

// nextWaiting is the waiting agent after the pane the user is in, in list
// order and around the end. An agent they chose not to answer yet must not
// keep the key from reaching the others.
func nextWaiting(agents []agent.Agent, here string) string {
	start := slices.IndexFunc(agents, func(a agent.Agent) bool { return a.Pane == here }) + 1
	for i := range agents {
		if a := agents[(start+i)%len(agents)]; a.Waiting() && a.Pane != here {
			return a.Pane
		}
	}
	return ""
}

// jump ignores anything that is not a pane id, such as the titles row.
func (a app) jump(pane string) error {
	if !strings.HasPrefix(pane, "%") {
		return nil
	}
	_, err := a.store.Tmux.Run(tmux.Chain(
		[]string{"select-window", "-t", pane},
		[]string{"select-pane", "-t", pane},
		[]string{"switch-client", "-t", pane},
	)...)
	if err != nil {
		return fmt.Errorf("jump to %s: %w", pane, err)
	}
	return nil
}
