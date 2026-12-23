package tree

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// Broken is a place in a doc that points at something that is not there.
type Broken struct {
	File, Target, Problem string
	Line                  int
	Kind                  Kind
}

// Kind is what the doc points with. Only a link is surely wrong: a path or a command in the
// text may be a plan, or another repo's.
type Kind int

const (
	Link Kind = iota
	Path
	Command
)

// Seen counts what was looked up, by Kind, and the docs it was in.
type Seen struct {
	Docs int
	Of   [3]int
}

func (k Kind) String() string { return [...]string{"link", "path", "command"}[k] }

func (b Broken) String() string {
	return fmt.Sprintf("%s:%d  %s  %s", b.File, b.Line, b.Target, b.Problem)
}

var (
	markdown = regexp.MustCompile(`(?i)\.mdx?$`)
	routed   = regexp.MustCompile(`(^|/)(content|pages|routes|blog|posts)/`) // there a link is a URL
	// a study, a plan or a skill talks about other repos and about what may come
	aside     = regexp.MustCompile(`(?i)(^|/)(research|plans?|rfcs?|adrs?|decisions|\.agents|\.claude|\.codex|\.github|skills)/|(^|/)[^/]*(FEEDBACK|REVIEW|PLAN|ROADMAP|BACKLOG|IDEAS?)[^/]*$`)
	sample    = regexp.MustCompile(`YYMM|YYYY|NNN|XXX|(?i)example|ejemplo|foo\b`)
	fence     = regexp.MustCompile("^\\s*(`{3,}|~{3,})")
	codeSpan  = regexp.MustCompile("`([^`]+)`")
	link      = regexp.MustCompile(`\]\(\s*(?:<([^>]+)>|((?:[^()<>\s]|\([^()\s]*\))+))|^\s*\[[^\]]+\]:\s+<?([^>\s]+)|\b(?:src|href)="([^"]+)"`)
	external  = regexp.MustCompile(`^([a-zA-Z][\w+.-]*:|#|/|\?)|[{}$<>*]|\.\.\.`)
	localPath = regexp.MustCompile(`^(\./)?[\w.@-]+(/[\w.@+-]+)+/?$`)
	runs      = regexp.MustCompile(`^(?:(npm|pnpm|yarn|bun) run|(make)) ([\w:.-]+)(?:\s|$)`)
	target    = regexp.MustCompile(`(?m)^([\w.-]+(?:[ \t]+[\w.-]+)*)[ \t]*::?(?:[^=]|$)`)
)

// Docs reads the Markdown that describes the repo today; history may point at what is gone.
func Docs(t *Tree) (out []Broken, seen Seen) {
	folded := map[string]bool{}
	for _, f := range t.Files {
		for ; f != "."; f = path.Dir(f) {
			folded[strings.ToLower(f)] = true
		}
	}
	missing := func(p string) string {
		if t.Has(p) {
			return ""
		}
		if folded[strings.ToLower(p)] {
			return "exists with other capital letters: it breaks on Linux and on GitHub"
		}
		if _, err := os.Lstat(filepath.Join(t.root, p)); err == nil || strings.HasPrefix(p, "../") {
			return "" // git ignores it, or it is another repo
		}
		return "does not exist"
	}
	for i, f := range t.Files {
		text, ok := t.text[i]
		if !ok || !markdown.MatchString(f) || history.MatchString(f) || vendor.MatchString(f) || fixture.MatchString(f) {
			continue
		}
		seen.Docs++
		about := !aside.MatchString(f) && !taskFile.MatchString(f) && !generated.MatchString(f)
		dir, fenced := path.Dir(f), "" // the mark that opened it: only one as long closes it
		for n, l := range strings.Split(text, "\n") {
			if m := fence.FindStringSubmatch(l); m != nil {
				if fenced == "" {
					fenced = m[1]
				} else if strings.HasPrefix(m[1], fenced) {
					fenced = ""
				}
				continue
			}
			if fenced != "" {
				continue
			}
			add := func(target, problem string, kind Kind) {
				seen.Of[kind]++
				if problem != "" {
					out = append(out, Broken{f, target, problem, n + 1, kind})
				}
			}
			spans := strings.Contains(l, "`")
			if !spans && !strings.ContainsAny(l, "](=") {
				continue
			}
			for _, m := range codeSpan.FindAllStringSubmatch(l, -1) {
				span := m[1]
				if !about || sample.MatchString(span) {
					continue
				}
				if r := runs.FindStringSubmatch(span); r != nil {
					if names, problem := t.namesFor(r); names[r[3]] {
						add(span, "", Command)
					} else if names != nil {
						add(span, problem, Command)
					}
					continue
				}
				if first, _, _ := strings.Cut(strings.TrimPrefix(span, "./"), "/"); localPath.MatchString(span) && t.dirs[first] {
					problem := missing(path.Join(dir, span))
					if problem != "" {
						problem = missing(path.Clean(span))
					}
					add(span, problem, Path)
				}
			}
			if spans {
				l = codeSpan.ReplaceAllString(l, "")
			}
			for _, m := range link.FindAllStringSubmatch(l, -1) {
				ref := m[1] + m[2] + m[3] + m[4]
				if external.MatchString(ref) {
					continue
				}
				ref, _, _ = strings.Cut(ref, "#")
				ref, _, _ = strings.Cut(ref, "?")
				p := path.Join(dir, decoded(ref))
				if path.Ext(p) == "" && (routed.MatchString(f) || t.Has(p+".md") || t.Has(p+".mdx")) {
					continue
				}
				add(ref, missing(p), Link)
			}
		}
	}
	return out, seen
}

// Had is true when the path or the command of b is in this tree. A link starts at its doc: not for links.
func (t *Tree) Had(b Broken) bool {
	if b.Kind == Command {
		run := runs.FindStringSubmatch(b.Target)
		names, _ := t.namesFor(run)
		return names[run[3]]
	}
	return t.Has(path.Clean(b.Target)) || t.Has(path.Join(path.Dir(b.File), b.Target))
}

// namesFor is where a command that runs matched has to be, and what to say when it is not.
func (t *Tree) namesFor(run []string) (names map[string]bool, problem string) {
	scripts, targets := t.commands()
	if run[2] != "" {
		return targets, "no Makefile has that target"
	}
	return scripts, "no package.json has that script"
}

// commands are the scripts and make targets of every project in the repo; nil when there is none.
func (t *Tree) commands() (scripts, targets map[string]bool) {
	if t.asked {
		return t.scripts, t.targets
	}
	add := func(to *map[string]bool, name string) {
		if *to == nil {
			*to = map[string]bool{}
		}
		(*to)[name] = true
	}
	for i, f := range t.Files {
		switch base := path.Base(f); {
		case base == "package.json":
			var p struct{ Scripts map[string]string }
			_ = json.Unmarshal([]byte(t.text[i]), &p) // a broken one is the package manager's to report
			for name := range p.Scripts {
				add(&scripts, name)
			}
		case strings.HasSuffix(base, "Makefile") || strings.HasSuffix(base, ".mk"):
			for _, m := range target.FindAllStringSubmatch(t.text[i], -1) {
				for _, name := range strings.Fields(m[1]) {
					add(&targets, name)
				}
			}
		}
	}
	t.scripts, t.targets, t.asked = scripts, targets, true
	return scripts, targets
}
