package agent

import (
	"cmp"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cbrgm/tmux-agentizer/internal/tmux"
)

const (
	optName    = "@agentizer-agent"
	optState   = "@agentizer-state"
	optSince   = "@agentizer-since"
	optSubject = "@agentizer-subject"
	optReason  = "@agentizer-reason"
	optPath    = "@agentizer-path"
	optResult  = "@agentizer-result"
	optMode    = "@agentizer-mode"
	optSession = "@agentizer-session"

	// DefaultMode is the mode that needs no mention.
	DefaultMode = "default"
	optStatus   = "@agentizer-status"

	screenLines = 15
)

var shells = []string{"zsh", "bash", "fish", "sh", "dash", "ksh", "nu"}

var ErrGone = errors.New("pane not found")

// Detector reads an agent's state off its screen. It is the fallback for
// agents that do not report through hooks.
//
// Both patterns are matched against the last lines of the pane, joined as
// one text. Blocked wins over Working, and a screen that matches neither is
// idle. Either may be nil. This is a guess that breaks when the agent
// changes its interface, so match text that appears in exactly one
// situation, such as the footer of a permission dialog.
type Detector struct {
	Working *regexp.Regexp
	Blocked *regexp.Regexp
}

func (d Detector) empty() bool {
	return d.Working == nil && d.Blocked == nil
}

func (d Detector) read(screen string) State {
	switch {
	case d.Blocked != nil && d.Blocked.MatchString(screen):
		return Blocked
	case d.Working != nil && d.Working.MatchString(screen):
		return Working
	default:
		return Idle
	}
}

type Store struct {
	Tmux tmux.Client
	// Self is the path of the tmux-agentizer binary. With it, notifications
	// are sent after a short delay and only if nothing changed meanwhile.
	// Without it they are sent at once.
	Self string
	// Known maps the process names that count as an agent, even without
	// reported state, to their screen detector.
	Known map[string]Detector
}

// Update is what one event of an agent changes on its pane. Only State is
// needed. A text field left empty keeps what the pane has, except where
// its comment says otherwise.
//
// Which state to report:
//
//   - Working when a prompt was submitted, and again on any sign of
//     progress, e.g. a finished tool call. That is also how a blocked agent
//     becomes working again after the question was answered.
//   - Blocked when the agent waits for an answer: a permission or a question.
//   - Done when a turn ends. Never Idle for that: Done turns into Idle by
//     itself once the user has looked at the pane.
//   - Error when a turn ends on a failure the user has to act on, e.g. a
//     rate limit.
//   - Idle when a session starts and has nothing to do yet.
//   - Clear when the session ends.
type Update struct {
	// Clear removes all state from the pane. Every other field is ignored.
	Clear bool
	State State
	// From applies the update only if the pane is in this state right now.
	// For an event that can arrive late and would otherwise undo a newer
	// state.
	From State
	// Name is the agent's name. An integration leaves it empty.
	Name string
	// Subject is what the agent works on, usually the prompt. It stays
	// until the next one replaces it.
	Subject string
	// Reason is what the agent waits for, or the error it stopped with.
	// It is kept only with Blocked and Error and removed by any other
	// update.
	Reason string
	// KeepReason leaves the reason of an agent that is already blocked as
	// it is. For a generic event that follows a more specific one.
	KeepReason bool
	// Path is the directory the agent works in, if it says so.
	Path string
	// Result is what the agent said when it finished. It is shown until the
	// agent starts working again.
	Result string
	// Mode is how the agent is allowed to act, e.g. "plan" or "bypass".
	// DefaultMode is stored but not shown.
	Mode string
	// Session identifies the agent session the update comes from, if the
	// agent has such an id. A pane belongs to one session at a time: while
	// that one is working or blocked, updates from another session are
	// dropped, so an agent started from inside the pane cannot speak for
	// it. See Report.
	Session string
}

// The columns of one list-panes line. The format is built from the same
// table, so a column and its position cannot drift apart.
const (
	colPane = iota
	colSession
	colWindow
	colCommand
	colPath
	colPID
	colName
	colState
	colSince
	colSubject
	colReason
	colAgentPath
	colResult
	colMode
	colDead
	listCols
)

