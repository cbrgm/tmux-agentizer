// Package agent models coding agents running in tmux panes and keeps their
// state in tmux pane options.
package agent

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

type State string

const (
	Blocked State = "blocked"
	Error   State = "error"
	Done    State = "done"
	Working State = "working"
	Idle    State = "idle"
	Unknown State = "unknown"
)

var urgency = []State{Blocked, Error, Done, Working, Idle, Unknown}

var looks = map[State]struct{ glyph, color string }{
	Blocked: {"●", "red"},
	Error:   {"✗", "red"},
	Done:    {"✓", "green"},
	Working: {"◐", "yellow"},
	Idle:    {"○", "brightblack"},
	Unknown: {"?", "brightblack"},
}

// Glyph is the symbol shown for the state.
func (s State) Glyph() string { return looks[s].glyph }

// Color is the name of the state's color, as tmux styles spell it.
func (s State) Color() string { return looks[s].color }

func ParseState(s string) (State, error) {
	state := State(s)
	if state == Unknown || !slices.Contains(urgency, state) {
		return "", fmt.Errorf("unknown state %q, want blocked, error, done, working or idle", s)
	}
	return state, nil
}

type Agent struct {
	Pane    string    `json:"pane"`
	Name    string    `json:"agent"`
	State   State     `json:"state"`
	Since   time.Time `json:"since,omitzero"`
	Subject string    `json:"subject,omitempty"`
	Reason  string    `json:"reason,omitempty"`
	Result  string    `json:"result,omitempty"`
	Mode    string    `json:"mode,omitempty"`
	Session string    `json:"session"`
	Window  string    `json:"window"`
	Target  string    `json:"target"`
	Path    string    `json:"path"`
	Branch  string    `json:"branch,omitempty"`
}

// Matches reports whether query appears in anything the list shows about
// the agent, ignoring case.
func (a Agent) Matches(query string) bool {
	shown := strings.Join([]string{a.Target, a.Name, a.Mode, string(a.State), a.Branch, a.Subject, a.Reason, a.Result}, "\n")
	return strings.Contains(strings.ToLower(shown), strings.ToLower(query))
}

func (a Agent) Waiting() bool {
	return a.State == Blocked || a.State == Error || a.State == Done
}

// Text is the one line that matters most for the state the agent is in:
// what it asks for while blocked, what it said last once it has finished,
// and what it works on otherwise.
func (a Agent) Text() string {
	switch a.State {
	case Blocked, Error:
		return cmp.Or(a.Reason, a.Subject)
	case Done, Idle:
		return cmp.Or(a.Result, a.Subject)
	}
	return a.Subject
}

func Sort(agents []Agent) {
	slices.SortFunc(agents, func(a, b Agent) int {
		return cmp.Or(
			cmp.Compare(slices.Index(urgency, a.State), slices.Index(urgency, b.State)),
			a.Since.Compare(b.Since),
			cmp.Compare(a.Target, b.Target),
		)
	})
}

func Summary(agents []Agent) string {
	count := map[State]int{}
	for _, a := range agents {
		count[a.State]++
	}
	var parts []string
	for _, state := range []State{Blocked, Error, Done, Working} {
		if n := count[state]; n > 0 {
			parts = append(parts, "#[fg="+state.Color()+"]"+state.Glyph()+strconv.Itoa(n))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, " ") + "#[default]"
}

// decode reads a state and its start time as stored on a pane. Both are
// kept as separate plain values so they can be used in tmux formats.
func decode(value, since string) (State, time.Time) {
	state := State(value)
	if !slices.Contains(urgency, state) {
		state = Unknown
	}
	sec, err := strconv.ParseInt(since, 10, 64)
	if err != nil {
		return state, time.Time{}
	}
	return state, time.Unix(sec, 0)
}

const maxText = 80

func clean(text string) string {
	runes := []rune(mask(strings.Join(strings.Fields(text), " ")))
	if len(runes) > maxText {
		runes = append(runes[:maxText-1], '…')
	}
	// tmux reads a trailing semicolon in an argument as a command separator
	return strings.TrimRight(string(runes), ";")
}
