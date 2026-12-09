// Package pi integrates pi. Pi has no hook commands, it loads extensions:
// one file that listens to its events and calls "tmux-agentizer report"
// itself. So there is nothing to translate here, only that file to install.
package pi

import (
	_ "embed"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/cbrgm/tmux-agentizer/internal/integration"
	"github.com/cbrgm/tmux-agentizer/internal/jsonfile"
)

// Integration is what the registry lists for pi.
var Integration = integration.Integration{
	Name: "pi",
	Hooks: &integration.Hooks{
		Install:   install,
		Uninstall: uninstall,
		Missing:   missing,
	},
}

//go:embed extension.ts
var extension string

const marker = `"tmux-agentizer install pi"`

// The one line of the extension that differs between installs.
var binLine = regexp.MustCompile(`(?m)^const bin = .*;$`)

func extensionPath() (string, error) {
	dir := os.Getenv("PI_CODING_AGENT_DIR")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, ".pi", "agent")
	}
	return filepath.Join(dir, "extensions", "tmux-agentizer.ts"), nil
}

func install(binary string) (string, error) {
	path, err := extensionPath()
	if err != nil {
		return "", err
	}
	want := binLine.ReplaceAllLiteralString(extension, "const bin = "+strconv.Quote(binary)+";")
	if have, err := os.ReadFile(path); err == nil && string(have) == want {
		return path, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return path, err
	}
	return path, os.WriteFile(path, []byte(want), 0o644)
}

func uninstall() (string, error) {
	path, err := extensionPath()
	if err != nil {
		return "", err
	}
	have, err := os.ReadFile(path)
	if err != nil {
		return path, jsonfile.IgnoreMissing(err)
	}
	if !strings.Contains(string(have), marker) {
		return path, errors.New("the file is not the one install wrote, it is left alone")
	}
	return path, os.Remove(path)
}

// missing compares the installed file with the one this version would
// write, apart from the path of the binary.
func missing() (string, []string, error) {
	path, err := extensionPath()
	if err != nil {
		return "", nil, err
	}
	have, err := os.ReadFile(path)
	switch same := binLine.ReplaceAllLiteralString(string(have), "") == binLine.ReplaceAllLiteralString(extension, ""); {
	case errors.Is(err, os.ErrNotExist):
		return path, []string{"the extension"}, nil
	case err != nil:
		return path, nil, err
	case !same:
		return path, []string{"the current version of the extension"}, nil
	}
	return path, nil, nil
}
