package agent

import (
	"maps"
	"regexp"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// whole reads the command. One that breaks the reading is asked about: a guard that ends in a panic stops nothing.
func (p *parser) whole(src string) {
	defer func() { p.lost = recover() != nil || p.lost }()
	p.parse(src)
}

func (p *parser) parse(src string) {
	if p.depth >= maxDepth {
		p.lost = true
		return
	}
	p.depth++
	found := map[string]bool{}
	for src != "" { // macOS agents write for both shells: the one that reads further goes first, each time
		file, rest := read(src, syntax.LangBash)
		if zsh := always.MatchString(src); zsh || rest != "" {
			if other, left := read(src, syntax.LangZsh); len(left) < len(rest) || zsh && len(left) == len(rest) {
				file, rest = other, left
			}
		}
		maps.Copy(found, listed(file, src))
		p.within(&script{src, found}, file)
		if len(rest) == len(src) {
			break
		}
		src = rest
	}
	p.byHand(src)
	p.depth--
}

// read is what a shell runs of a text with an error in it: the commands before it. The rest starts at the error.
func read(src string, lang syntax.LangVariant) (file *syntax.File, rest string) {
	file = &syntax.File{}
	for s, err := range syntax.NewParser(syntax.Variant(lang)).StmtsSeq(strings.NewReader(src)) {
		if err != nil {
			end := uint(0)
			for i, s := range file.Stmts {
				cut := false // its heredoc comes after the error
				stop := end
				syntax.Walk(s, func(n syntax.Node) bool {
					if r, ok := n.(*syntax.Redirect); ok && r.Hdoc == nil && (r.Op == syntax.Hdoc || r.Op == syntax.DashHdoc) {
						cut = true
					}
					if n != nil { // a heredoc ends after the command that it is for
						stop = max(stop, n.End().Offset())
					}
					return true
				})
				if cut {
					file.Stmts = file.Stmts[:i]
					break
				}
				end = stop
			}
			return file, src[min(int(end), len(src)):]
		}
		file.Stmts = append(file.Stmts, s)
	}
	return file, ""
}

// always is of zsh, and bash can read all of it as the arguments of the command before it.
var always = regexp.MustCompile(`\}\s*always\s*\{`)
