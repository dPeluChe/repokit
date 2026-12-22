package hooks

import (
	"os"
	"regexp"
	"strings"
)

const (
	agents = `claude|anthropic|devin|codex|openai|chatgpt|gpt-[0-9][0-9.]*|copilot|cursor|windsurf|gemini|agy|antigravity|opencode|kiro|aider`
	// what follows an agent's name in its signature; a surname is none of these
	product = `code|cli|agent|ai|bot|codex|swe|coding|integration|opus|sonnet|haiku|fable|mythos|pro|flash|max|assist|connector|preview|autofix|powered|by|chatgpt|gpt-[0-9][0-9.]*|v?[0-9][0-9.]*`
	mails   = `noreply@anthropic\.com|cursoragent@cursor\.com|(?:codex|noreply)@openai\.com|devin-ai-integration\[bot\]@[^>]*|(?:[0-9]+\+)?copilot@users\.noreply\.github\.com`
)

// A person called Claude Dupont stays: only a name that is the agent's and nothing else
// counts, or the agent's own address. Prose that goes on after a footer's words is kept.
var signature = regexp.MustCompile(`(?i)` +
	`^\s*co-authored-by:\s*(?:(?:github|google|openai|anthropic)[\s-]+)?(?:` + agents + `)(?:[\s-]+(?:` + product + `)|\s*\[bot\]|\s*\([^)]*\))*\s*(?:<.*)?$` +
	`|^\s*co-authored-by:\s*(?:[\w-]+-)?(?:` + agents + `)(?:-[\w-]+)?\[bot\]` +
	`|^\s*co-authored-by:.*<(?:` + mails + `)>` +
	`|^[^[:alnum:]]*(?:generated|created) (?:with|by)\s+\[?(?:` + agents + `)(?:\s+(?:` + product + `))*\]?(?:\s*\([^)]*\))?\s*\.?\s*$` +
	`|^\s*🤖\s*generated with`)

// stripSignatures removes the agent's signature lines and says how many there were. A
// message made only of them is left alone: git would abort an empty commit.
func stripSignatures(msg string) (string, int) {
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
	out, n := stripSignatures(string(b))
	if n == 0 {
		return 0, nil
	}
	return n, os.WriteFile(path, []byte(out), 0o644)
}
