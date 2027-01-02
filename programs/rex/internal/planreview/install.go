package planreview

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// The events of the hook, with the tool that each one is for. claude.nix has
// the same ones for computers with Nix.
var hookEvents = []struct{ name, matcher string }{
	{"PermissionRequest", "ExitPlanMode"}, {"PostToolUse", "ExitPlanMode"}, {"Stop", ""},
}

type hookGroup struct {
	Matcher string        `json:"matcher,omitempty"`
	Hooks   []hookCommand `json:"hooks"`
}

type hookCommand struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Timeout int    `json:"timeout"`
}

// SettingsPath returns the settings file of the user's Claude Code.
func SettingsPath() (string, error) {
	folder := os.Getenv("CLAUDE_CONFIG_DIR")
	if folder == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		folder = filepath.Join(home, ".claude")
	}
	return filepath.Join(folder, "settings.json"), nil
}

// InstallHook adds the hook to a settings file of Claude Code, in place of an
// older one. An empty program only takes it out. Everything else in the file
// stays, in the same order.
func InstallHook(path, program string) error {
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
	}
	contents, err := os.ReadFile(path)
	mode := fs.FileMode(0o600)
	if errors.Is(err, fs.ErrNotExist) {
		contents = []byte("{}")
	} else if err != nil {
		return err
	} else if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	changed, err := withHook(contents, program)
	if err != nil {
		return fmt.Errorf("%s was not changed: %w", path, err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".settings-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(changed)
	if err := errors.Join(err, file.Chmod(mode), file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

func withHook(contents []byte, program string) ([]byte, error) {
	settings, err := readObject(contents)
	if err != nil {
		return nil, err
	}
	hooks := object{}
	if value, found := settings.get("hooks"); found {
		if hooks, err = readObject(value); err != nil {
			return nil, fmt.Errorf("hooks: %w", err)
		}
	}
	for _, event := range hookEvents {
		var groups []json.RawMessage
		if value, found := hooks.get(event.name); found {
			if err := json.Unmarshal(value, &groups); err != nil {
				return nil, fmt.Errorf("hooks.%s: %w", event.name, err)
			}
		}
		groups = slices.DeleteFunc(groups, ours)
		if program != "" {
			command := "'" + strings.ReplaceAll(program, "'", `'\''`) + "' --hook"
			// A plan can wait for a week.
			group, err := encode(hookGroup{event.matcher, []hookCommand{{"command", command, 604800}}})
			if err != nil {
				return nil, err
			}
			groups = append(groups, group)
		}
		if len(groups) == 0 {
			hooks.drop(event.name)
			continue
		}
		value, err := encode(groups)
		if err != nil {
			return nil, err
		}
		hooks.set(event.name, value)
	}
	if len(hooks) == 0 {
		settings.drop("hooks")
	} else {
		settings.set("hooks", hooks.bytes())
	}
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, settings.bytes(), "", "  "); err != nil {
		return nil, err
	}
	pretty.WriteByte('\n')
	return pretty.Bytes(), nil
}

// ours says if a group holds only this hook.
func ours(raw json.RawMessage) bool {
	var group hookGroup
	if json.Unmarshal(raw, &group) != nil || len(group.Hooks) != 1 {
		return false
	}
	program, found := strings.CutSuffix(group.Hooks[0].Command, " --hook")
	return found && filepath.Base(strings.Trim(program, `'"`)) == "rex-plans"
}

// object is a JSON object that keeps the order of its fields.
type object []field

type field struct {
	name  string
	value json.RawMessage
}

func readObject(contents []byte) (object, error) {
	if !json.Valid(contents) {
		return nil, errors.New("it is not valid JSON")
	}
	decoder := json.NewDecoder(bytes.NewReader(contents))
	if start, err := decoder.Token(); err != nil || start != json.Delim('{') {
		return nil, errors.New("it is not a JSON object")
	}
	fields := object{}
	for decoder.More() {
		name, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, err
		}
		fields.set(name.(string), value)
	}
	return fields, nil
}

func (fields object) get(name string) (json.RawMessage, bool) {
	for _, field := range fields {
		if field.name == name {
			return field.value, true
		}
	}
	return nil, false
}

func (fields *object) set(name string, value json.RawMessage) {
	for index := range *fields {
		if (*fields)[index].name == name {
			(*fields)[index].value = value
			return
		}
	}
	*fields = append(*fields, field{name, value})
}

func (fields *object) drop(name string) {
	*fields = slices.DeleteFunc(*fields, func(field field) bool { return field.name == name })
}

func (fields object) bytes() []byte {
	var text bytes.Buffer
	text.WriteByte('{')
	for index, field := range fields {
		if index > 0 {
			text.WriteByte(',')
		}
		name, _ := encode(field.name) // A string always encodes.
		text.Write(name)
		text.WriteByte(':')
		text.Write(field.value)
	}
	text.WriteByte('}')
	return text.Bytes()
}

// encode leaves characters such as & as they are, because people read the file.
func encode(value any) ([]byte, error) {
	var text bytes.Buffer
	encoder := json.NewEncoder(&text)
	encoder.SetEscapeHTML(false)
	err := encoder.Encode(value)
	return bytes.TrimSpace(text.Bytes()), err
}
