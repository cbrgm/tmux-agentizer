package cli

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cbrgm/tmux-agentizer/internal/agent"
)

var spinner = []rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")

var ansi = map[string]string{"red": "31", "green": "32", "yellow": "33", "brightblack": "90"}

// titlesID stands in the pane column of the titles row. The picker uses it
// to tell that row from an agent.
const titlesID = "PANE"

const gap = "   "

var columns = []string{"STATE", "AGENT", "WHERE", "BRANCH", "SINCE", "TASK"}

// table returns the column header followed by one aligned line per agent.
func table(agents []agent.Agent, where func(agent.Agent) string, color bool, now time.Time) []string {
	rows := [][]string{columns}
	for _, a := range agents {
		glyph := a.State.Glyph()
		if color && a.State == agent.Working {
			glyph = string(spinner[now.Unix()%int64(len(spinner))])
		}
		name := a.Name
		if a.Mode != "" {
			name += " (" + a.Mode + ")"
		}
		rows = append(rows, []string{glyph + " " + string(a.State), name, where(a), a.Branch, age(a.Since, now), a.Text()})
	}
	last := len(columns) - 1
	width := make([]int, last)
	for _, row := range rows {
		for i, cell := range row[:last] {
			width[i] = max(width[i], utf8.RuneCountInString(cell))
		}
	}
	lines := make([]string, len(rows))
	for n, row := range rows {
		var line strings.Builder
		for i, cell := range row[:last] {
			cell += strings.Repeat(" ", width[i]-utf8.RuneCountInString(cell))
			if color && i == 0 && n > 0 {
				cell = paint(ansi[agents[n-1].State.Color()], cell)
			}
			line.WriteString(cell + gap)
		}
		lines[n] = strings.TrimRight(line.String()+row[last], " ")
	}
	return lines
}

func paint(color, text string) string {
	return "\x1b[" + color + "m" + text + "\x1b[0m"
}

// render prints one line per agent, most urgent first. The pane id comes
// first, separated by a tab, so the picker can hide it and scripts can cut it.
func render(agents []agent.Agent, color bool, now time.Time) string {
	var b strings.Builder
	lines := table(agents, func(a agent.Agent) string { return a.Target }, color, now)
	titles := lines[0]
	if color {
		titles = paint("90", titles)
	}
	fmt.Fprintln(&b, titlesID+"\t"+titles)
	for i, a := range agents {
		fmt.Fprintln(&b, a.Pane+"\t"+lines[i+1])
	}
	return b.String()
}

// renderTree groups the agents by tmux session. Sessions are ordered by
// their most urgent agent, and a session line carries the pane of that agent.
// A session line is only the name: it is a heading, not a row of the table,
// so a long name cannot push anything out of line.
func renderTree(agents []agent.Agent, color bool, now time.Time) string {
	var b strings.Builder
	first := map[string]int{}
	for i, a := range agents {
		if _, ok := first[a.Session]; !ok {
			first[a.Session] = i
		}
	}
	agents = slices.Clone(agents)
	slices.SortStableFunc(agents, func(a, b agent.Agent) int {
		return cmp.Compare(first[a.Session], first[b.Session])
	})

	lines := table(agents, func(a agent.Agent) string { return a.Window }, color, now)
	titles := "   " + lines[0]
	if color {
		titles = paint("90", titles)
	}
	fmt.Fprintln(&b, titlesID+"\t"+titles)
	for i, a := range agents {
		session := a.Session
		if i == 0 || agents[i-1].Session != session {
			name := session
			if color {
				name = paint("1", name)
			}
			fmt.Fprintln(&b, a.Pane+"\t"+name)
		}
		branch := "├─ "
		if i == len(agents)-1 || agents[i+1].Session != session {
			branch = "└─ "
		}
		fmt.Fprintln(&b, a.Pane+"\t"+branch+lines[i+1])
	}
	return b.String()
}

func age(since, now time.Time) string {
	if since.IsZero() {
		return "-"
	}
	switch d := now.Sub(since); {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}
