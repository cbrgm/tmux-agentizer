package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/cbrgm/tmux-agentizer/internal/agent"
)

// hook never fails and never prints: agents treat hook output and exit
// codes as instructions. What happened goes to the debug log instead.
func (a app) hook(args []string) {
	pane := os.Getenv("TMUX_PANE")
	if len(args) != 1 {
		debugf("hook %v: no agent given", args)
		return
	}
	in, ok := lookupAgent(args[0])
	if !ok {
		debugf("hook %s in %s: unknown agent", args[0], pane)
		return
	}
	payload, err := io.ReadAll(a.stdin)
	if err != nil {
		debugf("hook %s in %s: reading the event: %v", in.Name, pane, err)
		return
	}
	update, ok := in.Translate(payload)
	if !ok {
		debugf("hook %s in %s: ignored %s", in.Name, pane, excerpt(payload))
		return
	}
	if in.Hooks.Detached {
		pane = a.store.Locate(in.Name, update.Path, pane)
	}
	if pane == "" {
		debugf("hook %s: not in a tmux pane, or no single pane runs it in %q", in.Name, update.Path)
		return
	}
	err = a.store.Report(pane, update)
	debugf("hook %s in %s: %+v err=%v from %s", in.Name, pane, update, err, excerpt(payload))
}

// notify is what tmux runs a moment after an agent changed state.
func (a app) notify(args []string) error {
	if len(args) != 3 {
		return errors.New("usage: tmux-agentizer notify PANE STATE SINCE")
	}
	since, err := strconv.ParseInt(args[2], 10, 64)
	if err != nil {
		return fmt.Errorf("since: %w", err)
	}
	return fromHook("notify "+args[0], a.store.Notify(args[0], agent.State(args[1]), since))
}

const (
	debugEnv   = "TMUX_AGENTIZER_DEBUG"
	excerptLen = 200
)

// debugf appends a line to the file named by $TMUX_AGENTIZER_DEBUG. Hooks
// stay silent by design, this is the way to see what they did.
func debugf(format string, args ...any) {
	path := os.Getenv(debugEnv)
	if path == "" {
		return
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	say(f, "%s "+format+"\n", append([]any{time.Now().Format(time.RFC3339)}, args...)...)
}

func excerpt(payload []byte) string {
	text := strings.Join(strings.Fields(string(payload)), " ")
	if len(text) > excerptLen {
		text = text[:excerptLen] + "…"
	}
	return text
}

func (a app) install(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: tmux-agentizer install AGENT")
	}
	in, ok := lookupAgent(args[0])
	if !ok {
		return fmt.Errorf("unknown agent %q", args[0])
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	path, err := in.Install(binaryName(self))
	if err != nil {
		return fmt.Errorf("%s: %w", in.Name, err)
	}
	say(a.stdout, "%s hooks are in %s\nRestart running %s sessions to pick them up.\n", in.Name, path, in.Name)
	if in.Hooks.Note != "" {
		say(a.stdout, "%s\n", in.Hooks.Note)
	}
	return nil
}

// binaryName is how an agent should call us: the bare command name when
// that finds this binary on PATH, which keeps a shared agent configuration
// portable, and the full path otherwise.
func binaryName(self string) string {
	if found, err := exec.LookPath(filepath.Base(self)); err == nil {
		a, errA := os.Stat(found)
		b, errB := os.Stat(self)
		if errA == nil && errB == nil && os.SameFile(a, b) {
			return filepath.Base(self)
		}
	}
	return self
}

func (a app) uninstall(args []string) error {
	if len(args) > 1 {
		return errors.New("usage: tmux-agentizer uninstall [AGENT]")
	}
	if len(args) == 1 {
		in, ok := lookupAgent(args[0])
		if !ok {
			return fmt.Errorf("unknown agent %q", args[0])
		}
		path, err := in.Uninstall()
		if err != nil {
			return fmt.Errorf("%s: %w", in.Name, err)
		}
		say(a.stdout, "%s hooks removed from %s\n", in.Name, path)
		return nil
	}

	var errs []error
	for _, in := range agents {
		if !in.HasHooks() {
			continue
		}
		path, err := in.Uninstall()
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", in.Name, err))
			continue
		}
		say(a.stdout, "%s hooks removed from %s\n", in.Name, path)
	}
	if err := a.teardown(); err != nil {
		say(a.stdout, "tmux not cleaned, is it running? (%v)\n", err)
	} else {
		say(a.stdout, "keys, hooks and agent state removed from the running tmux\n")
	}
	self, _ := os.Executable()
	say(a.stdout, "\nLeft for you:\n  - remove the tmux-agentizer lines from your tmux.conf\n  - rm %s\n", self)
	return errors.Join(errs...)
}
