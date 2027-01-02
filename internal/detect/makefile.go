package detect

import (
	"path/filepath"
	"regexp"
	"slices"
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

func readMakefile(root string) *makefile {
	text := ""
	for _, f := range []string{"GNUmakefile", "makefile", "Makefile"} { // the order of make
		if text = Read(root, f); text != "" {
			break
		}
	}
	m := &makefile{needs: map[string]string{}, does: map[string]string{}, vars: map[string]string{}}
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

// all is every command of a target and of the ones it needs, with the variables filled in.
func (m *makefile) all(target string) string {
	var out strings.Builder
	seen := map[string]bool{}
	var visit func(string)
	visit = func(t string) {
		if seen[t] || !m.has(t) {
			return
		}
		seen[t] = true
		for _, n := range strings.Fields(m.needs[t]) {
			visit(n)
		}
		out.WriteString(m.does[t])
	}
	visit(target)
	text := out.String()
	for range 4 { // one variable uses another
		if text = makeUse.ReplaceAllStringFunc(text, func(u string) string {
			if v, ok := m.vars[u[2:len(u)-1]]; ok {
				return v
			}
			return u
		}); len(text) > 1<<16 {
			break
		}
	}
	return text
}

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

var (
	compiles  = regexp.MustCompile(`(^|[\s;&|(@/])(cargo (\+\S+ )?(build|test|nextest)|swift (build|test)|xcodebuild|gradlew?|docker (\S+ )*build)($|[\s;&|)])`)
	ownTurn   = regexp.MustCompile(`\brepokit turn\b`)
	inDir     = regexp.MustCompile(`^cd ([^\s;&|]+) && `)
	callsMake = regexp.MustCompile(`(?:^|[\s;&|(@])make((?:[ \t]+[\w./=:-]+)*)`)
	callsNode = regexp.MustCompile(`\b(?:npm|pnpm|yarn|bun)(?: run)? ([\w:.-]+)`)
)

// Heavy is true for a command that compiles with every core of the machine, also behind a target of make or a
// script of package.json. A linter is not one: it runs on push, and there nobody should wait for the build of another repo.
func Heavy(root, cmd string) bool {
	text := Reach(root, cmd)
	return compiles.MatchString(text) && !ownTurn.MatchString(text)
}

// Reach is the command and the ones it leads to, as far as the files say.
func Reach(root, cmd string) string { return reach(root, cmd, 3) }

func reach(root, cmd string, deep int) string {
	if deep == 0 {
		return cmd
	}
	if d := inDir.FindStringSubmatch(cmd); d != nil {
		return reach(filepath.Join(root, strings.Trim(d[1], `'"`)), cmd[len(d[0]):], deep)
	}
	text := cmd
	for _, c := range callsMake.FindAllStringSubmatch(cmd, -1) {
		dir, words := root, strings.Fields(c[1])
		if i := slices.Index(words, "-C"); i >= 0 && i+1 < len(words) {
			dir, words = filepath.Join(root, words[i+1]), slices.Delete(words, i, i+2)
		}
		m := readMakefile(dir)
		words = slices.DeleteFunc(words, func(w string) bool { return w[0] == '-' || strings.Contains(w, "=") })
		if len(words) == 0 {
			words = []string{m.first}
		}
		for _, t := range words {
			text += "\n" + reach(dir, m.all(t), deep-1)
		}
	}
	if pkg := readPackage(root); pkg != nil {
		for _, c := range callsNode.FindAllStringSubmatch(cmd, -1) {
			if s := pkg.Scripts[c[1]]; s != "" {
				text += "\n" + reach(root, s, deep-1)
			}
		}
	}
	return text
}
