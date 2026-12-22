package agent

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
)

type event struct {
	Tool  string          `json:"tool_name"`
	Input json.RawMessage `json:"tool_input"`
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

// Handle reads one tool call from Claude Code or Codex and reports whether to stop it.
func Handle(call io.Reader, out io.Writer, s Scanner) (blocked bool, err error) {
	var e event
	if err := json.NewDecoder(call).Decode(&e); err != nil {
		return false, fmt.Errorf("agent guard could not read the tool call: %w", err)
	}
	if !slices.Contains(watchedTools, e.Tool) {
		return false, nil // another tool's input has its own shape
	}
	if os.Getenv("REPOKIT_GUARD") == "off" {
		return false, nil
	}
	var in input
	if err := json.Unmarshal(e.Input, &in); err != nil {
		return false, fmt.Errorf("agent guard could not read the %s call: %w", e.Tool, err)
	}
	if e.Tool == "Bash" {
		v, stop := command(in.Command)
		if !stop {
			return false, nil
		}
		fmt.Fprintf(out, "BLOCKED by repokit: %s\n%s\nOnly if the person you work for approves this exact command: put %s in front of it.\n", v.What, v.Instead, Off)
		return true, nil
	}
	for _, w := range writes(e.Tool, in) {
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
