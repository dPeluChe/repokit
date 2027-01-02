package tree

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/gitx"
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
	study    = regexp.MustCompile(`(?i)(^|/)docs/(.*/)?research/`)           // it cites code as it was that day
	routed   = regexp.MustCompile(`(^|/)(content|pages|routes|blog|posts)/`) // there a link is a URL
	// a study, a plan or a skill talks about other repos and about what may come
	aside     = regexp.MustCompile(`(?i)(^|/)(research|plans?|rfcs?|adrs?|decisions|\.agents|\.claude|\.codex|\.github|skills)/|(^|/)[^/]*(FEEDBACK|REVIEW|PLAN|ROADMAP|BACKLOG|IDEAS?)[^/]*$`)
	sample    = regexp.MustCompile(`\.\.\.|YYMM|YYYY|NNN|XXX|(?i)example|ejemplo|foo\b`)
	fence     = regexp.MustCompile("^\\s*(`{3,}|~{3,})")
	codeSpan  = regexp.MustCompile("`([^`]+)`")
	link      = regexp.MustCompile(`\]\(\s*(?:<([^>]+)>|((?:[^()<>\s]|\([^()\s]*\))+))|^\s*\[[^\]]+\]:\s+<?([^>\s]+)|\b(?:src|href)="([^"]+)"`)
	external  = regexp.MustCompile(`^([a-zA-Z][\w+.-]*:|#|/|\?)|[{}$<>*]|\.\.\.`)
	localPath = regexp.MustCompile(`^(\./)?[\w.@-]+(/[\w.@+-]+)+/?$`)
	runs      = regexp.MustCompile(`^(?:(npm|pnpm|yarn|bun) run|(make)) ([\w:.][\w:.-]*)(?:\s|$)`)
	target    = regexp.MustCompile(`(?m)^([\w.-]+(?:[ \t]+[\w.-]+)*)[ \t]*::?(?:[^=]|$)`)
)

// What comes right before a command that the doc says not to run, or not to have: "Sin `npm run seed`", "do not use `make x`".
// "Do not forget to run `make x`" says the contrary.
var (
	denied   = regexp.MustCompile(`(?i)(^|[^\p{L}])(sin|no|ni|nunca|jamás|tampoco|without|not|never|nor|don['’]t|doesn['’]t|isn['’]t)` +
		`(\s+(a|an|any|the|is|to|need|run|running|use|using|call|calling|execute|executing|un|una|el|la|de|hay|existe|tiene|hace|falta|necesit\p{L}*|us[aeo]\p{L}*|corr\p{L}*|ejecut\p{L}*|llam\p{L}*)){0,4}[\s*_("“«]*$`)
	affirmed = regexp.MustCompile(`(?i)(forget|miss|skip|only|just|olvid|omit|salt|sol[oa]|sólo)\p{L}*[^.]{0,20}$`)
)

