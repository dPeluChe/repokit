package tree

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/gitx"
)

// Why a file looks unused, from the surest reason to the weakest.
type Why int

const (
	Nobody   Why = iota // no file names it
	NotCode             // code that only tests or docs name
	OnlyHere            // only other files of the list name it
	InFolder            // nobody names it, but some code names its folder
)

type Orphan struct {
	File, By string // By is one of the files that name it, or its folder
	Why      Why
	Lines    int
}

// IsPage is a doc in a docs folder: it is there for a person, who may find it by its folder.
func (o Orphan) IsPage() bool {
	return strings.HasSuffix(o.File, ".md") && strings.Contains("/"+o.File, "/docs/")
}

type Result struct {
	Files   int
	Orphans []Orphan
	Unknown map[string]int // extension -> files of a language repokit cannot follow
}

// Orphans starts at the files something loads by name and follows who names whom. What it
// never reaches is a candidate: only a person or an agent can say that it is useless.
func Orphans(t *Tree, keep []string) Result {
	g := newGraph(t)
	r := Result{Files: len(t.Files), Unknown: map[string]int{}}
	projects, isNuxt := map[string]bool{".": true}, false
	for i, f := range t.Files {
		if project.MatchString(f) {
			projects[path.Dir(f)] = true
			isNuxt = isNuxt || strings.Contains(t.text[i], `"nuxt"`)
		}
	}
	goUsed, typed := g.goPackages(), g.types()
	inUse := make([]bool, len(t.Files))
	judged := make([]bool, len(t.Files))
	var next []int
	for i, f := range t.Files {
		kept := slices.ContainsFunc(keep, func(p string) bool { return config.Match(p, f) })
		switch {
		case kept || t.made[f] || t.links[i] || isRoot(f, projects) || isNuxt && nuxt.MatchString(f):
			inUse[i] = true
		case unknown.MatchString(f):
			r.Unknown[path.Ext(f)]++
			inUse[i] = true
		case tests.MatchString(f):
			continue // it runs, but what only a test uses is not in use
		case strings.HasSuffix(f, ".go"):
			inUse[i] = goUsed[path.Dir(f)]
		case typed[i]:
			inUse[i] = true
		}
		if judged[i] = !inUse[i]; inUse[i] {
			next = append(next, i)
		}
	}
	names := make([][]int, len(t.Files))
	for to, from := range g.from {
		for i := range from {
			names[i] = append(names[i], to)
		}
	}
	for len(next) > 0 {
		i := next[0]
		next = next[1:]
		for _, to := range names[i] {
			if !inUse[to] && judged[to] && g.uses(i, to) {
				inUse[to] = true
				next = append(next, to)
			}
		}
	}
	for i := range g.rustTests() {
		judged[i] = false // after the walk: one with the name of a real module must not cut it
	}
	for i, f := range t.Files {
		if judged[i] && !inUse[i] {
			r.Orphans = append(r.Orphans, g.explain(i, f, judged))
		}
	}
	slices.SortStableFunc(r.Orphans, func(a, b Orphan) int { return int(a.Why) - int(b.Why) })
	return r
}

// uses: a doc is a good reason to keep an image or a script it tells you to run, not a module.
func (g *graph) uses(from, to int) bool {
	return !doc.MatchString(g.Files[from]) || !g.module(to)
}

func (g *graph) module(i int) bool {
	is, known := g.modules[i]
	if !known {
		is = isModule(g.Files[i], g.text[i])
		g.modules[i] = is
	}
	return is
}

func isModule(f, text string) bool {
	return (webCode.MatchString(f) && !strings.HasSuffix(f, ".mdx") || styles.MatchString(f) || strings.HasSuffix(f, ".py") || strings.HasSuffix(f, ".rs")) &&
		!script.MatchString(f) && !strings.Contains("/"+f, "/convex/") && !byHand.MatchString(text)
}

func (g *graph) explain(i int, f string, judged []bool) Orphan {
	o := Orphan{File: f, Lines: strings.Count(g.text[i], "\n")}
	var tested, listed []string
	for from := range g.from[i] {
		if name := g.Files[from]; judged[from] && g.uses(from, i) {
			listed = append(listed, name)
		} else {
			tested = append(tested, name)
		}
	}
	switch {
	case len(listed) > 0:
		o.Why, o.By = OnlyHere, slices.Min(listed)
	case len(tested) > 0:
		o.Why, o.By = NotCode, slices.Min(tested)
	default:
		if from, ok := g.reads[path.Dir(f)]; ok && from != i && g.uses(from, i) {
			o.Why, o.By = InFolder, g.Files[from]
		}
	}
	return o
}

