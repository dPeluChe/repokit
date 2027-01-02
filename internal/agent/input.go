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
	Turn       string          `json:"turn_id"` // only Codex sends it
	Mode       string          `json:"permission_mode"`
	Source     string          `json:"source"`           // SessionStart: startup, resume, clear, compact or fork
	Again      bool            `json:"stop_hook_active"` // Stop: this hook already spoke in this turn
	Background json.RawMessage `json:"background_tasks"`
	Tool       string          `json:"tool_name"`
	Raw        json.RawMessage `json:"tool_input"`

	in     input
	unread error
}

// Read decodes one call.
func Read(r io.Reader) (c Call, err error) {
	if err = json.NewDecoder(r).Decode(&c); err != nil {
		return c, fmt.Errorf("could not read the agent's call: %w", err)
	}
	if slices.Contains(watchedTools, c.Tool) { // another tool's input has its own shape
		c.unread = json.Unmarshal(c.Raw, &c.in)
	}
	return c, nil
}

// Command is the shell command of a Bash call.
func (c Call) Command() string {
	if c.Tool != "Bash" {
		return ""
	}
	return c.in.Command
}

// Folders are where the call acts: around the files it writes, or where a command runs.
func (c Call) Folders() (dirs []string) {
	if c.Tool == "Bash" {
		return []string{c.Dir}
	}
	for _, w := range c.writes() {
		dirs = append(dirs, filepath.Dir(w.path))
	}
	return dirs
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

// Ask leaves the call to the person, with the reason in front of them.
func (c Call) Ask(out io.Writer, question string) error {
	return json.NewEncoder(out).Encode(map[string]any{"hookSpecificOutput": map[string]string{
		"hookEventName": "PreToolUse", "permissionDecision": "ask", "permissionDecisionReason": question,
	}})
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

// asks is true when the agent can put a question to a person. Codex has no such answer, and
// a session that skips permissions may run the call without asking.
func (c Call) asks() bool {
	return c.Turn == "" && c.Mode != "bypassPermissions" && c.Mode != "dontAsk" && os.Getenv(claudeProject) != ""
}

// Claude Code sets it for its hooks: the folder the session started in.
const claudeProject = "CLAUDE_PROJECT_DIR"

// Guard reports whether to stop the tool call, or what to ask the person before it runs.
func (c Call) Guard(out io.Writer, s Scanner, p Place) (blocked bool, question string, err error) {
	if os.Getenv("REPOKIT_GUARD") == "off" {
		return false, "", nil
	}
	if c.unread != nil {
		return false, "", fmt.Errorf("agent guard could not read the %s call: %w", c.Tool, c.unread)
	}
	if c.Tool == "Bash" {
		blocked, asked, let := command(c.in.Command, c.Dir, p)
		if blocked.What == "" && c.asks() {
			return false, toAsk(asked, let), nil
		}
		way := "Only if the person you work for approves it: put " + Off + " right in front of that command."
		if !c.asks() { // nobody would see the question, so the agent would approve itself
			way = "Nobody can approve it in this session. If it has to run, ask the person you work for to run it in a terminal of their own."
			if asked = append(asked, let...); blocked.What == "" && len(asked) > 0 {
				blocked = asked[0]
			}
		}
		if blocked.What == "" {
			return false, "", nil
		}
		fmt.Fprintf(out, "BLOCKED by repokit: %s\n%s\n%s\n", blocked.What, blocked.Instead, way)
		return true, "", nil
	}
	for _, w := range c.writes() {
		if s.IsEnv(w.path) {
			fmt.Fprintf(out, "BLOCKED by repokit: %s holds real keys\nWrite .env.example with placeholders and let the person fill in the .env.\n", w.path)
			return true, "", nil
		}
		rule, err := s.Secret(w.path, w.text)
		if err != nil {
			return false, "", err
		}
		if rule != "" {
			fmt.Fprintf(out, "BLOCKED by repokit: a possible secret (%s) going into %s\nRead it from an environment variable. In a test, use an obvious placeholder such as <your-token>.\n", rule, w.path)
			return true, "", nil
		}
	}
	return false, "", nil
}

func toAsk(asked, let []verdict) string {
	var say []string
	for _, v := range asked {
		say = append(say, "repokit: "+v.What+". What it deletes does not come back: say yes only if you know what goes.")
	}
	for _, v := range let {
		say = append(say, "repokit: the agent asks to go past a rule. "+v.What+". "+v.Instead)
	}
	return strings.Join(slices.Compact(say), "\n")
}

func (c Call) writes() (ws []write) {
	in := c.in
	switch c.Tool {
	case "Write":
		ws = append(ws, write{in.FilePath, in.Content})
	case "Edit":
		ws = append(ws, write{in.FilePath, in.NewString})
	case "MultiEdit":
		w := write{path: in.FilePath}
		for _, ed := range in.Edits {
			w.text += ed.NewString + "\n"
		}
		ws = append(ws, w)
	case "NotebookEdit":
		ws = append(ws, write{in.NotebookPath, in.NewSource})
	case "apply_patch":
		ws = patch(in.Command)
	}
	for i := range ws {
		if !filepath.IsAbs(ws[i].path) {
			ws[i].path = filepath.Join(c.Dir, ws[i].path)
		}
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
