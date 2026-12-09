package claude

import (
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/cbrgm/tmux-agentizer/internal/integration"
	"github.com/cbrgm/tmux-agentizer/internal/jsonfile"
	"github.com/cbrgm/tmux-agentizer/internal/tmux"
)

func settingsPath() (string, error) {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return filepath.Join(dir, "settings.json"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".claude", "settings.json"), nil
}

// hookFile is a JSON file of commands per lifecycle event, as Claude Code
// keeps them in its settings. Other agents took the format over, so it is
// described by what differs between them.
type hookFile struct {
	name   string
	path   func() (string, error)
	events []string
}

// Hooks builds the hooks of an agent that uses Claude Code's hook format:
// the same event names and fields, and a JSON file with the same nesting at
// path. Codex is one.
func Hooks(name string, path func() (string, error), events []string) *integration.Hooks {
	f := hookFile{name, path, events}
	return &integration.Hooks{Translate: translate, Install: f.install, Uninstall: f.uninstall, Missing: f.missing}
}

func (f hookFile) ours(command string) bool {
	return strings.Contains(command, "tmux-agentizer") && strings.Contains(command, "hook "+f.name)
}

// command is what the agent runs through a shell for every event.
func (f hookFile) command(binary string) string {
	return tmux.ShellWord(binary) + " hook " + f.name
}

// The settings file nests hooks as event -> groups -> commands.
func (f hookFile) install(binary string) (string, error) {
	path, err := f.path()
	if err != nil {
		return "", err
	}
	// An agent that never ran has no configuration directory yet.
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return path, err
	}
	command := f.command(binary)
	return path, jsonfile.Edit(path, func(settings *jsonfile.Object) error {
		hooks, err := jsonfile.Child[jsonfile.Object](*settings, "hooks")
		if err != nil {
			return err
		}
		for _, event := range f.events {
			groups, err := jsonfile.Child[[]jsonfile.Object](hooks, event)
			if err != nil {
				return err
			}
			present, err := f.repoint(groups, command)
			if err != nil {
				return err
			}
			if present {
				if err := hooks.Set(event, groups); err != nil {
					return err
				}
				continue
			}
			var entry jsonfile.Object
			if err := errors.Join(entry.Set("type", "command"), entry.Set("command", command)); err != nil {
				return err
			}
			var group jsonfile.Object
			if err := group.Set("hooks", []jsonfile.Object{entry}); err != nil {
				return err
			}
			if err := hooks.Set(event, append(groups, group)); err != nil {
				return err
			}
		}
		return settings.Set("hooks", hooks)
	})
}

func (f hookFile) uninstall() (string, error) {
	path, err := f.path()
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(path); err != nil {
		return path, jsonfile.IgnoreMissing(err)
	}
	return path, jsonfile.Edit(path, func(settings *jsonfile.Object) error {
		hooks, err := jsonfile.Child[jsonfile.Object](*settings, "hooks")
		if err != nil {
			return err
		}
		for _, event := range hooks.Keys() {
			groups, err := jsonfile.Child[[]jsonfile.Object](hooks, event)
			if err != nil {
				return err
			}
			var kept []jsonfile.Object
			for _, group := range groups {
				commands, err := jsonfile.Child[[]jsonfile.Object](group, "hooks")
				if err != nil {
					return err
				}
				rest, removed, err := dropCommands(commands, f.ours)
				if err != nil {
					return err
				}
				switch {
				case !removed:
					kept = append(kept, group)
				case len(rest) > 0:
					if err := group.Set("hooks", rest); err != nil {
						return err
					}
					kept = append(kept, group)
				}
			}
			if len(kept) == 0 {
				hooks.Del(event)
			} else if err := hooks.Set(event, kept); err != nil {
				return err
			}
		}
		if len(hooks) == 0 {
			settings.Del("hooks")
			return nil
		}
		return settings.Set("hooks", hooks)
	})
}

func (f hookFile) missing() (string, []string, error) {
	path, err := f.path()
	if err != nil {
		return "", nil, err
	}
	data, err := os.ReadFile(path)
	if jsonfile.IgnoreMissing(err) != nil {
		return path, nil, err
	}
	var settings jsonfile.Object
	if len(data) > 0 {
		if err := json.Unmarshal(data, &settings); err != nil {
			return path, nil, err
		}
	}
	hooks, err := jsonfile.Child[jsonfile.Object](settings, "hooks")
	if err != nil {
		return path, nil, err
	}
	var absent []string
	for _, event := range f.events {
		groups, err := jsonfile.Child[[]jsonfile.Object](hooks, event)
		if err != nil {
			return path, nil, err
		}
		if present, err := anyCommand(groups, f.ours); err != nil {
			return path, nil, err
		} else if !present {
			absent = append(absent, event)
		}
	}
	return path, absent, nil
}

// repoint makes every hook of ours in groups call command, and reports
// whether there was one. The binary may have moved since the last install.
func (f hookFile) repoint(groups []jsonfile.Object, command string) (bool, error) {
	found := false
	for g := range groups {
		entries, err := jsonfile.Child[[]jsonfile.Object](groups[g], "hooks")
		if err != nil {
			return false, err
		}
		mine := false
		for e := range entries {
			current, err := commandOf(entries[e])
			if err != nil {
				return false, err
			}
			if f.ours(current) {
				mine = true
				if err := entries[e].Set("command", command); err != nil {
					return false, err
				}
			}
		}
		if mine {
			found = true
			if err := groups[g].Set("hooks", entries); err != nil {
				return false, err
			}
		}
	}
	return found, nil
}

func commandOf(entry jsonfile.Object) (string, error) {
	return jsonfile.Child[string](entry, "command")
}

func anyCommand(groups []jsonfile.Object, match func(string) bool) (bool, error) {
	for _, group := range groups {
		commands, err := jsonfile.Child[[]jsonfile.Object](group, "hooks")
		if err != nil {
			return false, err
		}
		_, removed, err := dropCommands(commands, match)
		if err != nil || removed {
			return removed, err
		}
	}
	return false, nil
}

func dropCommands(commands []jsonfile.Object, match func(string) bool) (rest []jsonfile.Object, removed bool, err error) {
	for _, entry := range commands {
		command, err := commandOf(entry)
		if err != nil {
			return nil, false, err
		}
		if match(command) {
			removed = true
			continue
		}
		rest = append(rest, entry)
	}
	return rest, removed, nil
}
