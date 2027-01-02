package agent

import (
	"os"
	"regexp"
	"slices"
	"strings"
)

var (
	heredoc = regexp.MustCompile(`^<<-?\s*(['"]?)(\w+)`)
	feeds   = regexp.MustCompile(`(^|[\s;&|({/])(ba|z|da|k)?sh\b[^;&|]*<<`) // a shell runs what it is given
)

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
// with quotes kept together and heredoc bodies left out. fed are the bodies for a shell.
func split(src string) (cmds [][]string, fed []string) {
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
			if feeds.MatchString(lines[i]) {
				fed = append(fed, strings.Join(lines[i+1:i+1+n], "\n"))
			}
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
	return cmds, fed
}

var (
	opens      = []string{"{", "!", "if", "then", "elif", "else", "while", "until", "do"}
	assignment = regexp.MustCompile(`^(\w+)=(.*)$`)
)

// byHand reads what neither bash nor zsh can, rather than let it through.
func (p *parser) byHand(src string) {
	value := func(w string) string {
		if w == "~" || strings.HasPrefix(w, "~/") {
			w = "$HOME" + w[1:]
		}
		w = os.Expand(w, func(name string) string {
			if v := p.vars[name]; len(v) > 0 {
				return v[0]
			}
			return unread
		})
		if i := strings.IndexAny(w, "$`{"); i >= 0 {
			w = w[:i] + unread
		}
		return w
	}
	cmds, fed := split(src)
	for _, words := range cmds {
		for len(words) > 1 && slices.Contains(opens, words[0]) {
			words = words[1:]
		}
		if i := slices.Index(words, "]]"); words[0] == "[[" && i >= 0 && i+1 < len(words) { // `if [[ x ]] git push`, of zsh
			words = words[i+1:]
		}
		k := fromFields(words)
		set := func(w string) (name string) {
			m := assignment.FindStringSubmatch(w)
			if m == nil {
				return w
			}
			p.vars[m[1]] = []string{value(m[2])}
			return m[1]
		}
		if name := k.name(); slices.Contains([]string{"export", "declare", "typeset", "local", "readonly"}, name) {
			sends := exports(name, k.args[1:])
			for _, w := range k.args[1:] {
				if name := set(w); sends {
					p.sent = either(p.sent, []string{name})
				}
			}
		}
		for _, w := range k.args {
			k.full = append(k.full, []string{value(w)})
		}
		p.add(k)
		if len(k.args) == 0 {
			for _, e := range k.env {
				set(e)
			}
			continue
		}
		var given []string
		if i := slices.Index(words, "<<<"); i >= 0 && i+1 < len(words) {
			given = words[i+1 : i+2]
		}
		p.launch(p.calls[len(p.calls)-1], given, func(_ int, e string) { set(e) })
	}
	for _, text := range fed {
		p.apart(func() { p.parse(text) })
	}
}
