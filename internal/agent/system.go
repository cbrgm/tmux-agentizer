package agent

import (
	"os/exec"
	"path/filepath"
	"strings"
)

// shellAlone reports whether a shell is the only process in the foreground
// group of the pane's terminal, which means the agent that marked the pane
// has exited. A shell that only launched the agent, as in sh -c agent, shares
// that group with it and must not count as the agent being gone.
func shellAlone(panePID string) bool {
	out, err := exec.Command("ps", "-o", "tpgid=", "-p", panePID).Output()
	group := strings.TrimSpace(string(out))
	if err != nil || group == "" || group == "0" {
		return false
	}
	all, err := exec.Command("ps", "-A", "-o", "pgid=").Output()
	if err != nil {
		return false
	}
	members := 0
	for line := range strings.SplitSeq(string(all), "\n") {
		if strings.TrimSpace(line) == group {
			members++
		}
	}
	return members == 1
}

// branch is the branch checked out in path, or the short commit id when the
// checkout is detached, as worktrees made by agents often are.
func branch(path string) string {
	for _, args := range [][]string{{"symbolic-ref", "--short", "-q", "HEAD"}, {"rev-parse", "--short", "HEAD"}} {
		out, err := exec.Command("git", append([]string{"-C", path}, args...)...).Output()
		if name := strings.TrimSpace(string(out)); err == nil && name != "" {
			return name
		}
	}
	return ""
}

// sameDir compares two directories by where they lead, since tmux and an
// agent can name one directory through different symlinks.
func sameDir(a, b string) bool {
	resolve := func(dir string) string {
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			return real
		}
		return filepath.Clean(dir)
	}
	return resolve(a) == resolve(b)
}