// Docs reads the Markdown that describes the repo today; history may point at what is gone. What matches away, a path
// or a command, is in another place, as the docs say.
func Docs(t *Tree, away ...string) (out []Broken, seen Seen) {
	folded := map[string]bool{}
	for _, f := range t.Files {
		for ; f != "."; f = path.Dir(f) {
			folded[strings.ToLower(f)] = true
		}
	}
	missing := func(p string) string {
		if t.Has(p) || slices.ContainsFunc(away, func(a string) bool { return config.Match(a, p) }) {
			return ""
		}
		if folded[strings.ToLower(p)] {
			return otherCase
		}
		if _, err := os.Lstat(filepath.Join(t.root, p)); err == nil || strings.HasPrefix(p, "../") {
			return "" // git ignores it, or it is another repo
		}
		if t.beside(p) {
			return ""
		}
		return "does not exist"
	}
	for i, f := range t.Files {
		text, ok := t.text[i]
		if !ok || t.made[f] || !markdown.MatchString(f) || history.MatchString(f) || vendor.MatchString(f) || fixture.MatchString(f) {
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
			for _, at := range codeSpan.FindAllStringSubmatchIndex(l, -1) {
				span := l[at[2]:at[3]]
				if !about || sample.MatchString(span) {
					continue
				}
				if r := runs.FindStringSubmatch(span); r != nil {
					if denied.MatchString(l[:at[0]]) && !affirmed.MatchString(l[:at[0]]) {
						continue
					}
					if names, problem := t.namesFor(r); names != nil {
						if slices.Contains(names, r[3]) || slices.ContainsFunc(away, func(a string) bool { return config.Match(a, strings.TrimSpace(r[0])) }) {
							problem = ""
						}
						add(span, problem, Command)
					}
					continue
				}
				if first, _, _ := strings.Cut(strings.TrimPrefix(span, "./"), "/"); localPath.MatchString(span) && t.dirs[first] {
					problem := ""
					if b := (Broken{File: f, Kind: Path, Target: span}); !t.Had(b) && missing(path.Join(dir, span)) != "" {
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
				problem := missing(p)
				if problem != "" && study.MatchString(f) && !markdown.MatchString(p) {
					continue
				}
				add(ref, problem, Link)
			}
		}
	}
	return out, seen
}

// Unbuilt leaves out the paths that git ignores: `core/target` is right in a clone that has not built it yet.
func (t *Tree) Unbuilt(all []Broken) []Broken {
	var ask []string
	for _, b := range all {
		if p := path.Clean(b.Target); b.Kind == Path && !t.behindLink(p) { // git stops at the first of those
			ask = append(ask, p, p+"/") // a pattern such as `target/` only takes a folder
		}
	}
	if len(ask) == 0 {
		return all
	}
	hidden, _ := gitx.FilesWith(t.root, strings.Join(ask, "\x00")+"\x00", "check-ignore", "-z", "--stdin") // it fails when there is none
	return slices.DeleteFunc(all, func(b Broken) bool {
		p := path.Clean(b.Target)
		return b.Kind == Path && (slices.Contains(hidden, p) || slices.Contains(hidden, p+"/"))
	})
}

func (t *Tree) behindLink(p string) bool {
	for d := path.Dir(p); d != "." && d != "/"; d = path.Dir(d) {
		if i, err := os.Lstat(filepath.Join(t.root, d)); err == nil && i.Mode()&os.ModeSymlink != 0 {
			return true
		}
	}
	return false
}

const otherCase = "exists with other capital letters: it breaks on Linux and on GitHub"

// Had is true when the path or the command of b is in this tree. A link starts at its doc: not for links.
func (t *Tree) Had(b Broken) bool {
	if b.Kind == Command {
		run := runs.FindStringSubmatch(b.Target)
		names, _ := t.namesFor(run)
		return slices.Contains(names, run[3])
	}
	at := func(p string) bool { return t.Has(p) || t.named(p) }
	return at(path.Clean(b.Target)) || at(path.Join(path.Dir(b.File), b.Target))
}

// named is true for a path written as code writes it: a module without its extension, or a Go
// package and one of its names, such as internal/job.Classify.
func (t *Tree) named(p string) bool {
	for _, ext := range moduleExts {
		if _, ok := t.index[p+ext]; ok {
			return true
		}
	}
	pkg, name, ok := strings.Cut(path.Base(p), ".")
	if !ok || name == "" || name[0] < 'A' || name[0] > 'Z' {
		return false
	}
	name, _, _ = strings.Cut(name, ".")
	dir := path.Join(path.Dir(p), pkg)
	return t.dirs[dir] && slices.ContainsFunc(t.Files, func(f string) bool {
		return path.Dir(f) == dir && strings.HasSuffix(f, ".go") && hasWord(t.text[t.index[f]], name)
	})
}

var moduleExts = strings.Fields(".ts .tsx .d.ts .js .jsx .mjs .cjs .py .vue .svelte .astro")

func hasWord(text, name string) bool {
	return strings.Contains(text, name) && slices.Contains(word.FindAllString(text, -1), name)
}

// namesFor is where a command that runs matched has to be, and what to say when it is not.
func (t *Tree) namesFor(run []string) (names []string, problem string) {
	scripts, targets := t.commands()
	if run[2] != "" {
		return targets, "no Makefile has that target"
	}
	return scripts, "no package.json has that script"
}

// commands are the scripts and make targets of every project in the repo; nil when there is none.
func (t *Tree) commands() (scripts, targets []string) {
	if t.asked {
		return t.scripts, t.targets
	}
	for i, f := range t.Files {
		switch base := path.Base(f); {
		case base == "package.json":
			scripts = append(scripts, scriptsOf(t.text[i])...)
		case strings.HasSuffix(base, "Makefile") || strings.HasSuffix(base, ".mk"):
			targets = append(targets, targetsOf(t.text[i])...)
		}
	}
	t.scripts, t.targets, t.asked = scripts, targets, true
	return scripts, targets
}

func scriptsOf(text string) (names []string) {
	var p struct{ Scripts map[string]string }
	_ = json.Unmarshal([]byte(text), &p) // a broken one is the package manager's to report
	return slices.Collect(maps.Keys(p.Scripts))
}

func targetsOf(text string) (names []string) {
	for _, m := range target.FindAllStringSubmatch(text, -1) {
		names = append(names, strings.Fields(m[1])...)
	}
	return names
}
