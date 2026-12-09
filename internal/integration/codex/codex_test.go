package codex

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cbrgm/tmux-agentizer/internal/agent"
)

// The payloads are built from the input schemas Codex generates for its
// hooks, not recorded from a running Codex.
func TestCodexEvents(t *testing.T) {
	const common = `"session_id":"s1","cwd":"/repo","model":"m","permission_mode":"default","transcript_path":null,"turn_id":"t1"`
	tests := []struct {
		payload string
		want    agent.Update
		ignored bool
	}{
		{payload: `{"hook_event_name":"SessionStart","source":"startup",` + common + `}`, want: agent.Update{State: agent.Idle}},
		{payload: `{"hook_event_name":"UserPromptSubmit","prompt":"fix the build",` + common + `}`, want: agent.Update{State: agent.Working, Subject: "fix the build"}},
		{payload: `{"hook_event_name":"PermissionRequest","tool_name":"shell","tool_input":{"command":"make deploy"},` + common + `}`, want: agent.Update{State: agent.Blocked, Reason: "shell: make deploy"}},
		{payload: `{"hook_event_name":"PostToolUse","tool_name":"shell","tool_input":{},"tool_response":{},"tool_use_id":"u1",` + common + `}`, want: agent.Update{State: agent.Working}},
		{payload: `{"hook_event_name":"Stop","last_assistant_message":"All tests pass.","stop_hook_active":false,` + common + `}`, want: agent.Update{State: agent.Done, Result: "All tests pass."}},
		{payload: `{"hook_event_name":"Interrupt",` + common + `}`, want: agent.Update{State: agent.Idle}},
		{payload: `{"hook_event_name":"SessionEnd","reason":"other","session_id":"s1","cwd":"/repo","transcript_path":null}`, want: agent.Update{Clear: true}},
		{payload: `{"hook_event_name":"PreCompact",` + common + `}`, ignored: true},
	}
	for _, tt := range tests {
		got, ok := Integration.Translate([]byte(tt.payload))
		if ok == tt.ignored {
			t.Errorf("%s: handled = %v", tt.payload, ok)
			continue
		}
		if tt.ignored {
			continue
		}
		tt.want.Name, tt.want.Session, tt.want.Path = "codex", "s1", "/repo"
		if !tt.want.Clear {
			tt.want.Mode = agent.DefaultMode
		}
		if got != tt.want {
			t.Errorf("%s:\n got %+v\nwant %+v", tt.payload, got, tt.want)
		}
	}
}

func TestCodexInstallsIntoItsHooksFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	path, err := Integration.Install("tmux-agentizer")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if path != filepath.Join(home, "hooks.json") || strings.Count(string(got), "tmux-agentizer hook codex") != len(events) {
		t.Fatalf("want one hook per event in hooks.json, got %s:\n%s", path, got)
	}
	if !Integration.Hooks.Detached {
		t.Fatal("codex hooks do not run in the pane, the pane has to be looked up")
	}
}