var listFormat = strings.Join([]string{
	colPane:      "#{pane_id}",
	colSession:   "#{session_name}",
	colWindow:    "#{window_index}.#{pane_index}",
	colCommand:   "#{pane_current_command}",
	colPath:      "#{pane_current_path}",
	colPID:       "#{pane_pid}",
	colName:      "#{" + optName + "}",
	colState:     "#{" + optState + "}",
	colSince:     "#{" + optSince + "}",
	colSubject:   "#{" + optSubject + "}",
	colReason:    "#{" + optReason + "}",
	colAgentPath: "#{" + optPath + "}",
	colResult:    "#{" + optResult + "}",
	colMode:      "#{" + optMode + "}",
	colDead:      "#{pane_dead}",
}, "\t")

func (s Store) scan() (agents []Agent, stale []string, err error) {
	out, err := s.Tmux.Run("list-panes", "-a", "-F", listFormat)
	if err != nil {
		return nil, nil, err
	}
	// Sessions of one group share their windows, so tmux lists such a pane
	// once per session. It is one agent.
	listed := map[string]bool{}
	for line := range strings.SplitSeq(out, "\n") {
		f := strings.Split(line, "\t")
		if len(f) != listCols || listed[f[colPane]] {
			continue
		}
		listed[f[colPane]] = true
		command, pid, state := f[colCommand], f[colPID], f[colState]
		// The agent can work somewhere else than where its pane started,
		// for example in a worktree it created. What it reports wins.
		a := Agent{
			Pane: f[colPane], Session: f[colSession], Window: f[colWindow],
			Target: f[colSession] + ":" + f[colWindow], Path: cmp.Or(f[colAgentPath], f[colPath]),
			Name: f[colName], Subject: f[colSubject], Reason: f[colReason], Result: f[colResult],
		}
		if f[colMode] != DefaultMode {
			a.Mode = f[colMode]
		}
		detector, known := s.Known[command]
		switch {
		case state != "" && f[colDead] == "1":
			// With remain-on-exit the pane outlives its program.
			stale = append(stale, a.Pane)
			continue
		case state != "" && slices.Contains(shells, command) && shellAlone(pid):
			stale = append(stale, a.Pane)
			continue
		case state != "":
			a.State, a.Since = decode(state, f[colSince])
			a.State = s.effective(a.Pane, a.Name, a.State)
		case known && detector.empty():
			a.State, a.Name = Unknown, command
		case known:
			a.State, a.Name = detector.read(s.screen(a.Pane)), command
		default:
			continue
		}
		a.Name = cmp.Or(a.Name, command)
		agents = append(agents, a)
	}
	Sort(agents)
	return agents, stale, nil
}

// effective is the state everyone gets to see, the list as well as send.
// Agents do not report that a question was answered, so a blocked agent
// whose screen shows work again is working.
func (s Store) effective(pane, name string, reported State) State {
	if d := s.Known[name]; reported == Blocked && !d.empty() && d.read(s.screen(pane)) == Working {
		return Working
	}
	return reported
}

func (s Store) screen(pane string) string {
	// -J joins wrapped lines, so a pattern is found in a narrow pane too.
	out, err := s.Tmux.Run("capture-pane", "-p", "-J", "-t", pane)
	if err != nil {
		return ""
	}
	lines := strings.Split(out, "\n")
	return strings.Join(lines[max(0, len(lines)-screenLines):], "\n")
}

func (s Store) List() ([]Agent, error) {
	agents, _, err := s.scan()
	if err != nil {
		return nil, err
	}
	branches := map[string]string{}
	for i, a := range agents {
		if _, ok := branches[a.Path]; !ok {
			branches[a.Path] = branch(a.Path)
		}
		agents[i].Branch = branches[a.Path]
	}
	return agents, nil
}

type paneInfo struct {
	State   State
	Since   time.Time
	Marked  bool
	InMode  bool
	Visible bool
	Target  string
	Name    string
	Path    string
	Mode    string
	Session string
	Reason  string
}

const (
	paneState = iota
	paneSince
	paneInMode
	paneVisible
	paneTarget
	paneName
	paneID
	panePath
	paneMode
	paneSession
	paneReason
	paneCols
)

var paneFormat = strings.Join([]string{
	paneState:   "#{" + optState + "}",
	paneSince:   "#{" + optSince + "}",
	paneInMode:  "#{pane_in_mode}",
	paneVisible: "#{&&:#{pane_active},#{&&:#{window_active},#{session_attached}}}",
	paneTarget:  "#{session_name}:#{window_index}.#{pane_index}",
	paneName:    "#{" + optName + "}",
	paneID:      "#{pane_id}",
	panePath:    "#{" + optPath + "}",
	paneMode:    "#{" + optMode + "}",
	paneSession: "#{" + optSession + "}",
	paneReason:  "#{" + optReason + "}",
}, "\t")

