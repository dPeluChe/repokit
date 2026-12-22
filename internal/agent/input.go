package agent

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Call is what Claude Code and Codex send to a hook: the same fields in both.
type Call struct {
	Event      string          `json:"hook_event_name"`
	Session    string          `json:"session_id"`
	Dir        string          `json:"cwd"`
	Source     string          `json:"source"`           // SessionStart: startup, resume, clear, compact or fork
	Again      bool            `json:"stop_hook_active"` // Stop: this hook already spoke in this turn
	Background json.RawMessage `json:"background_tasks"`
	Tool       string          `json:"tool_name"`
	Input      json.RawMessage `json:"tool_input"`
}

// Read decodes one call.
func Read(r io.Reader) (c Call, err error) {
	if err = json.NewDecoder(r).Decode(&c); err != nil {
		err = fmt.Errorf("could not read the agent's call: %w", err)
	}
	return c, err
}

// Command is the shell command of a Bash call.
func (c Call) Command() string {
	var in input
	if c.Tool != "Bash" || json.Unmarshal(c.Input, &in) != nil {
		return ""
	}
	return in.Command
}

// Paths are where the call acts: the files it writes, or the folder a command runs in.
func (c Call) Paths() (paths []string) {
	var in input
	if !slices.Contains(watchedTools, c.Tool) || json.Unmarshal(c.Input, &in) != nil {
		return nil
	}
	if c.Tool == "Bash" {
		return []string{c.Dir}
	}
	for _, w := range writes(c.Tool, in) {
		if !filepath.IsAbs(w.path) {
			w.path = filepath.Join(c.Dir, w.path)
		}
		paths = append(paths, filepath.Dir(w.path))
	}
	return paths
}

// Waiting is true when the turn ends only until a subagent comes back.
func (c Call) Waiting() bool {
	var tasks []struct{ Type string }
	_ = json.Unmarshal(c.Background, &tasks)
	return slices.ContainsFunc(tasks, func(t struct{ Type string }) bool { return t.Type == "subagent" || t.Type == "workflow" })
}

// Answer writes text for the agent to read, in the shape the event takes.
func (c Call) Answer(out io.Writer, text string) error {
	if text == "" {
		return nil
	}
	var v any = map[string]any{"hookSpecificOutput": map[string]string{"hookEventName": c.Event, "additionalContext": text}}
	if c.Event == "Stop" {
		v = map[string]string{"decision": "block", "reason": text} // the one form both agents take
	}
	return json.NewEncoder(out).Encode(v)
}

type input struct {
	Command      string `json:"command"`
	FilePath     string `json:"file_path"`
	NotebookPath string `json:"notebook_path"`
	Content      string `json:"content"`
	NewString    string `json:"new_string"`
	NewSource    string `json:"new_source"`
	Edits        []struct {
		NewString string `json:"new_string"`
	} `json:"edits"`
}

var watchedTools = []string{"Bash", "Write", "Edit", "MultiEdit", "NotebookEdit", "apply_patch"}

type write struct{ path, text string }

// Scanner finds a secret in text; IsEnv says whether a path is a real .env file.
type Scanner struct {
	Secret func(path, text string) (rule string, err error)
	IsEnv  func(path string) bool
}

// Guard reports whether to stop the tool call.
func (c Call) Guard(out io.Writer, s Scanner) (blocked bool, err error) {
	if !slices.Contains(watchedTools, c.Tool) {
		return false, nil // another tool's input has its own shape
	}
	if os.Getenv("REPOKIT_GUARD") == "off" {
		return false, nil
	}
	var in input
	if err := json.Unmarshal(c.Input, &in); err != nil {
		return false, fmt.Errorf("agent guard could not read the %s call: %w", c.Tool, err)
	}
	if c.Tool == "Bash" {
		v, stop := command(in.Command)
		if !stop {
			return false, nil
		}
		fmt.Fprintf(out, "BLOCKED by repokit: %s\n%s\nOnly if the person you work for approves this exact command: put %s in front of it.\n", v.What, v.Instead, Off)
		return true, nil
	}
	for _, w := range writes(c.Tool, in) {
		if s.IsEnv(w.path) {
			fmt.Fprintf(out, "BLOCKED by repokit: %s holds real keys\nWrite .env.example with placeholders and let the person fill in the .env.\n", w.path)
			return true, nil
		}
		rule, err := s.Secret(w.path, w.text)
		if err != nil {
			return false, err
		}
		if rule != "" {
			fmt.Fprintf(out, "BLOCKED by repokit: a possible secret (%s) going into %s\nRead it from an environment variable. In a test, use an obvious placeholder such as <your-token>.\n", rule, w.path)
			return true, nil
		}
	}
	return false, nil
}

func writes(tool string, in input) (ws []write) {
	switch tool {
	case "Write":
		ws = append(ws, write{in.FilePath, in.Content})
	case "Edit":
		ws = append(ws, write{in.FilePath, in.NewString})
	case "MultiEdit":
		for _, ed := range in.Edits {
			ws = append(ws, write{in.FilePath, ed.NewString})
		}
	case "NotebookEdit":
		ws = append(ws, write{in.NotebookPath, in.NewSource})
	case "apply_patch":
		ws = patch(in.Command)
	}
	return ws
}

// patch reads the files and added lines of a Codex patch.
func patch(text string) (ws []write) {
	for l := range strings.SplitSeq(text, "\n") {
		for _, p := range []string{"*** Add File: ", "*** Update File: ", "*** Move to: "} {
			if file, ok := strings.CutPrefix(l, p); ok {
				ws = append(ws, write{path: strings.TrimSpace(file)})
			}
		}
		if added, ok := strings.CutPrefix(l, "+"); ok && len(ws) > 0 {
			ws[len(ws)-1].text += added + "\n"
		}
	}
	return ws
}
