package detect

import (
	"regexp"
	"strings"

	"github.com/dPeluChe/repokit/internal/config"
)

// makefile is what a Makefile says without running it: what each target needs and does.
type makefile struct {
	first       string
	needs, does map[string]string
	vars        map[string]string
}

var (
	makeVar  = regexp.MustCompile(`^(?:export[ \t]+)?([\w.-]+)[ \t]*(?:[:?+]|::)?=[ \t]*(.*)$`)
	makeRule = regexp.MustCompile(`^([\w./-][\w./ -]*?)[ \t]*::?([^:=].*)?$`)
	makeUse  = regexp.MustCompile(`\$[({]([\w.-]+)[)}]`)
)

// readMakefile reads these files, or the one that make would take.
func readMakefile(root string, files ...string) *makefile {
	text := ""
	for _, f := range files {
		text += Read(root, f) + "\n"
	}
	for _, f := range []string{"GNUmakefile", "makefile", "Makefile"} { // the order of make
		if len(files) == 0 && text == "" {
			text = Read(root, f)
		}
	}
	m := &makefile{needs: map[string]string{}, does: map[string]string{}, vars: map[string]string{"MAKE": "make"}}
	var open []string
	for l := range strings.SplitSeq(strings.ReplaceAll(text, "\\\n", " "), "\n") {
		if strings.HasPrefix(l, "\t") {
			for _, t := range open {
				m.does[t] += l + "\n"
			}
			continue
		}
		l, _, _ = strings.Cut(l, "#")
		if v := makeVar.FindStringSubmatch(l); v != nil {
			m.vars[v[1]] += " " + v[2] // every value it can have, as in the two sides of an ifdef
			continue
		}
		r := makeRule.FindStringSubmatch(l)
		if r == nil {
			if strings.TrimSpace(l) != "" {
				open = nil
			}
			continue
		}
		open = strings.Fields(r[1])
		needs, does, _ := strings.Cut(r[2], ";")
		for _, t := range open {
			if m.first == "" && t[0] != '.' {
				m.first = t
			}
			m.needs[t] += " " + needs
			m.does[t] += does + "\n"
		}
	}
	return m
}

func (m *makefile) has(target string) bool { _, ok := m.needs[target]; return ok }

// all is every line that a target and the ones it needs run, with the variables filled in.
func (m *makefile) all(target string) (lines []string) {
	seen, grown := map[string]bool{}, 0
	fill := func(u string) string {
		v, ok := m.vars[u[2:len(u)-1]]
		if !ok || grown > maxGrown {
			return u
		}
		grown += len(v)
		return v
	}
	var visit func(string)
	visit = func(t string) {
		if seen[t] || !m.has(t) {
			return
		}
		seen[t] = true
		for _, n := range strings.Fields(m.needs[t]) {
			visit(n)
		}
		for l := range strings.Lines(m.does[t]) {
			for range 4 { // one variable uses another
				l = makeUse.ReplaceAllStringFunc(l, fill)
			}
			if l = strings.ReplaceAll(strings.TrimLeft(l, "@+- \t"), "$$", "$"); strings.TrimSpace(l) != "" {
				lines = append(lines, l)
			}
		}
	}
	visit(target)
	return lines
}

const maxGrown = 1 << 20 // what the variables of one target can add

// makeTargets are the checks a Makefile names. One with no lint counts only when nothing else is known.
func makeTargets(root string, last bool) (cs []config.Check) {
	m := readMakefile(root)
	if !last && !m.has("lint") {
		return nil
	}
	for _, t := range []string{"lint", "l10n", "typecheck", "test", "build"} {
		if m.has(t) {
			cs = append(cs, config.Check{Name: t, Cmd: "make " + t})
		}
	}
	return cs
}