var (
	goPackage = regexp.MustCompile(`(?m)^package\s+(\w+)`)
	goImport  = regexp.MustCompile(`"([\w.\-~]+(?:/[\w.\-~]+)+)"`)
	typeName  = regexp.MustCompile(`(?m)^\s*(?:@\w+(?:\([^)]*\))?\s+)*(?:(?:public|open|internal|private|fileprivate|final|indirect|nonisolated|abstract|sealed|data|inline|enum|value|suspend|override)\s+)*(?:class|struct|enum|protocol|actor|interface|object|typealias|func|fun|let|var|val|macro)\s+(?:<[^>]*>\s*)?(\w+)`)
	system    = regexp.MustCompile(`@main\b|@UIApplicationMain|@objc\b|@HiltAndroidApp|@AndroidEntryPoint|AppIntent|AppShortcutsProvider|\bextension\s+\w|: (?:Activity|ComponentActivity|Service|BroadcastReceiver|ContentProvider)\b`)
	word      = regexp.MustCompile(`\w+`)
	// only tests use apitest and testdb, on purpose
	forTests = regexp.MustCompile(`^(test|mock|fake|stub|fixture)|(test|mock|fake|stub|fixture)s?$`)
	notTests = regexp.MustCompile(`^(latest|contest|attest|protest|testament|testimon)`)
)

// rustTests are the modules that a test declares: only the tests are built with them.
func (g *graph) rustTests() map[int]bool {
	found, byPath := map[int]bool{}, map[string]bool{}
	var next []int
	for i, f := range g.Files {
		if !strings.HasSuffix(f, ".rs") {
			continue
		}
		for _, m := range rustTop.FindAllStringSubmatch(g.text[i], -1) {
			if m[1] != "" {
				byPath[path.Join(path.Dir(f), m[1])] = true
			}
		}
		if tests.MatchString(f) {
			next = append(next, i)
		}
	}
	add := func(places ...string) {
		for _, p := range places { // rustc takes one: the first that is there
			if to, ok := g.index[p]; ok {
				if !found[to] {
					found[to] = true
					next = append(next, to)
				}
				return
			}
		}
	}
	for len(next) > 0 {
		i := next[0]
		next = next[1:]
		// a module is in the folder with the name of its parent, or beside a parent loaded by #[path]
		beside, inside := path.Dir(g.Files[i]), strings.TrimSuffix(g.Files[i], ".rs")
		if byPath[g.Files[i]] {
			beside, inside = inside, beside
		}
		for _, m := range rustTop.FindAllStringSubmatch(g.text[i], -1) {
			if m[1] != "" {
				add(path.Join(path.Dir(g.Files[i]), m[1]))
				continue
			}
			add(path.Join(inside, m[2]+".rs"), path.Join(inside, m[2], "mod.rs"),
				path.Join(beside, m[2]+".rs"), path.Join(beside, m[2], "mod.rs"))
		}
	}
	return found
}

// goPackages: the compiler takes a folder at a time, so a package is used or not as a whole.
func (g *graph) goPackages() map[string]bool {
	used, tested := map[string]bool{".": true}, map[string][]int{}
	for i, text := range g.text {
		f := g.Files[i]
		if !strings.HasSuffix(f, ".go") {
			continue
		}
		dir := path.Dir(f)
		if m := goPackage.FindStringSubmatch(text); m != nil && m[1] == "main" {
			used[dir] = true
		}
		test := tests.MatchString(f)
		for _, m := range goImport.FindAllStringSubmatch(text, -1) {
			tails(m[1], func(tail string) {
				if !g.dirs[tail] || tail == dir {
					return
				}
				if name := path.Base(tail); !test || forTests.MatchString(name) && !notTests.MatchString(name) {
					used[tail] = true
				} else {
					tested[tail] = append(tested[tail], i)
				}
			})
		}
	}
	for i, f := range g.Files {
		if strings.HasSuffix(f, ".go") {
			for _, by := range tested[path.Dir(f)] {
				g.from[i][by] = true
			}
		}
	}
	return used
}

// types: Swift and Kotlin name no files, so a file is used when somebody writes one of the
// names it declares.
func (g *graph) types() map[int]bool {
	where := map[string]map[int]bool{}
	declares := map[int][]string{}
	used := map[int]bool{}
	for i, text := range g.text {
		f := g.Files[i]
		ext := path.Ext(f)
		if ext == ".swift" || ext == ".kt" {
			for _, m := range typeName.FindAllStringSubmatch(text, -1) {
				declares[i] = append(declares[i], m[1])
			}
			if system.MatchString(text) || len(declares[i]) == 0 {
				used[i] = true
			}
		}
		if (ext == ".swift" || ext == ".kt" || ext == ".storyboard" || ext == ".xib" || ext == ".xml" || ext == ".plist") && !tests.MatchString(f) {
			for _, w := range word.FindAllString(text, -1) {
				if where[w] == nil {
					where[w] = map[int]bool{}
				}
				where[w][i] = true
			}
		}
	}
	for i, names := range declares {
		for _, n := range names {
			if n := where[n]; len(n) > 1 || len(n) == 1 && !n[i] {
				used[i] = true
				break
			}
		}
	}
	return used
}

// LastCommits gives the day of the last commit of each file.
func LastCommits(root string, files []string) map[string]string {
	days, day := map[string]string{}, ""
	if len(files) == 0 {
		return days
	}
	out, _ := gitx.RunWith(root, []string{"GIT_LITERAL_PATHSPECS=1"}, "", append([]string{"log", "--format=%x01%cs", "--name-only", "--"}, files...)...)
	for l := range strings.SplitSeq(out, "\n") {
		if d, ok := strings.CutPrefix(l, "\x01"); ok {
			day = d
		} else if _, seen := days[l]; l != "" && !seen {
			days[l] = day
		}
	}
	return days
}
