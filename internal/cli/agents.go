package cli

import (
	"slices"

	"github.com/cbrgm/tmux-agentizer/internal/agent"
	"github.com/cbrgm/tmux-agentizer/internal/integration"
	"github.com/cbrgm/tmux-agentizer/internal/integration/claude"
	"github.com/cbrgm/tmux-agentizer/internal/integration/codex"
	"github.com/cbrgm/tmux-agentizer/internal/integration/pi"
)

// agents lists what tmux-agentizer knows. Adding an agent is one line here:
// its package for an integration, or just the name to have it listed.
var agents = []integration.Integration{
	claude.Integration,
	codex.Integration,
	pi.Integration,
	{Name: "opencode"},
	{Name: "aider"},
	{Name: "gemini"},
	{Name: "goose"},
	{Name: "amp"},
}

func lookupAgent(name string) (integration.Integration, bool) {
	i := slices.IndexFunc(agents, func(in integration.Integration) bool { return in.Name == name })
	if i < 0 {
		return integration.Integration{}, false
	}
	return agents[i], true
}

// detectors maps the process name of every known agent to its screen
// detector, which is empty for agents that are only listed.
func detectors() map[string]agent.Detector {
	byName := make(map[string]agent.Detector, len(agents))
	for _, in := range agents {
		byName[in.Name] = in.Detector
	}
	return byName
}