func (s Store) pane(id string) (paneInfo, error) {
	out, err := s.Tmux.Run("display-message", "-p", "-t", id, paneFormat)
	if err != nil {
		return paneInfo{}, fmt.Errorf("%w: %s", ErrGone, id)
	}
	f := strings.Split(out, "\t")
	if len(f) != paneCols {
		return paneInfo{}, fmt.Errorf("unexpected tmux output %q", out)
	}
	// tmux answers a query for a missing pane with empty values, not an error.
	if f[paneID] == "" {
		return paneInfo{}, fmt.Errorf("%w: %s", ErrGone, id)
	}
	info := paneInfo{
		Marked: f[paneState] != "", InMode: f[paneInMode] == "1", Visible: f[paneVisible] == "1",
		Target: f[paneTarget], Name: f[paneName], Path: f[panePath], Mode: f[paneMode],
		Session: f[paneSession], Reason: f[paneReason],
	}
	if info.Marked {
		info.State, info.Since = decode(f[paneState], f[paneSince])
	}
	return info, nil
}

func set(pane, option, value string) []string {
	return []string{"set-option", "-p", "-t", pane, option, value}
}

func unset(pane, option string) []string {
	return []string{"set-option", "-pqu", "-t", pane, option}
}

func setState(pane string, state State, since time.Time) [][]string {
	return [][]string{
		set(pane, optState, string(state)),
		set(pane, optSince, strconv.FormatInt(since.Unix(), 10)),
	}
}

func unsetAll(pane string) [][]string {
	return [][]string{
		unset(pane, optState), unset(pane, optSince), unset(pane, optName),
		unset(pane, optSubject), unset(pane, optReason), unset(pane, optPath),
		unset(pane, optResult), unset(pane, optMode), unset(pane, optSession),
	}
}

func (s Store) Report(pane string, u Update) error {
	cur, err := s.pane(pane)
	if err != nil {
		return err
	}
	if u.foreign(cur) {
		return nil
	}
	if u.Clear {
		return s.Clear(pane)
	}
	if s.outdated(pane, cur, u) {
		return nil
	}
	u = u.against(cur)
	since := time.Now()
	if cur.Marked && u.State == cur.State {
		if u.Subject == "" && u.Reason == "" && u.Path == "" && u.Result == "" && u.Mode == "" && u.Session == "" {
			return nil
		}
		since = cur.Since
	}
	if _, err := s.Tmux.Run(tmux.Chain(u.commands(pane, u.State, since)...)...); err != nil {
		return err
	}
	if u.State != cur.State && !cur.Visible && (u.State == Blocked || u.State == Error || u.State == Done) {
		s.announce(pane, u.State, since)
	}
	return s.Refresh()
}

// outdated reports whether the update describes something the pane is
// already past.
func (s Store) outdated(pane string, cur paneInfo, u Update) bool {
	if u.From != "" && cur.State != u.From {
		return true
	}
	// Tools can run side by side: one finishes while another still asks for
	// permission. As long as the question is on the screen, it stands.
	d := s.Known[cur.Name]
	return cur.State == Blocked && u.State == Working && !d.empty() && d.read(s.screen(pane)) == Blocked
}

// foreign reports whether the update comes from another session than the one
// the pane belongs to, and must not speak for it. An agent that starts a
// second agent hands its pane down to it, and without this the child would
// overwrite the parent's state and clear it on exit. The parent is working
// or blocked for as long as the child runs, so those are the states that
// are protected. A session that starts in a pane whose owner is at rest
// takes the pane over, which is what happens after a crash.
func (u Update) foreign(cur paneInfo) bool {
	if u.Session == "" || cur.Session == "" || u.Session == cur.Session {
		return false
	}
	return u.Clear || cur.State == Working || cur.State == Blocked
}

// against reduces the update to what it changes on a pane in state cur.
func (u Update) against(cur paneInfo) Update {
	// Done in front of the user, or after they already looked, is idle.
	if u.State == Done && (cur.Visible || cur.State == Idle) {
		u.State = Idle
	}
	u.Subject, u.Reason, u.Result = clean(u.Subject), clean(u.Reason), clean(u.Result)
	if u.KeepReason && cur.State == Blocked {
		u.Reason = ""
	}
	if u.Path == cur.Path {
		u.Path = ""
	}
	if u.Mode == cur.Mode {
		u.Mode = ""
	}
	if u.Session == cur.Session {
		u.Session = ""
	}
	return u
}

