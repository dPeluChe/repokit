package agent

import (
	"regexp"
	"slices"
	"strings"
)

var heredoc = regexp.MustCompile(`^<<-?\s*(['"]?)(\w+)`)

// opened is the delimiter of the heredoc that a line starts, and the quote that it leaves open.
func opened(line string, quote byte) (end string, open byte) {
	for i := 0; i < len(line); i++ {
		switch c := line[i]; {
		case c == '\\' && quote != '\'':
			i++
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case strings.HasPrefix(line[i:], "<<<"):
			i += 2
		case c == '<' && end == "":
			if m := heredoc.FindStringSubmatch(line[i:]); m != nil {
				end, i = m[2], i+len(m[0])-1
				if m[1] != "" {
					i++ // the quote that closes the delimiter
				}
			}
		}
	}
	return end, quote
}

// split is the fallback for what the bash parser cannot read: commands and their words,
// with quotes kept together and heredoc bodies left out.
func split(src string) (cmds [][]string) {
	var kept []string
	lines := strings.Split(src, "\n")
	var inside byte
	for i := 0; i < len(lines); i++ {
		kept = append(kept, lines[i])
		var end string
		if end, inside = opened(lines[i], inside); end == "" {
			continue
		}
		// one that never ends leaves nothing out: better to read text as commands than to miss one
		if n := slices.IndexFunc(lines[i+1:], func(l string) bool { return strings.TrimSpace(l) == end }); n >= 0 {
			i += n + 1
		}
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
	escaped := false
	for _, r := range strings.Join(kept, "\n") {
		switch {
		case escaped:
			if escaped = false; r != '\n' {
				word.WriteRune(r)
				open = true
			}
		case r == '\\' && quote != '\'':
			escaped = true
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
