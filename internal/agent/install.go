package agent

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/tidwall/gjson"
	"github.com/tidwall/pretty"
	"github.com/tidwall/sjson"
)

// Agents are the settings files with hooks and the tools the guard watches in each.
func Agents(home string) map[string]string {
	codex := os.Getenv("CODEX_HOME")
	if codex == "" {
		codex = filepath.Join(home, ".codex")
	}
	return map[string]string{
		filepath.Join(home, ".claude", "settings.json"): "Bash|Edit|Write|MultiEdit|NotebookEdit",
		filepath.Join(codex, "hooks.json"):              "Bash|apply_patch",
	}
}

const (
	mark    = " agent"
	ours    = "/repokit'" + mark // from any folder
	timeout = 30                 // seconds: an agent waits up to ten minutes for a hook that hangs
)

var events = []string{"PreToolUse", "PostToolUse", "SessionStart", "Stop"}

func replaced(command, bin string) bool {
	return strings.Contains(command, "hooks-harness/git-guard.sh") || strings.Contains(command, "hooks-harness/secret-guard.sh") ||
		command == bin+mark || strings.HasSuffix(command, ours)
}

// Install puts our hook in one settings file, in place of flowkit's, and leaves every
// other hook alone. bin empty removes it. It returns false when the agent is not here.
func Install(file, matcher, bin string) (bool, error) {
	if _, err := os.Stat(filepath.Dir(file)); err != nil {
		return false, nil
	}
	if real, err := filepath.EvalSymlinks(file); err == nil {
		file = real // settings kept in a dotfiles repo stay there
	}
	old, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if len(strings.TrimSpace(string(old))) == 0 {
		old = []byte("{}")
	}
	if !gjson.ValidBytes(old) {
		return false, errors.New(file + " is not valid JSON: nothing changed")
	}
	next := old
	for _, e := range events {
		if next, err = remove(next, "hooks."+e, bin); err != nil {
			return false, err
		}
		if bin == "" {
			continue
		}
		group := map[string]any{"hooks": []any{map[string]any{"type": "command", "command": bin + mark, "timeout": timeout}}}
		switch e {
		case "PreToolUse":
			group["matcher"] = matcher
		case "PostToolUse":
			group["matcher"] = "Bash"
		}
		if next, err = sjson.SetBytes(next, "hooks."+e+".-1", group); err != nil {
			return false, err
		}
	}
	next = pretty.PrettyOptions(next, &pretty.Options{Indent: "  ", Width: -1})
	if string(next) == string(old) {
		return true, nil
	}
	mode := os.FileMode(0o600)
	if info, err := os.Stat(file); err == nil {
		mode = info.Mode()
		if backup := file + ".before-repokit"; !exists(backup) { // the first copy is the one from before repokit
			if err := os.WriteFile(backup, old, mode); err != nil {
				return false, err
			}
		}
	}
	tmp := file + ".repokit-tmp"
	if err := os.WriteFile(tmp, next, mode); err != nil {
		return false, err
	}
	return true, os.Rename(tmp, file)
}

// remove takes our hook out of one event, and flowkit's.
func remove(next []byte, at, bin string) (_ []byte, err error) {
	groups := gjson.GetBytes(next, at).Array()
	kept := len(groups)
	for i := len(groups) - 1; i >= 0; i-- {
		hooks := groups[i].Get("hooks").Array()
		left := len(hooks)
		for j := len(hooks) - 1; j >= 0; j-- {
			if !replaced(hooks[j].Get("command").String(), bin) {
				continue
			}
			left--
			if next, err = sjson.DeleteBytes(next, jsonPath(at, i, "hooks", j)); err != nil {
				return nil, err
			}
		}
		if left == 0 && len(hooks) > 0 {
			kept--
			if next, err = sjson.DeleteBytes(next, jsonPath(at, i)); err != nil {
				return nil, err
			}
		}
	}
	if kept == 0 && len(groups) > 0 {
		return sjson.DeleteBytes(next, at)
	}
	return next, nil
}

// Behind is true when the guard is here from a version that knew fewer events.
func Behind(file string) bool {
	b, _ := os.ReadFile(file)
	has := func(e string) bool { return strings.Contains(gjson.GetBytes(b, "hooks."+e).Raw, ours) }
	return has("PreToolUse") && slices.ContainsFunc(events, func(e string) bool { return !has(e) })
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func jsonPath(base string, parts ...any) string {
	for _, p := range parts {
		switch p := p.(type) {
		case int:
			base += "." + strconv.Itoa(p)
		case string:
			base += "." + p
		}
	}
	return base
}
