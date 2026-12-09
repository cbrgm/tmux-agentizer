package cli

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/cbrgm/tmux-agentizer/internal/agent"
)

// Popups came with tmux 3.2.
const minTmuxMajor, minTmuxMinor = 3, 2

type finding struct {
	ok   bool
	text string
	fix  string
}

// doctor checks everything the tool depends on and says how to repair what
// is missing. It is the answer to "my agent does not show up".
func (a app) doctor() error {
	findings := []finding{checkTmux(), checkFzf()}
	if os.Getenv("TMUX") == "" {
		findings = append(findings, finding{text: "not inside tmux, so keys, hooks and agents were not checked", fix: "run tmux-agentizer doctor in a tmux pane"})
	} else {
		findings = append(findings, a.checkSetup()...)
		findings = append(findings, a.checkAgents())
	}
	findings = append(findings, checkIntegrations()...)

	failed := 0
	for _, f := range findings {
		mark := "ok"
		if !f.ok {
			mark = "!!"
			failed++
		}
		say(a.stdout, "%s  %s\n", mark, f.text)
		if !f.ok && f.fix != "" {
			say(a.stdout, "    -> %s\n", f.fix)
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d checks need attention", failed, len(findings))
	}
	return nil
}

func checkTmux() finding {
	out, err := exec.Command("tmux", "-V").Output()
	if err != nil {
		return finding{text: "tmux not found", fix: "install tmux"}
	}
	return tmuxFinding(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(out)), "tmux")))
}

// tmuxFinding judges a version such as "3.4" or "3.10a". The parts are
// numbers of their own: 3.10 is newer than 3.2.
func tmuxFinding(version string) finding {
	first, second, _ := strings.Cut(strings.TrimRight(version, "abcdefghijklmnopqrstuvwxyz"), ".")
	major, errMajor := strconv.Atoi(first)
	minor, errMinor := strconv.Atoi(second)
	switch {
	case errMajor != nil || errMinor != nil:
		return finding{ok: true, text: "tmux " + version + " (cannot compare that version, popups need 3.2)"}
	case major < minTmuxMajor || (major == minTmuxMajor && minor < minTmuxMinor):
		return finding{text: "tmux " + version + " is too old for the popup", fix: "update tmux to 3.2 or newer, or bind the picker to a window or split"}
	}
	return finding{ok: true, text: "tmux " + version}
}

func checkFzf() finding {
	if _, err := exec.LookPath("fzf"); err != nil {
		return finding{text: "fzf not found, the picker and the dashboard need it", fix: "install fzf. list and next work without it"}
	}
	out, _ := exec.Command("fzf", "--version").Output()
	version, _, _ := strings.Cut(strings.TrimSpace(string(out)), " ")
	fzf := exec.Command("fzf", append(pickerOptions("true", true, true, []string{"ctrl-h", "ctrl-j", "ctrl-k", "ctrl-l"}), "--filter", "")...)
	fzf.Stdin = strings.NewReader("")
	if exit, ok := errors.AsType[*exec.ExitError](fzf.Run()); ok && exit.ExitCode() == fzfUsage {
		return finding{text: "fzf " + version + " does not accept the picker options", fix: "update fzf, tested with 0.75"}
	}
	return finding{ok: true, text: "fzf " + version + " accepts the picker options"}
}

func (a app) checkSetup() []finding {
	run := a.store.Tmux.Run
	const fix = "add run-shell '/path/to/tmux-agentizer setup' to tmux.conf and reload it"

	var keys []string
	wanted := 0
	for _, key := range []string{a.option(optPickKey, "A"), a.option(optNextKey, "N")} {
		if key == noKey {
			continue
		}
		wanted++
		if binding, _ := run("list-keys", "-T", "prefix", key); strings.Contains(binding, "tmux-agentizer") {
			keys = append(keys, "prefix "+key)
		}
	}
	bound := finding{ok: len(keys) == wanted, text: "keys bound: " + strings.Join(keys, ", "), fix: fix}
	switch {
	case wanted == 0:
		bound.text = "no key wanted, both are set to " + noKey
	case len(keys) == 0:
		bound.text = "no key is bound to tmux-agentizer"
	}

	session, _ := run("show-hooks", "-g")
	window, _ := run("show-hooks", "-gw")
	// Lines, not mentions: a plugin install has the name twice in its path.
	registered := 0
	for line := range strings.SplitSeq(session+"\n"+window, "\n") {
		if strings.Contains(line, "tmux-agentizer") {
			registered++
		}
	}
	want := len(seenHooks) + len(refreshHooks)
	hooks := finding{ok: registered >= want, text: fmt.Sprintf("%d of %d tmux hooks registered", registered, want), fix: fix}
	return []finding{bound, hooks}
}

func (a app) checkAgents() finding {
	agents, err := a.store.List()
	if err != nil {
		return finding{text: "cannot list agents: " + err.Error()}
	}
	unknown := 0
	for _, ag := range agents {
		if ag.State == agent.Unknown {
			unknown++
		}
	}
	text := fmt.Sprintf("%d agents listed", len(agents))
	if unknown > 0 {
		text += fmt.Sprintf(", %d of them without state (no hooks or wrapper, see docs/agents.md)", unknown)
	}
	return finding{ok: true, text: text}
}

// setUp reports whether the agent's configuration mentions us at all. If it
// does and something is missing, an install is incomplete or out of date.
func setUp(path string) bool {
	content, err := os.ReadFile(path)
	return err == nil && strings.Contains(string(content), "tmux-agentizer")
}

func checkIntegrations() []finding {
	var findings []finding
	for _, in := range agents {
		if !in.HasHooks() {
			continue
		}
		path, events, err := in.Missing()
		switch {
		case err != nil:
			findings = append(findings, finding{text: in.Name + ": cannot read " + path + ": " + err.Error()})
		case len(events) > 0 && !setUp(path):
			// An agent nobody set up is a choice, not a fault.
			findings = append(findings, finding{ok: true, text: in.Name + ": not set up, tmux-agentizer install " + in.Name + " does it"})
		case len(events) > 0:
			findings = append(findings, finding{
				text: fmt.Sprintf("%s: hooks missing in %s for %s", in.Name, path, strings.Join(events, ", ")),
				fix:  "tmux-agentizer install " + in.Name,
			})
		default:
			findings = append(findings, finding{ok: true, text: in.Name + ": hooks installed in " + path})
		}
	}
	return findings
}
