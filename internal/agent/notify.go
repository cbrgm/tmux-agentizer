package agent

import (
	"cmp"
	"strconv"
	"strings"
	"time"

	"github.com/cbrgm/tmux-agentizer/internal/tmux"
)

const (
	optNotifyCommand = "@agentizer-notify-command"
	notifyMillis     = "5000"
	// notifyDelay is how long a state has to last before it is worth a
	// notification, in seconds. A question answered at once, or a turn that
	// resumes right away, stays quiet.
	notifyDelay = "2"
)

// display-message reads its text as a format and as a time format.
var messageText = strings.NewReplacer("#", "##", "%", "%%")

// announce schedules the notification for a state the pane just entered.
// tmux runs the check after the delay, so nothing has to stay in memory.
func (s Store) announce(pane string, state State, since time.Time) {
	if s.Self == "" {
		_ = s.Notify(pane, state, since.Unix())
		return
	}
	check := tmux.ShellQuote(s.Self) + " notify " + pane + " " + string(state) + " " + strconv.FormatInt(since.Unix(), 10)
	_, _ = s.Tmux.Run("run-shell", "-b", "-d", notifyDelay, check)
}

// Notify tells every attached client that an agent needs attention, and runs
// the user's notify command if one is set. It does nothing when the pane has
// left the state since, or is in front of the user by now.
func (s Store) Notify(pane string, state State, since int64) error {
	cur, err := s.pane(pane)
	if err != nil {
		return err
	}
	if cur.State != state || cur.Since.Unix() != since || cur.Visible {
		return nil
	}
	name := cmp.Or(cur.Name, "agent")
	text := name + " in " + cur.Target
	switch state {
	case Blocked:
		text += " is blocked"
	case Error:
		text += " stopped with an error"
	default:
		text += " is done"
	}
	if cur.Reason != "" {
		text += ": " + cur.Reason
	}
	if clients, err := s.Tmux.Run("list-clients", "-F", "#{client_name}"); err == nil && clients != "" {
		var cmds [][]string
		for client := range strings.SplitSeq(clients, "\n") {
			cmds = append(cmds, []string{"display-message", "-c", client, "-d", notifyMillis, messageText.Replace(text)})
		}
		_, _ = s.Tmux.Run(tmux.Chain(cmds...)...)
	}
	// tmux runs the command itself. Reading the option here and running it
	// would go through tmux's printing, which escapes $ on older versions.
	var env strings.Builder
	for _, v := range [][2]string{
		{"AGENT_PANE", pane},
		{"AGENT_NAME", name},
		{"AGENT_STATE", string(state)},
		{"AGENT_TARGET", cur.Target},
		{"AGENT_TEXT", text},
	} {
		// The string is a tmux format before it is a shell command.
		env.WriteString(" " + v[0] + "=" + tmux.ShellQuote(strings.ReplaceAll(v[1], "#", "##")))
	}
	_, err = s.Tmux.Run("run-shell", "-b", "export"+env.String()+"; #{"+optNotifyCommand+"}")
	return err
}
