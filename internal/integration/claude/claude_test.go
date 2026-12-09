package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cbrgm/tmux-agentizer/internal/agent"
)

func TestClaude(t *testing.T) {
	claude := Integration
	tests := []struct {
		payload string
		want    agent.Update
		ok      bool
	}{
		{`{"hook_event_name":"SessionStart","source":"startup"}`, agent.Update{State: agent.Idle}, true},
		{`{"hook_event_name":"SessionStart","source":"compact"}`, agent.Update{}, false},
		{`{"hook_event_name":"UserPromptSubmit","prompt":"fix it","extra":{"a":1}}`, agent.Update{State: agent.Working, Subject: "fix it"}, true},
		{`{"hook_event_name":"UserPromptSubmit","prompt":"<task-notification> <task-id>b1</task-id>"}`, agent.Update{State: agent.Working}, true},
		{`{"hook_event_name":"PostToolUse","tool_name":"Bash"}`, agent.Update{State: agent.Working}, true},
		{`{"hook_event_name":"Notification","notification_type":"permission_prompt","message":"needs permission"}`, agent.Update{State: agent.Blocked, Reason: "needs permission", KeepReason: true}, true},
		{`{"hook_event_name":"PermissionRequest","tool_name":"Bash","tool_input":{"command":"npm test","description":"Run tests"}}`, agent.Update{State: agent.Blocked, Reason: "Bash: npm test"}, true},
		{`{"hook_event_name":"PermissionRequest","tool_name":"Edit","tool_input":{"file_path":"/src/a.go"}}`, agent.Update{State: agent.Blocked, Reason: "Edit: /src/a.go"}, true},
		{`{"hook_event_name":"PermissionRequest","tool_name":"mcp__x__y","tool_input":{}}`, agent.Update{State: agent.Blocked, Reason: "mcp__x__y"}, true},
		{`{"hook_event_name":"Stop","background_tasks":[{"id":"1","type":"shell","status":"running"}]}`, agent.Update{State: agent.Working}, true},
		{`{"hook_event_name":"Stop","background_tasks":[{"id":"1","type":"shell","status":"completed"}]}`, agent.Update{State: agent.Done}, true},
		{`{"hook_event_name":"Stop","background_tasks":[]}`, agent.Update{State: agent.Done}, true},
		{`{"hook_event_name":"Notification","notification_type":"idle_prompt"}`, agent.Update{State: agent.Done, From: agent.Working}, true},
		{`{"hook_event_name":"Notification","notification_type":"auth_success"}`, agent.Update{}, false},
		{`{"hook_event_name":"Stop"}`, agent.Update{State: agent.Done}, true},
		{`{"hook_event_name":"Stop","last_assistant_message":"\n## Done\n\nAll 12 tests pass."}`, agent.Update{State: agent.Done, Result: "All 12 tests pass."}, true},
		{`{"hook_event_name":"Stop","last_assistant_message":"# Summary\n"}`, agent.Update{State: agent.Done, Result: "Summary"}, true},
		{`{"hook_event_name":"Stop","last_assistant_message":"**Fixed.** The parser skips empty tags now.\nMore detail."}`, agent.Update{State: agent.Done, Result: "Fixed.** The parser skips empty tags now."}, true},
		{`{"hook_event_name":"Stop","permission_mode":"bypassPermissions"}`, agent.Update{State: agent.Done, Mode: "bypass"}, true},
		{`{"hook_event_name":"PostToolUse","permission_mode":"plan"}`, agent.Update{State: agent.Working, Mode: "plan"}, true},
		{`{"hook_event_name":"PostToolUse","permission_mode":"default"}`, agent.Update{State: agent.Working, Mode: "default"}, true},
		{`{"hook_event_name":"SessionEnd"}`, agent.Update{Clear: true}, true},
		{`{"hook_event_name":"SessionEnd","session_id":"abc"}`, agent.Update{Clear: true, Session: "abc"}, true},
		{`{"hook_event_name":"Stop","session_id":"abc"}`, agent.Update{State: agent.Done, Session: "abc"}, true},
		{`{"hook_event_name":"StopFailure","error":"rate_limit","error_details":"429 Too Many Requests","last_assistant_message":"API Error: Rate limit reached"}`, agent.Update{State: agent.Error, Reason: "API Error: Rate limit reached"}, true},
		{`{"hook_event_name":"StopFailure","error":"server_error"}`, agent.Update{State: agent.Error, Reason: "server_error"}, true},
		{`{"hook_event_name":"PreCompact"}`, agent.Update{}, false},
		{`not json`, agent.Update{}, false},
	}
	for _, tt := range tests {
		got, ok := claude.Translate([]byte(tt.payload))
		if ok {
			tt.want.Name = "claude"
		}
		if ok != tt.ok || (ok && got != tt.want) {
			t.Errorf("%s: got %+v ok=%v", tt.payload, got, ok)
		}
	}
}

