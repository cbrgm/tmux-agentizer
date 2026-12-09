// Package cli implements the tmux-agentizer command line.
package cli

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/cbrgm/tmux-agentizer/internal/agent"
	"github.com/cbrgm/tmux-agentizer/internal/tmux"
)

const usage = `tmux-agentizer shows the coding agents running in your tmux panes.

Usage:
  tmux-agentizer                        open the dashboard, same as dashboard
  tmux-agentizer help                   print this
  tmux-agentizer setup                  register keys and hooks, call it from tmux.conf
  tmux-agentizer install AGENT          add the hooks to an agent's configuration, e.g. install claude
  tmux-agentizer uninstall [AGENT]      remove an agent's hooks, or without AGENT everything
  tmux-agentizer dashboard              list the agents and keep the list open, enter jumps to one
  tmux-agentizer pick                   the same list for a popup: closes after the jump
                                        both take --no-preview to start with the list only
  tmux-agentizer next                   jump to the agent that has waited longest
  tmux-agentizer list [--tree|--json]   print all agents, flat, by session or as JSON
                                        --pane ID prints only the agent in that pane
  tmux-agentizer send [--force] PANE    type stdin into an agent and submit it
  tmux-agentizer report [flags] STATE   set the state of a pane: working, blocked, error, done, idle, clear
  tmux-agentizer mark PANE              flip a finished agent between read (idle) and unread (done)
  tmux-agentizer hook AGENT             read a hook event of that agent from stdin, e.g. hook claude
  tmux-agentizer doctor                 check the setup and say what to fix
  tmux-agentizer version                print the version

Plumbing, called by the tmux hooks that setup registers:
  tmux-agentizer seen PANE
  tmux-agentizer jump PANE
  tmux-agentizer notify PANE STATE SINCE
  tmux-agentizer refresh

send exits 2 when the agent is busy, 3 when it is blocked, 4 when delivery is unconfirmed.
`

const (
	exitError       = 1
	exitBusy        = 2
	exitBlocked     = 3
	exitUnconfirmed = 4
)

type app struct {
	version string
	store   agent.Store
	stdin   io.Reader
	stdout  io.Writer
	stderr  io.Writer
}

func Run(args []string, stdin io.Reader, stdout, stderr io.Writer, version string) int {
	self, _ := os.Executable()
	a := app{version: version, store: agent.Store{Tmux: tmux.Exec, Known: detectors(), Self: self}, stdin: stdin, stdout: stdout, stderr: stderr}
	err := a.run(args)
	if err == nil || errors.Is(err, flag.ErrHelp) {
		return 0
	}
	say(stderr, "tmux-agentizer: %v\n", err)
	switch {
	case errors.Is(err, agent.ErrBusy):
		return exitBusy
	case errors.Is(err, agent.ErrBlocked):
		return exitBlocked
	case errors.Is(err, agent.ErrUnconfirmed):
		return exitUnconfirmed
	default:
		return exitError
	}
}

// say prints a message for the person at the terminal. A failed write to
// their terminal leaves nothing useful to do, so the error is dropped here.
func say(w io.Writer, format string, args ...any) {
	_, _ = fmt.Fprintf(w, format, args...)
}

func (a app) run(args []string) error {
	// Without a command, and with flags only, it is the dashboard.
	if len(args) == 0 || (strings.HasPrefix(args[0], "-") && !slices.Contains(globalFlags, args[0])) {
		args = append([]string{"dashboard"}, args...)
	}
	run, ok := a.commands()[args[0]]
	if !ok {
		return fmt.Errorf("unknown command %q, see tmux-agentizer help", args[0])
	}
	return run(args[1:])
}

var globalFlags = []string{"-h", "--help", "--version"}

func (a app) commands() map[string]func(args []string) error {
	help := func([]string) error {
		say(a.stdout, "%s", usage)
		return nil
	}
	version := func([]string) error {
		say(a.stdout, "tmux-agentizer %s\n", a.version)
		return nil
	}
	return map[string]func([]string) error{
		"dashboard": a.dashboard,
		"pick":      a.pick,
		"list":      a.list,
		"send":      a.send,
		"report":    a.report,
		"install":   a.install,
		"uninstall": a.uninstall,
		"setup":     func([]string) error { return a.setup() },
		"doctor":    func([]string) error { return a.doctor() },
		"next":      func([]string) error { return a.next() },
		"refresh":   func([]string) error { return fromHook("refresh", a.store.Refresh()) },
		"seen":      onPane("seen", func(pane string) error { return fromHook("seen "+pane, a.store.Seen(pane)) }),
		"jump":      onPane("jump", a.jump),
		"mark":      onPane("mark", a.store.Mark),
		"notify":    a.notify,
		"hook": func(args []string) error {
			a.hook(args)
			return nil
		},
		"version":   version,
		"--version": version,
		"help":      help,
		"-h":        help,
		"--help":    help,
	}
}

