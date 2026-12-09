package cli

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/cbrgm/tmux-agentizer/internal/agent"
	"github.com/cbrgm/tmux-agentizer/internal/tmux"
)

// server is a private tmux server. $TMUX points at it, so the code under
// test never talks to the developer's own tmux.
type server struct {
	socket string
}

func startServer(t *testing.T) server {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	s := server{socket: fmt.Sprintf("agentizer-test-%d-%d", os.Getpid(), time.Now().UnixNano())}
	s.run(t, "new-session", "-d", "-x", "100", "-y", "30", "cat")
	t.Cleanup(func() { _ = exec.Command("tmux", "-L", s.socket, "kill-server").Run() })
	t.Setenv("TMUX", s.run(t, "display-message", "-p", "#{socket_path}")+",0,0")
	t.Setenv("TMUX_PANE", "")
	return s
}

func (s server) run(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command("tmux", append([]string{"-L", s.socket, "-f", "/dev/null"}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("tmux %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// attach connects a control-mode client, which needs no terminal, so the
// session counts as attached.
func (s server) attach(t *testing.T) {
	t.Helper()
	client := exec.Command("tmux", "-L", s.socket, "-C", "attach-session")
	stdin, err := client.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = stdin.Close()
		_ = client.Wait()
	})
}

// pane opens a window of its own for one subtest. tmux starts the command
// through a shell, so for a moment the pane still runs that shell: a pane
// that stands in for an agent is only returned once it runs its program.
func (s server) pane(t *testing.T, command string) string {
	t.Helper()
	id := s.run(t, "new-window", "-d", "-P", "-F", "#{pane_id}", command)
	t.Cleanup(func() { _ = exec.Command("tmux", "-L", s.socket, "kill-pane", "-t", id).Run() })
	if command == fakeAgent {
		eventually(t, "the pane runs "+command, func() bool {
			return s.run(t, "display-message", "-p", "-t", id, "#{pane_current_command}") == command
		})
	}
	return id
}

// fakeAgent stands in for an agent: a program that keeps the pane busy and
// echoes what is typed into it.
const fakeAgent = "cat"

func eventually(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !done(); time.Sleep(20 * time.Millisecond) {
		if time.Until(deadline) < 0 {
			t.Fatalf("timed out waiting until %s", what)
		}
	}
}

func find(t *testing.T, store agent.Store, pane string) (agent.Agent, bool) {
	t.Helper()
	agents, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(agents, func(a agent.Agent) bool { return a.Pane == pane })
	if i < 0 {
		return agent.Agent{}, false
	}
	return agents[i], true
}

func report(t *testing.T, store agent.Store, pane string, u agent.Update) {
	t.Helper()
	if err := store.Report(pane, u); err != nil {
		t.Fatal(err)
	}
}

func TestAgainstTmux(t *testing.T) {
	srv := startServer(t)
	store := agent.Store{Tmux: tmux.Exec}
	onScreen := regexp.MustCompile("hello agent")

	t.Run("setup registers keys and hooks", func(t *testing.T) {
		if _, err := store.Tmux.Run(setupCommands("/nonexistent/tmux-agentizer", "A", "N")...); err != nil {
			t.Fatalf("tmux rejected the setup commands: %v", err)
		}
		if hooks := srv.run(t, "show-hooks", "-g"); !strings.Contains(hooks, "seen #{pane_id}") {
			t.Fatalf("hook not registered:\n%s", hooks)
		}
	})

	t.Run("a report shows up in the list and the status line", func(t *testing.T) {
		pane := srv.pane(t, fakeAgent)
		report(t, store, pane, agent.Update{State: agent.Working, Name: "test", Subject: "-x fix; this;\tnow;"})
		got, ok := find(t, store, pane)
		if !ok || got.State != agent.Working || got.Name != "test" || got.Subject != "-x fix; this; now" {
			t.Fatalf("got %+v (found %v)", got, ok)
		}
		if status := srv.run(t, "show-option", "-gqv", "@agentizer-status"); !strings.Contains(status, "◐") {
			t.Fatalf("status summary is %q", status)
		}
	})

	t.Run("state on a pane whose agent exited is dropped", func(t *testing.T) {
		pane := srv.pane(t, "sh")
		report(t, store, pane, agent.Update{State: agent.Working})
		if got, ok := find(t, store, pane); ok {
			t.Fatalf("a pane back at its shell should not be listed, got %+v", got)
		}
	})

	t.Run("done turns idle once the pane is in front of a client", func(t *testing.T) {
		pane := srv.pane(t, fakeAgent)
		report(t, store, pane, agent.Update{State: agent.Working})
		report(t, store, pane, agent.Update{State: agent.Done})
		if err := store.Seen(pane); err != nil {
			t.Fatal(err)
		}
		if got, _ := find(t, store, pane); got.State != agent.Done {
			t.Fatalf("nobody is attached, so it must stay done, got %s", got.State)
		}

		srv.attach(t)
		srv.run(t, "select-window", "-t", pane)
		eventually(t, "the pane is visible to the attached client", func() bool {
			return srv.run(t, "display-message", "-p", "-t", pane, "#{&&:#{window_active},#{session_attached}}") == "1"
		})
		if err := store.Seen(pane); err != nil {
			t.Fatal(err)
		}
		if got, _ := find(t, store, pane); got.State != agent.Idle {
			t.Fatalf("got %s", got.State)
		}
	})

	t.Run("state on a dead pane is dropped", func(t *testing.T) {
		srv.run(t, "set-option", "-g", "remain-on-exit", "on")
		t.Cleanup(func() { srv.run(t, "set-option", "-g", "remain-on-exit", "off") })
		pane := srv.pane(t, "true")
		eventually(t, "the program has exited", func() bool {
			return srv.run(t, "display-message", "-p", "-t", pane, "#{pane_dead}") == "1"
		})
		report(t, store, pane, agent.Update{State: agent.Working})
		if got, ok := find(t, store, pane); ok {
			t.Fatalf("a dead pane should not be listed, got %+v", got)
		}
	})

	t.Run("clear removes the agent", func(t *testing.T) {
		pane := srv.pane(t, fakeAgent)
		report(t, store, pane, agent.Update{State: agent.Working})
		report(t, store, pane, agent.Update{Clear: true})
		if got, ok := find(t, store, pane); ok {
			t.Fatalf("clear left %+v", got)
		}
	})

	t.Run("list --json", func(t *testing.T) {
		pane := srv.pane(t, fakeAgent)
		report(t, store, pane, agent.Update{State: agent.Working})
		var out, errOut bytes.Buffer
		if code := Run([]string{"list", "--json"}, strings.NewReader(""), &out, &errOut, "test"); code != 0 {
			t.Fatalf("exited %d: %s", code, errOut.String())
		}
		var got listing
		if err := json.Unmarshal(out.Bytes(), &got); err != nil || got.Version != 1 {
			t.Fatalf("bad json (%v): %s", err, out.String())
		}
		if !slices.ContainsFunc(got.Agents, func(a agent.Agent) bool { return a.Pane == pane }) {
			t.Fatalf("pane %s is missing: %s", pane, out.String())
		}
	})

	t.Run("send types the text and submits it", func(t *testing.T) {
		if err := store.Send("%9999", "hello", true); !errors.Is(err, agent.ErrGone) {
			t.Fatalf("a missing pane should be reported as gone, got %v", err)
		}
		pane := srv.pane(t, fakeAgent)
		if err := store.Send(pane, "hello agent;\n", true); err != nil {
			t.Fatal(err)
		}
		eventually(t, "the text is typed and echoed back", func() bool {
			return strings.Count(srv.run(t, "capture-pane", "-p", "-t", pane), "hello agent;") == 2
		})
	})

	t.Run("an agent without hooks gets its state from the screen", func(t *testing.T) {
		pane := srv.pane(t, fakeAgent)
		srv.run(t, "send-keys", "-t", pane, "hello agent", "Enter")
		reading := agent.Store{Tmux: tmux.Exec, Known: map[string]agent.Detector{fakeAgent: {Working: onScreen}}}
		eventually(t, "the screen shows the agent working", func() bool {
			got, ok := find(t, reading, pane)
			return ok && got.Name == fakeAgent && got.State == agent.Working
		})
	})

	t.Run("a blocked agent whose screen shows work again is working", func(t *testing.T) {
		pane := srv.pane(t, fakeAgent)
		srv.run(t, "send-keys", "-t", pane, "hello agent", "Enter")
		report(t, store, pane, agent.Update{State: agent.Blocked, Name: fakeAgent})

		working := agent.Store{Tmux: tmux.Exec, Known: map[string]agent.Detector{fakeAgent: {Working: onScreen}}}
		eventually(t, "the screen overrides the blocked state", func() bool {
			got, _ := find(t, working, pane)
			return got.State == agent.Working
		})

		if err := working.Send(pane, "more", false); !errors.Is(err, agent.ErrBusy) {
			t.Fatalf("send should see what the list sees and call it busy, got %v", err)
		}

		prompt := agent.Detector{Working: onScreen, Blocked: regexp.MustCompile("hello")}
		stillAsking := agent.Store{Tmux: tmux.Exec, Known: map[string]agent.Detector{fakeAgent: prompt}}
		if got, _ := find(t, stillAsking, pane); got.State != agent.Blocked {
			t.Fatalf("a visible prompt must keep the agent blocked, got %s", got.State)
		}
		if err := stillAsking.Send(pane, "more", false); !errors.Is(err, agent.ErrBlocked) {
			t.Fatalf("a visible prompt must refuse input as blocked, got %v", err)
		}
	})

	t.Run("the notify command runs with the agent in its environment", func(t *testing.T) {
		pane := srv.pane(t, fakeAgent)
		note := filepath.Join(t.TempDir(), "note")
		srv.run(t, "set-option", "-g", "@agentizer-notify-command", `echo "$AGENT_STATE $AGENT_NAME $AGENT_TEXT" > `+note)
		report(t, store, pane, agent.Update{State: agent.Blocked, Name: "demo", Reason: "it's #1?"})
		eventually(t, "the notify command wrote its note", func() bool {
			got, _ := os.ReadFile(note)
			return strings.HasPrefix(string(got), "blocked demo demo in ") && strings.Contains(string(got), "it's #1?")
		})
	})

	t.Run("a pane shared by grouped sessions is listed once", func(t *testing.T) {
		pane := srv.pane(t, fakeAgent)
		report(t, store, pane, agent.Update{State: agent.Working})
		home := srv.run(t, "display-message", "-p", "-t", pane, "#{session_name}")
		srv.run(t, "new-session", "-d", "-t", home, "-s", "second-view")
		t.Cleanup(func() { srv.run(t, "kill-session", "-t", "second-view") })

		agents, err := store.List()
		if err != nil {
			t.Fatal(err)
		}
		rows := 0
		for _, a := range agents {
			if a.Pane == pane {
				rows++
			}
		}
		if rows != 1 {
			t.Fatalf("want the agent once, got %d rows", rows)
		}
	})

	t.Run("teardown leaves no trace", func(t *testing.T) {
		pane := srv.pane(t, fakeAgent)
		report(t, store, pane, agent.Update{State: agent.Working})
		if err := (app{store: store}).teardown(); err != nil {
			t.Fatal(err)
		}
		hooks := srv.run(t, "show-hooks", "-g")
		keys := srv.run(t, "list-keys", "-T", "prefix")
		options := srv.run(t, "show-options", "-p", "-t", pane)
		status := srv.run(t, "show-option", "-gqv", "@agentizer-status")
		if strings.Contains(hooks+keys, "tmux-agentizer") || strings.Contains(options, "@agentizer-") || status != "" {
			t.Fatalf("teardown left traces:\n%s", hooks+keys+options+status)
		}
	})
}

func TestRender(t *testing.T) {
	now := time.Unix(1000, 0)
	out := render([]agent.Agent{
		{Pane: "%1", Name: "claude", State: agent.Blocked, Since: now.Add(-2 * time.Minute), Target: "work:1.1", Branch: "main", Subject: "task", Reason: "allow go test?"},
		{Pane: "%22", Name: "codex", Mode: "bypass", State: agent.Unknown, Target: "play:2.1"},
	}, false, now)
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 3 {
		t.Fatalf("got %d lines:\n%s", len(lines), out)
	}
	if !strings.HasPrefix(lines[1], "%1\t● blocked") || !strings.HasSuffix(lines[1], "2m      allow go test?") {
		t.Fatalf("got %q", lines[1])
	}
	column := func(line, cell string) int {
		_, row, _ := strings.Cut(line, "\t")
		before, _, _ := strings.Cut(row, cell)
		return utf8.RuneCountInString(before)
	}
	if column(lines[1], "work:1.1") != column(lines[2], "play:2.1") || !slices.Contains(strings.Fields(lines[2]), "-") {
		t.Fatalf("columns are not aligned:\n%s", out)
	}
}

func TestRenderTree(t *testing.T) {
	now := time.Unix(1000, 0)
	agents := []agent.Agent{
		{Pane: "%3", Name: "claude", State: agent.Blocked, Session: "org/b", Window: "1.1"},
		{Pane: "%1", Name: "claude", State: agent.Done, Session: "org/a", Window: "1.1"},
		{Pane: "%4", Name: "codex", State: agent.Working, Session: "org/b", Window: "2.1"},
	}
	out := renderTree(agents, false, now)
	want := []string{
		"PANE\t   STATE       AGENT    WHERE   BRANCH   SINCE   TASK",
		"%3\torg/b",
		"%3\t├─ ● blocked   claude   1.1              -",
		"%4\t└─ ◐ working   codex    2.1              -",
		"%1\torg/a",
		"%1\t└─ ✓ done      claude   1.1              -",
	}
	if got := strings.Split(strings.TrimSpace(out), "\n"); !slices.Equal(got, want) {
		t.Fatalf("got:\n%s\nwant:\n%s", out, strings.Join(want, "\n"))
	}
}

func TestHookWritesDebugLog(t *testing.T) {
	log := filepath.Join(t.TempDir(), "debug.log")
	t.Setenv(debugEnv, log)
	t.Setenv("TMUX_PANE", "")

	var out, errOut bytes.Buffer
	if code := Run([]string{"hook", "claude"}, strings.NewReader(`{"hook_event_name":"Stop"}`), &out, &errOut, "test"); code != 0 {
		t.Fatalf("hook must never fail, exited %d", code)
	}
	if out.Len() != 0 || errOut.Len() != 0 {
		t.Fatalf("hook must never print, got %q %q", out.String(), errOut.String())
	}
	if got, _ := os.ReadFile(log); !strings.Contains(string(got), "not in a tmux pane") {
		t.Fatalf("debug log is %q", got)
	}
}

func TestNoArgumentsOpensTheDashboard(t *testing.T) {
	t.Setenv("TMUX", "")
	var out, errOut bytes.Buffer
	if code := Run(nil, strings.NewReader(""), &out, &errOut, "test"); code != exitError {
		t.Fatalf("outside tmux the dashboard cannot run, exited %d", code)
	}
	if !strings.Contains(errOut.String(), "inside tmux") || strings.Contains(errOut.String(), "Usage:") {
		t.Fatalf("want a short hint, not the usage, got %q", errOut.String())
	}

	errOut.Reset()
	if code := Run([]string{"bogus"}, strings.NewReader(""), &out, &errOut, "test"); code != exitError || strings.Contains(errOut.String(), "Usage:") {
		t.Fatalf("an unknown command should fail with one line, exited %d: %q", code, errOut.String())
	}
	errOut.Reset()
	Run([]string{"list", "--bogus"}, strings.NewReader(""), &out, &errOut, "test")
	if n := strings.Count(errOut.String(), "not defined"); n != 1 || !strings.Contains(errOut.String(), "-json") {
		t.Fatalf("an unknown flag should be named once, next to the flags there are, got %q", errOut.String())
	}
	if got := strings.Join(setupCommands("/bin/agentizer", noKey, "N"), " "); strings.Contains(got, "display-popup") || !strings.Contains(got, "bind-key N") {
		t.Fatalf("a key set to none should stay unbound, the other bound, got %q", got)
	}

	out.Reset()
	if code := Run([]string{"help"}, strings.NewReader(""), &out, &errOut, "test"); code != 0 || !strings.Contains(out.String(), "Usage:") {
		t.Fatalf("help should print the usage, exited %d: %q", code, out.String())
	}
}

// fzf checks its options before it does anything else, so running it over a
// fixed input catches an option or binding it no longer accepts.
func TestFzfAcceptsThePickerOptions(t *testing.T) {
	if _, err := exec.LookPath("fzf"); err != nil {
		t.Skip("fzf not installed")
	}
	for _, keep := range []bool{false, true} {
		for _, preview := range []bool{false, true} {
			fzf := exec.Command("fzf", append(pickerOptions("true", keep, preview, []string{"ctrl-h", "ctrl-j", "ctrl-k", "ctrl-l"}), "--filter", "")...)
			fzf.Stdin = strings.NewReader(titlesID + "\ttitles\n%1\trow\n")
			out, err := fzf.CombinedOutput()
			if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() == fzfUsage {
				t.Errorf("keep=%v preview=%v: fzf rejected the options: %s", keep, preview, out)
			}
		}
	}
}
