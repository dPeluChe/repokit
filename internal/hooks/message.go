package hooks

import (
	"os"
	"regexp"
	"strings"
)

const agents = `claude|anthropic|devin|codex|openai|chatgpt|gpt-[0-9][0-9.]*|copilot|cursor|windsurf|gemini|agy|antigravity|opencode|kiro|aider`

// Whole-word names, so a surname like Agyei is never taken for an agent. A footer ends at
// the agent's name plus a product word or a link: prose that goes on is kept.
var signature = regexp.MustCompile(`(?i)` +
	`^\s*co-authored-by:.*(?:^|[^[:alnum:]])(?:` + agents + `)(?:[^[:alnum:]]|$)` +
	`|^[^[:alnum:]]*(?:generated|created) (?:with|by)\s+\[?(?:` + agents + `)(?:\s+(?:code|cli|agent|codex|opus|sonnet|haiku)(?:\s+[0-9.]+)?)*\]?(?:\s*\([^)]*\))?\s*\.?\s*$` +
	`|^\s*🤖\s*generated with`)

// StripSignatures removes the agent's signature lines and says how many there were. A
// message made only of them is left alone: git would abort an empty commit.
func StripSignatures(msg string) (string, int) {
	var kept []string
	removed := 0
	for _, line := range strings.Split(msg, "\n") {
		if signature.MatchString(line) {
			removed++
			continue
		}
		kept = append(kept, line)
	}
	out := strings.TrimRight(strings.Join(kept, "\n"), " \t\r\n")
	if removed == 0 || out == "" {
		return msg, 0
	}
	return out + "\n", removed
}

func stripFile(path string) (int, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	out, n := StripSignatures(string(b))
	if n == 0 {
		return 0, nil
	}
	return n, os.WriteFile(path, []byte(out), 0o644)
}