// fromHook is for what tmux hooks run. A failure there would pop up as a
// message in the middle of the user's tmux, for example when the pane is
// already gone, so it only goes to the debug log.
func fromHook(what string, err error) error {
	if err != nil {
		debugf("%s: %v", what, err)
	}
	return nil
}

// onPane wraps a command that takes exactly one pane id.
func onPane(name string, run func(pane string) error) func([]string) error {
	return func(args []string) error {
		if len(args) != 1 {
			return fmt.Errorf("usage: tmux-agentizer %s PANE", name)
		}
		return run(args[0])
	}
}

func (a app) flags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	// The flag package would print a parse error itself, and Run prints it
	// again. Only the list of flags comes from here.
	fs.SetOutput(io.Discard)
	fs.Usage = func() {
		say(a.stderr, "Flags of %s:\n", name)
		fs.SetOutput(a.stderr)
		fs.PrintDefaults()
		fs.SetOutput(io.Discard)
	}
	return fs
}

type listing struct {
	Version int           `json:"version"`
	Agents  []agent.Agent `json:"agents"`
}

func (a app) list(args []string) error {
	fs := a.flags("list")
	asJSON := fs.Bool("json", false, "print JSON")
	color := fs.Bool("color", false, "print ANSI colors")
	tree := fs.Bool("tree", false, "group agents by session")
	filter := fs.String("filter", "", "only agents whose row contains this text")
	pane := fs.String("pane", "", "only the agent in this pane, by pane id")
	if err := fs.Parse(args); err != nil {
		return err
	}
	agents, err := a.store.List()
	if err != nil {
		return err
	}
	agents = slices.DeleteFunc(agents, func(ag agent.Agent) bool {
		return !ag.Matches(*filter) || (*pane != "" && ag.Pane != *pane)
	})
	if *asJSON {
		if err := json.MarshalWrite(a.stdout, listing{Version: 1, Agents: agents}, jsontext.WithIndent("  ")); err != nil {
			return err
		}
		_, err := fmt.Fprintln(a.stdout)
		return err
	}
	text := render(agents, *color, time.Now())
	if *tree {
		text = renderTree(agents, *color, time.Now())
	}
	_, err = io.WriteString(a.stdout, text)
	return err
}

func (a app) send(args []string) error {
	fs := a.flags("send")
	force := fs.Bool("force", false, "type even when the agent does not report that it is ready")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("usage: tmux-agentizer send [--force] PANE < text")
	}
	text, err := io.ReadAll(a.stdin)
	if err != nil {
		return err
	}
	return a.store.Send(fs.Arg(0), string(text), *force)
}

func (a app) report(args []string) error {
	fs := a.flags("report")
	pane := fs.String("pane", "", "pane id, defaults to $TMUX_PANE")
	name := fs.String("agent", "", "agent name shown in the list")
	subject := fs.String("subject", "", "what the agent is working on")
	reason := fs.String("reason", "", "what the agent is blocked on, or the error it stopped with")
	result := fs.String("result", "", "what the agent said when it finished")
	mode := fs.String("mode", "", "how the agent may act, e.g. plan or bypass")
	path := fs.String("path", "", "the directory the agent works in, if not the pane's")
	session := fs.String("session", "", "id of the agent session, keeps a nested agent from speaking for the pane")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return errors.New("usage: tmux-agentizer report [flags] STATE")
	}
	target := cmp.Or(*pane, os.Getenv("TMUX_PANE"))
	if target == "" {
		return errors.New("no pane: run inside tmux or pass --pane")
	}
	update := agent.Update{Name: *name, Subject: *subject, Reason: *reason, Result: *result, Mode: *mode, Path: *path, Session: *session}
	if fs.Arg(0) == "clear" {
		update.Clear = true
		return a.store.Report(target, update)
	}
	state, err := agent.ParseState(fs.Arg(0))
	if err != nil {
		return err
	}
	update.State = state
	return a.store.Report(target, update)
}
