package agent

import (
	"errors"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestDecode(t *testing.T) {
	state, since := decode("working", "1700000000")
	if state != Working || since.Unix() != 1700000000 {
		t.Fatalf("got %s %v", state, since)
	}
	if state, since := decode("blocked", ""); state != Blocked || !since.IsZero() {
		t.Fatalf("got %s %v", state, since)
	}
	if state, _ := decode("nonsense", "1"); state != Unknown {
		t.Fatalf("got %s", state)
	}
}

func TestSortPutsLongestWaitingFirst(t *testing.T) {
	agents := []Agent{
		{Pane: "%1", State: Idle},
		{Pane: "%2", State: Working},
		{Pane: "%3", State: Blocked, Since: time.Unix(200, 0)},
		{Pane: "%4", State: Done},
		{Pane: "%5", State: Blocked, Since: time.Unix(100, 0)},
	}
	Sort(agents)
	var got []string
	for _, a := range agents {
		got = append(got, a.Pane)
	}
	if want := []string{"%5", "%3", "%4", "%2", "%1"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestSummary(t *testing.T) {
	got := Summary([]Agent{{State: Blocked}, {State: Working}, {State: Working}, {State: Idle}})
	if want := "#[fg=red]●1 #[fg=yellow]◐2#[default]"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if got := Summary([]Agent{{State: Idle}}); got != "" {
		t.Fatalf("got %q", got)
	}
}

func TestClean(t *testing.T) {
	if got := clean("fix\tthe\n  bug;"); got != "fix the bug" {
		t.Fatalf("got %q", got)
	}
	if got := []rune(clean(strings.Repeat("a", 200))); len(got) != maxText || got[maxText-1] != '…' {
		t.Fatalf("got %d runes", len(got))
	}
}

type fakeTmux struct {
	pane   string
	screen string
	calls  [][]string
}

func (f *fakeTmux) run(_ string, args ...string) (string, error) {
	f.calls = append(f.calls, args)
	switch args[0] {
	case "capture-pane":
		return f.screen, nil
	case "display-message":
		return f.pane + "\twork:1.1\tclaude\t%1\t/repo\tplan\tsession-a\tneeds a look", nil
	}
	return "", nil
}

func (f *fakeTmux) wrote(value string) bool {
	return slices.ContainsFunc(f.calls, func(c []string) bool { return slices.Contains(c, value) })
}

func TestReport(t *testing.T) {
	tests := []struct {
		name   string
		pane   string
		update Update
		want   string
		noop   bool
	}{
		{name: "first report", pane: "\t\t0\t0", update: Update{State: Working}, want: "working"},
		{name: "same state keeps its start time", pane: "working\t100\t0\t0", update: Update{State: Working, Subject: "x"}, want: "100"},
		{name: "same state without news writes nothing", pane: "working\t100\t0\t0", update: Update{State: Working}, noop: true},
		{name: "done in the visible pane is already seen", pane: "working\t100\t0\t1", update: Update{State: Done}, want: "idle"},
		{name: "done does not wake an idle agent", pane: "idle\t100\t0\t0", update: Update{State: Done}, noop: true},
		{name: "a late generic reason does not replace the specific one", pane: "blocked\t100\t0\t0", update: Update{State: Blocked, Reason: "needs permission", KeepReason: true}, noop: true},
		{name: "a new working directory is stored", pane: "working\t100\t0\t0", update: Update{State: Working, Path: "/repo/wt"}, want: "/repo/wt"},
		{name: "the same working directory writes nothing", pane: "working\t100\t0\t0", update: Update{State: Working, Path: "/repo"}, noop: true},
		{name: "a new mode is stored", pane: "working\t100\t0\t0", update: Update{State: Working, Mode: "bypass"}, want: "bypass"},
		{name: "the same mode writes nothing", pane: "working\t100\t0\t0", update: Update{State: Working, Mode: "plan"}, noop: true},
		{name: "a result is stored with done", pane: "working\t100\t0\t0", update: Update{State: Done, Result: "all tests pass"}, want: "all tests pass"},
		{name: "a second session cannot speak for a working pane", pane: "working\t100\t0\t0", update: Update{State: Done, Session: "session-b"}, noop: true},
		{name: "a second session cannot clear the pane", pane: "idle\t100\t0\t0", update: Update{Clear: true, Session: "session-b"}, noop: true},
		{name: "a new session takes over a pane at rest", pane: "idle\t100\t0\t0", update: Update{State: Working, Session: "session-b"}, want: "session-b"},
		{name: "the owning session is heard", pane: "working\t100\t0\t0", update: Update{State: Done, Session: "session-a"}, want: "done"},
		{name: "an error is stored with its reason", pane: "working\t100\t0\t0", update: Update{State: Error, Reason: "API Error: Rate limit reached"}, want: "API Error: Rate limit reached"},
		{name: "from guard skips other states", pane: "blocked\t100\t0\t0", update: Update{State: Done, From: Working}, noop: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakeTmux{pane: tt.pane}
			if err := (Store{Tmux: fake.run}).Report("%1", tt.update); err != nil {
				t.Fatal(err)
			}
			if tt.noop {
				if len(fake.calls) != 1 {
					t.Fatalf("expected only the read, got %v", fake.calls)
				}
				return
			}
			if !fake.wrote(tt.want) {
				t.Fatalf("no call wrote %q: %v", tt.want, fake.calls)
			}
		})
	}
}

// The late event can differ from the pane in something else, here the mode,
// and is written then. The reason it was told to keep must survive that.
func TestKeptReasonSurvivesAnotherChange(t *testing.T) {
	fake := &fakeTmux{pane: "blocked\t100\t0\t0"}
	update := Update{State: Blocked, Reason: "needs permission", KeepReason: true, Mode: "bypass"}
	if err := (Store{Tmux: fake.run}).Report("%1", update); err != nil {
		t.Fatal(err)
	}
	if !fake.wrote("bypass") {
		t.Fatalf("the new mode was not stored: %v", fake.calls)
	}
	for _, call := range fake.calls {
		for i, arg := range call {
			if arg == optReason && i >= 3 && call[i-3] == "-pqu" {
				t.Fatalf("the reason was removed: %v", call)
			}
		}
	}
	if fake.wrote("needs permission") {
		t.Fatalf("the generic reason replaced the specific one: %v", fake.calls)
	}
}

func TestSendRefusesUnlessReady(t *testing.T) {
	tests := []struct {
		pane string
		want error
	}{
		{"working\t1\t0\t0", ErrBusy},
		{"blocked\t1\t0\t0", ErrBlocked},
		{"\t\t0\t0", ErrNoState},
		{"idle\t1\t1\t0", ErrCopyMode},
	}
	for _, tt := range tests {
		fake := &fakeTmux{pane: tt.pane}
		err := (Store{Tmux: fake.run}).Send("%1", "hello\n", false)
		if !errors.Is(err, tt.want) {
			t.Errorf("pane %q: got %v, want %v", tt.pane, err, tt.want)
		}
		if fake.wrote("paste-buffer") {
			t.Errorf("pane %q: typed despite refusal", tt.pane)
		}
	}
}

func TestDetector(t *testing.T) {
	d := Detector{Working: regexp.MustCompile("esc to interrupt"), Blocked: regexp.MustCompile("Esc to cancel")}
	for screen, want := range map[string]State{
		"thinking (esc to interrupt)":              Working,
		"Allow?  Esc to cancel · esc to interrupt": Blocked,
		"> ": Idle,
	} {
		if got := d.read(screen); got != want {
			t.Errorf("%q: got %s, want %s", screen, got, want)
		}
	}
	if !(Detector{}).empty() || d.empty() {
		t.Error("empty is wrong")
	}
}

func TestMatches(t *testing.T) {
	a := Agent{Name: "claude", State: Working, Target: "acme/Webshop:1.1", Branch: "main", Subject: "fix the feed"}
	for query, want := range map[string]bool{"": true, "webs": true, "FEED": true, "working": true, "codex": false} {
		if got := a.Matches(query); got != want {
			t.Errorf("%q: got %v, want %v", query, got, want)
		}
	}
}

func TestBranch(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	repo := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	if got := branch(repo); got != "" {
		t.Fatalf("outside a repository there is no branch, got %q", got)
	}
	git("init", "-q", "-b", "feature/x")
	git("commit", "-q", "--allow-empty", "-m", "first")
	if got := branch(repo); got != "feature/x" {
		t.Fatalf("got %q", got)
	}
	git("checkout", "-q", "--detach")
	if got, want := branch(repo), git("rev-parse", "--short", "HEAD"); got != want {
		t.Fatalf("a detached checkout should show its commit, got %q, want %q", got, want)
	}
}

func TestSeenNeedsAVisiblePane(t *testing.T) {
	visible := &fakeTmux{pane: "done\t100\t0\t1"}
	if err := (Store{Tmux: visible.run}).Seen("%1"); err != nil {
		t.Fatal(err)
	}
	if !visible.wrote("idle") {
		t.Fatalf("a finished agent in front of the user should turn idle: %v", visible.calls)
	}

	hidden := &fakeTmux{pane: "done\t100\t0\t0"}
	if err := (Store{Tmux: hidden.run}).Seen("%1"); err != nil {
		t.Fatal(err)
	}
	if hidden.wrote("idle") {
		t.Fatalf("a pane nobody looks at must stay done: %v", hidden.calls)
	}
}

func TestText(t *testing.T) {
	a := Agent{Subject: "fix the build", Reason: "Bash: make", Result: "build is green"}
	for state, want := range map[State]string{Working: "fix the build", Blocked: "Bash: make", Done: "build is green", Idle: "build is green"} {
		a.State = state
		if got := a.Text(); got != want {
			t.Errorf("%s: got %q, want %q", state, got, want)
		}
	}
	a.State, a.Result = Done, ""
	if got := a.Text(); got != "fix the build" {
		t.Errorf("without a result the task stays, got %q", got)
	}
}

func TestNewWorkClearsTheResult(t *testing.T) {
	fake := &fakeTmux{pane: "done\t100\t0\t0"}
	if err := (Store{Tmux: fake.run}).Report("%1", Update{State: Working, Subject: "next task"}); err != nil {
		t.Fatal(err)
	}
	cleared := slices.ContainsFunc(fake.calls, func(c []string) bool {
		for i, arg := range c {
			if arg == optResult && i >= 4 && c[i-4] == "set-option" && c[i-3] == "-pqu" {
				return true
			}
		}
		return false
	})
	if !cleared {
		t.Fatalf("the old result should be unset: %v", fake.calls)
	}
}

func TestMask(t *testing.T) {
	for in, want := range map[string]string{
		"Bash: GITHUB_TOKEN=ghp_abcdefghijklmnopqrstuvwxyz0123 gh pr list": "Bash: GITHUB_TOKEN=*** gh pr list",
		"Bash: curl -H 'Authorization: Bearer abcdef1234567890' https://x": "Bash: curl -H 'Authorization: Bearer ***' https://x",
		"Bash: mysql --password hunter2 -u root":                           "Bash: mysql --password *** -u root",
		"Bash: git clone https://bob:s3cr3t@example.com/repo.git":          "Bash: git clone https://bob:***@example.com/repo.git",
		"Bash: export API_KEY=\"abc123def\"":                               "Bash: export API_KEY=\"***\"",
		"use sk-" + strings.Repeat("a", 24) + " for this":                  "use *** for this",
		"Bash: npm test -- checkout":                                       "Bash: npm test -- checkout",
		"fix the token refresh in auth.go":                                 "fix the token refresh in auth.go",
		"Bash: git log --oneline 4d4642c":                                  "Bash: git log --oneline 4d4642c",
	} {
		if got := mask(in); got != want {
			t.Errorf("\n in: %s\ngot: %s\nwant: %s", in, got, want)
		}
	}
}

func TestMarkFlipsReadAndUnread(t *testing.T) {
	for state, want := range map[string]string{"done": "idle", "idle": "done"} {
		fake := &fakeTmux{pane: state + "\t100\t0\t0"}
		if err := (Store{Tmux: fake.run}).Mark("%1"); err != nil {
			t.Fatal(err)
		}
		if !fake.wrote(want) {
			t.Errorf("%s should become %s: %v", state, want, fake.calls)
		}
	}
	working := &fakeTmux{pane: "working\t100\t0\t0"}
	if err := (Store{Tmux: working.run}).Mark("%1"); err != nil {
		t.Fatal(err)
	}
	if working.wrote("idle") || working.wrote("done") {
		t.Errorf("a working agent has nothing to mark: %v", working.calls)
	}
}

func TestNotifyChecksAgain(t *testing.T) {
	said := func(f *fakeTmux) bool { return f.wrote("run-shell") }

	still := &fakeTmux{pane: "blocked\t100\t0\t0"}
	if err := (Store{Tmux: still.run}).Notify("%1", Blocked, 100); err != nil || !said(still) {
		t.Fatalf("a pane that is still blocked should notify: %v %v", err, still.calls)
	}
	moved := &fakeTmux{pane: "working\t105\t0\t0"}
	if err := (Store{Tmux: moved.run}).Notify("%1", Blocked, 100); err != nil || said(moved) {
		t.Fatalf("a pane that moved on must stay quiet: %v %v", err, moved.calls)
	}
	again := &fakeTmux{pane: "blocked\t107\t0\t0"}
	if err := (Store{Tmux: again.run}).Notify("%1", Blocked, 100); err != nil || said(again) {
		t.Fatalf("a later block has its own notification: %v %v", err, again.calls)
	}
	watched := &fakeTmux{pane: "blocked\t100\t0\t1"}
	if err := (Store{Tmux: watched.run}).Notify("%1", Blocked, 100); err != nil || said(watched) {
		t.Fatalf("a pane in front of the user needs no notification: %v %v", err, watched.calls)
	}
}

// One tool finishes while another still asks for permission: the question
// on the screen wins over the report that work goes on.
func TestFinishedToolDoesNotHideAQuestion(t *testing.T) {
	known := map[string]Detector{"claude": {Blocked: regexp.MustCompile("esc to cancel")}}
	for screen, wantWrite := range map[string]bool{"Do you want to proceed?\nesc to cancel": false, "thinking": true} {
		fake := &fakeTmux{pane: "blocked\t100\t0\t0", screen: screen}
		if err := (Store{Tmux: fake.run, Known: known}).Report("%1", Update{State: Working}); err != nil {
			t.Fatal(err)
		}
		if got := fake.wrote("working"); got != wantWrite {
			t.Fatalf("screen %q: wrote working = %v, want %v", screen, got, wantWrite)
		}
	}
}

func TestSendUsesABufferPerPane(t *testing.T) {
	// A pane without state: with force the text is typed and nothing is awaited.
	fake := &fakeTmux{pane: "\t\t0\t0"}
	_ = (Store{Tmux: fake.run}).Send("%7", "hello", true)
	if !fake.wrote("agentizer-7") {
		t.Fatalf("want a buffer named after the pane, got %v", fake.calls)
	}
}

func TestMessageTextIsLiteral(t *testing.T) {
	if got := messageText.Replace("date +%Y #{x}"); got != "date +%%Y ##{x}" {
		t.Fatalf("got %q", got)
	}
}
