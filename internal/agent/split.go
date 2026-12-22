package agent

import (
	"regexp"
	"strings"
)

var heredoc = regexp.MustCompile(`<<-?\s*(['"]?)(\w+)`)

// split is the fallback for what the bash parser cannot read: commands and their words,
// with quotes kept together and heredoc bodies left out.
func split(src string) (cmds [][]string) {
	var kept []string
	end := ""
	for l := range strings.SplitSeq(src, "\n") {
		if end != "" {
			if strings.TrimSpace(l) == end {
				end = ""
			}
			continue
		}
		if m := heredoc.FindStringSubmatch(l); m != nil {
			end = m[2]
		}
		kept = append(kept, l)
	}
	var words []string
	var word strings.Builder
	open := false // a word, maybe an empty quoted one
	flush := func() {
		if open {
			words = append(words, word.String())
		}
		word.Reset()
		open = false
	}
	var quote rune
	for _, r := range strings.Join(kept, "\n") {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			word.WriteRune(r)
		case r == '"' || r == '\'':
			quote, open = r, true
		case strings.ContainsRune(";&|()\n", r):
			flush()
			if len(words) > 0 {
				cmds = append(cmds, words)
			}
			words = nil
		case r == ' ' || r == '\t':
			flush()
		default:
			word.WriteRune(r)
			open = true
		}
	}
	flush()
	if len(words) > 0 {
		cmds = append(cmds, words)
	}
	return cmds
}
