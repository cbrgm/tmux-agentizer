// Package claude integrates Claude Code: its hook events, its settings file
// and what its screen looks like. It is the example to copy for a new agent.
package claude

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"regexp"
	"strings"

	"github.com/cbrgm/tmux-agentizer/internal/agent"
	"github.com/cbrgm/tmux-agentizer/internal/integration"
)

// Integration is what the registry lists for Claude Code.
var Integration = integration.Integration{
	Name: "claude",
	Detector: agent.Detector{
		Working: regexp.MustCompile(`esc to interrupt`),
		Blocked: regexp.MustCompile(`(?i)esc to cancel`),
	},
	Hooks: Hooks("claude", settingsPath, events),
}

var events = []string{"SessionStart", "UserPromptSubmit", "PostToolUse", "PermissionRequest", "Notification", "Stop", "StopFailure", "SessionEnd"}

type event struct {
	Name      string `json:"hook_event_name"`
	Session   string `json:"session_id"`
	CWD       string `json:"cwd"`
	Error     string `json:"error"`
	Mode      string `json:"permission_mode"`
	Last      string `json:"last_assistant_message"`
	Source    string `json:"source"`
	Prompt    string `json:"prompt"`
	Message   string `json:"message"`
	Type      string `json:"notification_type"`
	ToolName  string `json:"tool_name"`
	ToolInput struct {
		Command     string `json:"command"`
		FilePath    string `json:"file_path"`
		URL         string `json:"url"`
		Description string `json:"description"`
	} `json:"tool_input"`
	BackgroundTasks []struct {
		Status string `json:"status"`
	} `json:"background_tasks"`
}

func translate(payload []byte) (agent.Update, bool) {
	var e event
	if err := json.Unmarshal(payload, &e, jsontext.AllowInvalidUTF8(true)); err != nil {
		return agent.Update{}, false
	}
	u, ok := e.update()
	u.Session, u.Path = e.Session, e.CWD
	if ok && !u.Clear {
		u.Mode = mode(e.Mode)
	}
	return u, ok
}

// mode shortens the permission mode to a word that fits next to the agent.
func mode(permission string) string {
	switch permission {
	case "acceptEdits":
		return "edits"
	case "bypassPermissions":
		return "bypass"
	}
	return permission
}

// summary is the first line of the agent's closing message that says
// something. A heading only names a section, so it is the fallback.
func summary(message string) string {
	heading := ""
	for line := range strings.SplitSeq(message, "\n") {
		text := strings.Trim(line, " \t#*`>-")
		switch {
		case text == "":
		case strings.HasPrefix(strings.TrimSpace(line), "#"):
			heading = cmp.Or(heading, text)
		default:
			return text
		}
	}
	return heading
}

func (e event) update() (agent.Update, bool) {
	switch e.Name {
	case "SessionStart":
		return agent.Update{State: agent.Idle}, e.Source != "compact"
	case "UserPromptSubmit":
		// Internal notices, e.g. a finished background task, arrive as
		// prompts wrapped in a tag. They are work, but not the task.
		if strings.HasPrefix(strings.TrimSpace(e.Prompt), "<") {
			return agent.Update{State: agent.Working}, true
		}
		return agent.Update{State: agent.Working, Subject: e.Prompt}, true
	case "PostToolUse":
		return agent.Update{State: agent.Working}, true
	case "PermissionRequest":
		// Fires the moment the question appears and names what is asked.
		return agent.Update{State: agent.Blocked, Reason: e.permission()}, true
	case "Notification":
		switch e.Type {
		case "", "permission_prompt", "elicitation_dialog":
			// Arrives seconds after PermissionRequest with a generic text,
			// so it must not replace the reason that one gave.
			return agent.Update{State: agent.Blocked, Reason: e.Message, KeepReason: true}, true
		case "idle_prompt":
			return agent.Update{State: agent.Done, From: agent.Working}, true
		}
	case "Stop":
		// A turn can end while work it started keeps running. The agent
		// wakes up again on its own then, so it is not done yet.
		for _, task := range e.BackgroundTasks {
			if task.Status == "running" {
				return agent.Update{State: agent.Working}, true
			}
		}
		return agent.Update{State: agent.Done, Result: summary(e.Last)}, true
	case "StopFailure":
		// Fires in place of Stop when the turn ends on an API error, such as
		// a rate limit. The agent is not working any more and needs a look.
		return agent.Update{State: agent.Error, Reason: cmp.Or(summary(e.Last), e.Error)}, true
	case "Interrupt":
		// Codex: the user stopped the turn, so they are looking at it.
		return agent.Update{State: agent.Idle}, true
	case "SessionEnd":
		return agent.Update{Clear: true}, true
	}
	return agent.Update{}, false
}

// permission says what the agent asks to do, e.g. "Bash: npm test".
func (e event) permission() string {
	in := e.ToolInput
	detail := cmp.Or(in.Command, in.FilePath, in.URL, in.Description)
	if detail == "" {
		return cmp.Or(e.ToolName, "needs your permission")
	}
	return e.ToolName + ": " + detail
}