// commands returns the tmux commands that store the update on the pane.
func (u Update) commands(pane string, state State, since time.Time) [][]string {
	cmds := setState(pane, state, since)
	if u.Name != "" {
		cmds = append(cmds, set(pane, optName, u.Name))
	}
	if u.Subject != "" {
		cmds = append(cmds, set(pane, optSubject, u.Subject))
	}
	if u.Path != "" {
		cmds = append(cmds, set(pane, optPath, u.Path))
	}
	if u.Mode != "" {
		cmds = append(cmds, set(pane, optMode, u.Mode))
	}
	if u.Session != "" {
		cmds = append(cmds, set(pane, optSession, u.Session))
	}
	switch {
	case u.Result != "":
		cmds = append(cmds, set(pane, optResult, u.Result))
	case state == Working:
		cmds = append(cmds, unset(pane, optResult))
	}
	switch {
	case (state == Blocked || state == Error) && u.Reason != "":
		return append(cmds, set(pane, optReason, u.Reason))
	case u.KeepReason && state == Blocked:
		// against emptied the reason to keep the one on the pane.
		return cmds
	}
	return append(cmds, unset(pane, optReason))
}

func (s Store) Clear(pane string) error {
	if _, err := s.Tmux.Run(tmux.Chain(unsetAll(pane)...)...); err != nil {
		return err
	}
	return s.Refresh()
}

// Locate finds the pane of an agent whose hooks do not run in it: the pane
// that runs the agent in dir. hint is the pane the hook's environment names,
// which is right when the agent ran the hook itself and wins among several.
// Without exactly one answer there is none: a report on the wrong pane is
// worse than no report.
func (s Store) Locate(name, dir, hint string) string {
	out, err := s.Tmux.Run("list-panes", "-a", "-F", "#{pane_id}\t#{pane_current_command}\t#{"+optName+"}\t#{pane_current_path}")
	if err != nil || dir == "" {
		return ""
	}
	var found []string
	for line := range strings.SplitSeq(out, "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 4 || (f[1] != name && f[2] != name) || !sameDir(f[3], dir) || slices.Contains(found, f[0]) {
			continue
		}
		if f[0] == hint {
			return hint
		}
		found = append(found, f[0])
	}
	if len(found) != 1 {
		return ""
	}
	return found[0]
}

// Seen turns a finished agent idle once its pane is in front of the user.
// tmux also reports pane changes in windows nobody looks at, for example
// when a neighboring pane closes, so the pane has to be visible.
func (s Store) Seen(pane string) error {
	cur, err := s.pane(pane)
	if err != nil {
		return err
	}
	if cur.State == Done && cur.Visible {
		if _, err := s.Tmux.Run(tmux.Chain(setState(pane, Idle, time.Now())...)...); err != nil {
			return err
		}
	}
	return s.Refresh()
}

// Mark flips a finished agent between unread and read: done becomes idle
// without visiting the pane, and idle becomes done again so it counts as
// waiting once more.
func (s Store) Mark(pane string) error {
	cur, err := s.pane(pane)
	if err != nil {
		return err
	}
	flip := map[State]State{Done: Idle, Idle: Done}
	if next, ok := flip[cur.State]; ok {
		if _, err := s.Tmux.Run(tmux.Chain(setState(pane, next, time.Now())...)...); err != nil {
			return err
		}
	}
	return s.Refresh()
}

// Refresh drops state left behind by agents that exited without reporting
// and updates the status line summary.
func (s Store) Refresh() error {
	agents, stale, err := s.scan()
	if err != nil {
		return err
	}
	cmds := [][]string{{"set-option", "-g", optStatus, Summary(agents)}}
	for _, pane := range stale {
		cmds = append(cmds, unsetAll(pane)...)
	}
	_, err = s.Tmux.Run(tmux.Chain(cmds...)...)
	return err
}

// Purge removes every trace of agent state from the tmux server.
func (s Store) Purge() error {
	out, err := s.Tmux.Run("list-panes", "-a", "-F", "#{pane_id}")
	if err != nil {
		return err
	}
	cmds := [][]string{{"set-option", "-gqu", optStatus}}
	for pane := range strings.SplitSeq(out, "\n") {
		if pane != "" {
			cmds = append(cmds, unsetAll(pane)...)
		}
	}
	_, err = s.Tmux.Run(tmux.Chain(cmds...)...)
	return err
}
