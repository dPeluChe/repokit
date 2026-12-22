package agent

import (
	"errors"
	"os"
	"path/filepath"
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

const mark = " agent"

func replaced(command, bin string) bool {
	return strings.Contains(command, "hooks-harness/git-guard.sh") || strings.Contains(command, "hooks-harness/secret-guard.sh") ||
		command == bin+mark || strings.HasSuffix(command, "/repokit'"+mark)
}

// Install puts the guard in one settings file, in place of flowkit's, and leaves every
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
	const at = "hooks.PreToolUse"
	groups := gjson.GetBytes(next, at).Array()
	for i := len(groups) - 1; i >= 0; i-- {
		hooks := groups[i].Get("hooks").Array()
		left := len(hooks)
		for j := len(hooks) - 1; j >= 0; j-- {
			if !replaced(hooks[j].Get("command").String(), bin) {
				continue
			}
			left--
			if next, err = sjson.DeleteBytes(next, jsonPath(at, i, "hooks", j)); err != nil {
				return false, err
			}
		}
		if left == 0 && len(hooks) > 0 {
			if next, err = sjson.DeleteBytes(next, jsonPath(at, i)); err != nil {
				return false, err
			}
		}
	}
	if bin != "" {
		next, err = sjson.SetBytes(next, at+".-1", map[string]any{
			"matcher": matcher, "hooks": []any{map[string]any{"type": "command", "command": bin + mark}}})
		if err != nil {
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
