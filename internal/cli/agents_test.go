package cli

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/cbrgm/tmux-agentizer/internal/agent"
)

func TestAgents(t *testing.T) {
	claude, ok := lookupAgent("claude")
	if !ok || !claude.HasHooks() {
		t.Fatal("claude should be listed with hooks")
	}
	aider, ok := lookupAgent("aider")
	if _, listed := detectors()["aider"]; !ok || !listed {
		t.Fatal("aider should be listed")
	}
	if aider.HasHooks() {
		t.Fatal("aider has no integration yet")
	}
	if _, ok := aider.Translate([]byte(`{"hook_event_name":"Stop"}`)); ok {
		t.Fatal("an agent without hooks must not produce updates")
	}
	if _, err := aider.Install("x"); err == nil {
		t.Fatal("installing an agent without hooks should fail")
	}
	if _, ok := lookupAgent("nope"); ok {
		t.Fatal("unknown agent found")
	}
	if len(agents) != len(detectors()) {
		t.Fatal("every agent needs a distinct name")
	}
}

// A missing function would only show as a crash in the one command that
// needs it, so the list is checked up front.
func TestAgentsWithHooksAreComplete(t *testing.T) {
	for _, in := range agents {
		if in.Name == "" {
			t.Error("an agent without a name")
		}
		// Translate may be nil: an agent whose plugin calls report itself
		// has no events for us to translate.
		if h := in.Hooks; h != nil && (h.Install == nil || h.Uninstall == nil || h.Missing == nil) {
			t.Errorf("%s: an integration with hooks needs Install, Uninstall and Missing", in.Name)
		}
	}
}

// Every integration with hooks gets this for free: installed into an empty
// home, it is complete, a second install changes nothing, and uninstall
// takes all of it out again.
func TestInstallRoundTrip(t *testing.T) {
	for _, in := range agents {
		if !in.HasHooks() {
			continue
		}
		t.Run(in.Name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("CLAUDE_CONFIG_DIR", "")
			t.Setenv("CODEX_HOME", "")
			t.Setenv("PI_CODING_AGENT_DIR", "")

			if _, err := in.Uninstall(); err != nil {
				t.Fatalf("uninstall without a configuration: %v", err)
			}
			_, before, err := in.Missing()
			if err != nil || len(before) == 0 {
				t.Fatalf("nothing is installed yet, missing gave %v, %v", before, err)
			}
			path, err := in.Install("tmux-agentizer")
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(path, home) {
				t.Fatalf("install wrote to %s, outside the home it was given", path)
			}
			if _, missing, err := in.Missing(); err != nil || len(missing) != 0 {
				t.Fatalf("after install missing gave %v, %v", missing, err)
			}
			first, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := in.Install("tmux-agentizer"); err != nil {
				t.Fatal(err)
			}
			if second, _ := os.ReadFile(path); string(second) != string(first) {
				t.Fatalf("a second install changed the file:\n%s\n%s", first, second)
			}
			if _, err := in.Uninstall(); err != nil {
				t.Fatal(err)
			}
			if _, after, err := in.Missing(); err != nil || !slices.Equal(after, before) {
				t.Fatalf("after uninstall missing gave %v, %v, want %v", after, err, before)
			}
		})
	}
}

func TestNextWaitingSkipsWhereYouAre(t *testing.T) {
	agents := []agent.Agent{
		{Pane: "%1", State: agent.Blocked},
		{Pane: "%2", State: agent.Error},
		{Pane: "%3", State: agent.Working},
		{Pane: "%4", State: agent.Done},
	}
	for here, want := range map[string]string{"": "%1", "%9": "%1", "%1": "%2", "%2": "%4", "%4": "%1", "%3": "%4"} {
		if got := nextWaiting(agents, here); got != want {
			t.Errorf("from %q: got %q, want %q", here, got, want)
		}
	}
	if got := nextWaiting(agents[:1], "%1"); got != "" {
		t.Errorf("the only waiting agent is the one in front, got %q", got)
	}
	if got := nextWaiting(nil, "%1"); got != "" {
		t.Errorf("no agents, got %q", got)
	}
}

func TestPaneKeys(t *testing.T) {
	bound := strings.Join([]string{
		`bind-key    -T root C-h if-shell "is_vim" "send-keys C-h" "select-pane -L"`,
		`bind-key -r -T root C-j select-pane -D`,
		`bind-key    -T root C-k resize-pane -U`,
		`bind-key    -T root M-l select-pane -R`,
		`bind-key    -T root MouseDown1Pane select-pane -t =`,
	}, "\n")
	if got := paneKeys(bound); !slices.Equal(got, []string{"ctrl-h", "ctrl-j"}) {
		t.Fatalf("got %v", got)
	}
	if got := paneKeys(""); len(got) != 0 {
		t.Fatalf("no bindings, got %v", got)
	}
}

func TestTmuxVersion(t *testing.T) {
	for version, ok := range map[string]bool{"3.1c": false, "2.9": false, "3.2": true, "3.4a": true, "3.10": true, "4.0": true, "next-3.6": true} {
		if got := tmuxFinding(version).ok; got != ok {
			t.Errorf("tmux %s: ok = %v, want %v", version, got, ok)
		}
	}
}

// doctor must not fail for agents the user never set up, only for an
// install that is incomplete.
func TestDoctorIgnoresAgentsThatAreNotSetUp(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "")
	t.Setenv("PI_CODING_AGENT_DIR", "")
	for _, f := range checkIntegrations() {
		if !f.ok || !strings.Contains(f.text, "not set up") {
			t.Errorf("nothing is set up, got %+v", f)
		}
	}

	partial := `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"tmux-agentizer hook claude"}]}]}}`
	if err := os.MkdirAll(home+"/.claude", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(home+"/.claude/settings.json", []byte(partial), 0o600); err != nil {
		t.Fatal(err)
	}
	if f := checkIntegrations()[0]; f.ok || !strings.Contains(f.text, "hooks missing") {
		t.Errorf("an incomplete install should be reported, got %+v", f)
	}
}
