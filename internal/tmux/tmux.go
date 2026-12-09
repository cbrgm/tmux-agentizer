// Package tmux runs the tmux command line client.
package tmux

import (
	"bytes"
	"cmp"
	"fmt"
	"os/exec"
	"strings"
)

type Client func(stdin string, args ...string) (string, error)

func (c Client) Run(args ...string) (string, error) {
	return c("", args...)
}

func Exec(stdin string, args ...string) (string, error) {
	cmd := exec.Command("tmux", args...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("tmux %s: %s", args[0], cmp.Or(strings.TrimSpace(stderr.String()), err.Error()))
	}
	return strings.TrimRight(string(out), "\n"), nil
}

func Chain(cmds ...[]string) []string {
	var args []string
	for i, c := range cmds {
		if i > 0 {
			args = append(args, ";")
		}
		args = append(args, c...)
	}
	return args
}

// ShellQuote quotes s as a single word for sh.
func ShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// ShellWord returns s as one word for sh, quoted only if it needs to be, so
// a plain command name stays readable in a configuration file.
func ShellWord(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_./-") == "" {
		return s
	}
	return ShellQuote(s)
}