func TestClaudeInstallKeepsForeignSettings(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	path := filepath.Join(dir, "settings.json")
	original := `{
  "model": "x",
  "hooks": {
    "Stop": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "say done"
          }
        ]
      }
    ]
  },
  "env": {
    "B": "1",
    "A": "2"
  }
}
`
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	claude := Integration

	for range 2 {
		if _, err := claude.Install("tmux-agentizer"); err != nil {
			t.Fatal(err)
		}
	}
	if _, events, err := claude.Missing(); err != nil || len(events) != 0 {
		t.Fatalf("after install nothing should be missing, got %v (%v)", events, err)
	}
	installed, _ := os.ReadFile(path)
	if n := strings.Count(string(installed), "tmux-agentizer hook claude"); n != len(events) {
		t.Fatalf("want one hook per event, got %d:\n%s", n, installed)
	}
	if !strings.Contains(string(installed), "say done") || strings.Index(string(installed), `"B"`) > strings.Index(string(installed), `"A"`) {
		t.Fatalf("foreign settings changed:\n%s", installed)
	}

	if _, err := claude.Uninstall(); err != nil {
		t.Fatal(err)
	}
	if restored, _ := os.ReadFile(path); string(restored) != original {
		t.Fatalf("uninstall did not restore the file:\n%s", restored)
	}
	if _, absent, err := claude.Missing(); err != nil || len(absent) != len(events) {
		t.Fatalf("after uninstall every event should be missing, got %v (%v)", absent, err)
	}
}

func TestClaudeInstallRefusesBrokenSettings(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	path := filepath.Join(dir, "settings.json")
	broken := "{ not json"
	if err := os.WriteFile(path, []byte(broken), 0o600); err != nil {
		t.Fatal(err)
	}
	claude := Integration
	if _, err := claude.Install("tmux-agentizer"); err == nil {
		t.Fatal("expected an error")
	}
	if got, _ := os.ReadFile(path); string(got) != broken {
		t.Fatal("a file that does not parse must stay untouched")
	}
}

func TestClaudeUninstallWithoutSettings(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	claude := Integration
	if _, err := claude.Uninstall(); err != nil {
		t.Fatal(err)
	}
}

func TestClaudeReportsItsWorkingDirectory(t *testing.T) {
	claude := Integration
	got, ok := claude.Translate([]byte(`{"hook_event_name":"PostToolUse","cwd":"/repo/worktrees/fix"}`))
	if !ok || got.Path != "/repo/worktrees/fix" {
		t.Fatalf("got %+v", got)
	}
	// The directory comes along with a session end too: it is how the pane
	// of an agent that runs its hooks elsewhere is found.
	if got, _ := claude.Translate([]byte(`{"hook_event_name":"SessionEnd","cwd":"/repo"}`)); got.Path != "/repo" || !got.Clear || got.Mode != "" {
		t.Fatalf("a session end clears, got %+v", got)
	}
}

func TestHookCommand(t *testing.T) {
	for binary, want := range map[string]string{
		"tmux-agentizer":                "tmux-agentizer hook claude",
		"/usr/local/bin/tmux-agentizer": "/usr/local/bin/tmux-agentizer hook claude",
		"/my tools/tmux-agentizer":      "'/my tools/tmux-agentizer' hook claude",
	} {
		if got := (hookFile{name: "claude"}).command(binary); got != want || !(hookFile{name: "claude"}).ours(got) {
			t.Errorf("%q: got %q, want %q", binary, got, want)
		}
	}
}

func TestInstallFollowsAMovedBinary(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	for _, binary := range []string{"/old/place/tmux-agentizer", "tmux-agentizer"} {
		if _, err := Integration.Install(binary); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := os.ReadFile(filepath.Join(dir, "settings.json"))
	if strings.Contains(string(got), "/old/place") || strings.Count(string(got), "tmux-agentizer hook claude") != len(events) {
		t.Fatalf("want every hook to call the new binary, once:\n%s", got)
	}
}
