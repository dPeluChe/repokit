package tree

import (
	"net/url"
	"path"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/dPeluChe/repokit/internal/config"
)

var (
	webCode  = regexp.MustCompile(`\.([cm]?[jt]sx?|vue|svelte|astro|mdx)$`)
	styles   = regexp.MustCompile(`\.(css|scss|sass|less|styl)$`)
	settings = regexp.MustCompile(`(^|/)[^/]+\.config\.[^/]+$|(^|/)([jt]sconfig|\.eslintrc|\.prettierrc)[^/]*$`)
	// they name files to leave them out, or to list them all
	lists = regexp.MustCompile(`(^|/)(\.[^/]*ignore|CODEOWNERS|\.repokit\.yml|\.gitattributes|package-lock\.json|pnpm-lock\.yaml|yarn\.lock|[^/]+\.map)$`)

	quoted    = regexp.MustCompile("[\"'`]([^\"'`\\s]{1,300})[\"'`]")
	inserted  = regexp.MustCompile(`\$\{[^}]*\}`)
	built     = regexp.MustCompile(`[\w./%\-]*%[\w./%\-]*\.\w+`) // $DIR/$name.json, each variable as a %
	shellVar  = regexp.MustCompile(`\$\{?\w+\}?`)
	convexRun = regexp.MustCompile(`\bconvex run [^\n]*?([\w/]+):\w+`)
	convexAPI = regexp.MustCompile(`\b(?:api|internal)((?:\.\w+)+)`)
	pyImport  = regexp.MustCompile(`(?m)^[ \t]*(?:from[ \t]+([.\w]+)[ \t]+import[ \t]+(\([^)]*\)|[^\n]+)|import[ \t]+([^\n]+))`)
	pyName    = regexp.MustCompile(`[\w.]+`)
	rustMod   = regexp.MustCompile(`(?m)^\s*(?:pub(?:\([^)]*\))?\s+)?mod\s+(\w+)\s*;`)
	// at the start of a line: the ones inside `mod x { }` are looked up in another folder
	rustTop   = regexp.MustCompile(`(?m)^(?:#\[(?:cfg_attr\([^\]]*,\s*)?path\s*=\s*"([^"]+)"[^\]]*\]\s*(?:#\[[^\]]*\]\s*)*)?(?:pub(?:\([^)]*\))?\s+)?mod\s+(\w+)\s*;`)
	embed     = regexp.MustCompile(`(?m)^[ \t]*//go:embed[ \t]+(.+)`)
	embedArg  = regexp.MustCompile("\"[^\"]+\"|`[^`]+`|\\S+")
	scssUse   = regexp.MustCompile(`@(?:use|import|forward)\s+["']([^"']+)["']`)
	codeExt   = regexp.MustCompile(`\.([cm]?[jt]sx?|vue|svelte|astro|py|rs|dart|scss|sass|css|less|json|mdx?)$`)
	base      = regexp.MustCompile(`\bbase:\s*["'` + "`" + `]([^"'` + "`" + `\s]+)["'` + "`" + `]`)
	shellGlob = regexp.MustCompile(`[\w./\-]+/[\w.\-]*\*[\w.*/\-]*`)
	jsExt     = regexp.MustCompile(`\.[cm]?jsx?$`)
)

// readsAll: what code says, in lower case, when it opens a whole folder.
var (
	readsAll  = []string{"readdir", "listdir", "scandir", "iterdir", "walkdir", "contentsofdirectory", "express.static", "fileresponse", "staticfiles"}
	globWords = regexp.MustCompile(`\b(glob|walk)`)
)

func opensFolders(text string) bool {
	text = strings.ToLower(text)
	return slices.ContainsFunc(readsAll, func(w string) bool { return strings.Contains(text, w) }) ||
		(strings.Contains(text, "glob") || strings.Contains(text, "walk")) && globWords.MatchString(text)
}

var pathByte = func() (is [256]bool) {
	for c := range is {
		is[c] = c >= 0x80 || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("_@~#$.+%-", byte(c)) >= 0
	}
	return is
}()

// paths are the words of a text that can be a path. It reads every byte of the repo, and a
// regexp takes ten times longer.
func paths(text string, yield func(string)) {
	for i := 0; i < len(text); i++ {
		if !pathByte[text[i]] {
			continue
		}
		start := i
		for i < len(text) && (pathByte[text[i]] || text[i] == '/' && i+1 < len(text) && pathByte[text[i+1]]) {
			i++
		}
		yield(text[start:i])
	}
}

// graph says who names whom. names has every tail of every path: "c.ts", "b/c.ts", "b/c".
type graph struct {
	*Tree
	names   map[string][]int
	folders map[string][]string // tail of a folder -> folders
	from    []map[int]bool      // file -> the files that name it
	reads   map[string]int      // folder -> a file that names the folder itself
	globs   sync.Map            // pattern -> []int
	modules map[int]bool        // what module answered
}

func newGraph(t *Tree) *graph {
	g := &graph{Tree: t, names: map[string][]int{}, folders: map[string][]string{}, from: make([]map[int]bool, len(t.Files)), reads: map[string]int{}, modules: map[int]bool{}}
	for i, f := range t.Files {
		g.from[i] = map[int]bool{}
		keys := []string{f}
		if bare := codeExt.ReplaceAllString(f, ""); bare != f {
			keys = append(keys, bare)
			dir, base := path.Split(bare)
			switch {
			case base == "index" || base == "mod" || base == "__init__":
				keys = append(keys, strings.TrimSuffix(dir, "/"))
			case strings.HasPrefix(base, "_") && styles.MatchString(f):
				keys = append(keys, dir+base[1:])
			}
		}
		for _, k := range keys {
			tails(k, func(tail string) { g.names[tail] = append(g.names[tail], i) })
		}
	}
	for d := range t.dirs {
		tails(d, func(tail string) { g.folders[tail] = append(g.folders[tail], d) })
	}
	g.scanAll()
	g.oddNames()
	return g
}

func tails(p string, yield func(string)) {
	for p != "" {
		yield(p)
		_, rest, more := strings.Cut(p, "/")
		if !more {
			return
		}
		p = rest
	}
}

func (g *graph) scanAll() {
	var wg sync.WaitGroup
	var mu sync.Mutex
	free := make(chan struct{}, runtime.NumCPU())
	for i, text := range g.text {
		f := g.Files[i]
		if g.silent(f) {
			continue
		}
		wg.Add(1)
		free <- struct{}{}
		go func() {
			defer func() { <-free; wg.Done() }()
			s := &scan{graph: g, f: f, text: text, doc: doc.MatchString(f), settings: settings.MatchString(f)}
			s.all()
			mu.Lock()
			defer mu.Unlock()
			for _, to := range s.found {
				if to != i {
					g.from[to][i] = true
				}
			}
			for _, d := range s.opens {
				if by, ok := g.reads[d]; !ok || i < by {
					g.reads[d] = i
				}
			}
		}()
	}
	wg.Wait()
}

// silent files name others and use none.
func (g *graph) silent(f string) bool {
	return g.made[f] || lists.MatchString(f) || history.MatchString(f) || generated.MatchString(f) || taskFile.MatchString(f)
}

// scan is what one file names.
type scan struct {
	*graph
	f, text       string
	doc, settings bool
	found         []int
	opens         []string // folders whose files it may read without their names
	reader        *bool
}

// isReader is asked only when the file names a folder: most never do.
func (s *scan) isReader() bool {
	if s.reader == nil {
		is := s.doc || opensFolders(s.text)
		s.reader = &is
	}
	return *s.reader
}

func (s *scan) add(to []int) bool {
	s.found = append(s.found, to...)
	return len(to) > 0
}

func (s *scan) all() {
	f, text := s.f, s.text
	paths(text, func(ref string) {
		if ref = strings.TrimRight(ref, ".-"); strings.ContainsAny(ref, "./") {
			s.name(ref)
			if s.doc && strings.Contains(ref, "/") {
				s.folder(ref)
			}
		}
	})
	if strings.Contains(text, "convex run") {
		for _, m := range convexRun.FindAllStringSubmatch(text, -1) {
			s.add(s.names["convex/"+m[1]])
		}
	}
	if script.MatchString(f) || strings.HasSuffix(f, "package.json") {
		for _, ref := range shellGlob.FindAllString(text, -1) {
			if !strings.Contains(ref, "**") { // that is a lint or a formatter: it uses nothing
				s.glob(f, ref)
			}
		}
		for _, ref := range built.FindAllString(shellVar.ReplaceAllString(text, "%"), -1) {
			s.glob(f, strings.ReplaceAll(ref, "%", "*"))
		}
	}
	code := webCode.MatchString(f) || strings.HasSuffix(f, ".py")
	if code || strings.HasSuffix(f, ".html") {
		for _, m := range quoted.FindAllStringSubmatch(text, -1) {
			s.quoted(inserted.ReplaceAllString(m[1], "*"), code)
		}
	}
	switch {
	case webCode.MatchString(f) && len(s.folders["convex"]) > 0:
		for _, m := range convexAPI.FindAllStringSubmatch(text, -1) {
			for p := "convex" + strings.ReplaceAll(m[1], ".", "/"); p != "convex" && !s.add(s.names[p]); {
				p = path.Dir(p)
			}
		}
	case strings.HasSuffix(f, ".py"):
		s.python()
	case strings.HasSuffix(f, ".go") && strings.Contains(text, "//go:embed"):
		s.embeds()
	case strings.HasSuffix(f, ".rs"):
		for _, m := range rustMod.FindAllStringSubmatch(text, -1) {
			s.add(s.only(s.names[m[1]], ".rs"))
		}
	case styles.MatchString(f):
		for _, m := range scssUse.FindAllStringSubmatch(text, -1) {
			if !s.add(s.names[path.Join(path.Dir(f), m[1])]) {
				s.add(s.names[strings.TrimLeft(m[1], "./~@")])
			}
		}
	}
}

// embeds: a folder brings all it has, except names that start with a dot or a low line, unless
// the pattern says `all:`.
func (s *scan) embeds() {
	for _, line := range embed.FindAllStringSubmatch(s.text, -1) {
		for _, arg := range embedArg.FindAllString(line[1], -1) {
			pattern, all := strings.CutPrefix(strings.Trim(arg, "\"`"), "all:")
			pattern = path.Join(path.Dir(s.f), pattern)
			plain := pattern
			if i := strings.IndexAny(pattern, `*?[\`); i >= 0 {
				plain = pattern[:i]
			}
			for i, f := range s.Files {
				if strings.HasPrefix(f, plain) && embedded(pattern, f, all) {
					s.add([]int{i})
				}
			}
		}
	}
}

func embedded(pattern, file string, all bool) bool {
	for p := file; p != "."; p = path.Dir(p) {
		if is, _ := path.Match(pattern, p); is {
			return true
		}
		if name := path.Base(p); !all && (name[0] == '.' || name[0] == '_') {
			return false
		}
	}
	return false
}

func (s *scan) quoted(ref string, code bool) {
	switch {
	case !strings.Contains(ref, "*"):
		if s.name(ref); !s.settings {
			s.folder(ref)
		}
	case strings.HasPrefix(path.Base(s.f), "content.config."): // Astro resolves it from the root
		for _, b := range base.FindAllStringSubmatch(s.text, -1) {
			s.glob("", path.Join(b[1], ref))
		}
	case code && !s.settings:
		s.glob(s.f, ref)
	}
}

// decoded undoes %20 and the like; what is not an encoded URL stays as it is.
func decoded(ref string) string {
	if strings.Contains(ref, "%") {
		if plain, err := url.PathUnescape(ref); err == nil {
			return plain
		}
	}
	return ref
}

// name follows one reference: from the folder of the file first, then the longest tail of it
// that some file has. That covers aliases such as @/lib/x without reading any tsconfig.
func (s *scan) name(ref string) {
	ref, _, _ = strings.Cut(ref, "?")
	if at := strings.LastIndex(ref, "#"); at > 0 {
		ref = ref[:at]
	}
	ref = decoded(ref)
	alias := slices.ContainsFunc([]string{"./", "../", "@/", "~/", "/", "$lib/", "#"}, func(p string) bool { return strings.HasPrefix(ref, p) })
	plain := path.Join(".", strings.TrimLeft(strings.TrimPrefix(ref, "$lib/"), "@~#/"))
	for strings.HasPrefix(plain, "../") {
		plain = plain[3:]
	}
	try := [][2]string{{ref, plain}}
	if bare := jsExt.ReplaceAllString(ref, ""); bare != ref {
		try = append(try, [2]string{bare, jsExt.ReplaceAllString(plain, "")}) // TypeScript imports x.ts as ./x.js
	}
	for _, r := range try {
		here := path.Join(path.Dir(s.f), r[0])
		if to, ok := s.index[here]; ok {
			s.add([]int{to})
			return
		}
		if strings.Contains(r[0], "/") && s.add(s.whole(here)) {
			return
		}
	}
	for _, r := range try {
		many := strings.Contains(r[1], "/")
		for p, more := r[1], true; more; _, p, more = strings.Cut(p, "/") {
			// one word alone says too little: "next/link" is not our link.tsx
			if (strings.Contains(p, "/") || path.Ext(p) != "" && r[0] == ref || alias && many) && s.add(s.names[p]) {
				return
			}
		}
	}
	if !strings.Contains(plain, "/") && webCode.MatchString(s.f) {
		s.add(s.aliased(ref, plain))
	}
	if !strings.Contains(ref, "/") { // app.main:app
		s.add(s.only(s.names[strings.ReplaceAll(ref, ".", "/")], ".py"))
	}
}

// aliased follows "@/types" in the closest project that has it. Only its tsconfig knows if @ is the
// folder or its src: with both, both are in use.
func (s *scan) aliased(ref, name string) (out []int) {
	from := []string{"", "src"}
	switch {
	case strings.HasPrefix(ref, "$lib/"):
		from = []string{"lib", "src/lib"}
	case !strings.HasPrefix(ref, "@/") && !strings.HasPrefix(ref, "~/"):
		return nil
	}
	for d := path.Dir(s.f); ; d = path.Dir(d) {
		project := func(name string) bool { return s.Has(path.Join(d, name)) }
		if d == "." || project("package.json") || project("tsconfig.json") || project("jsconfig.json") {
			for _, src := range from {
				out = append(out, s.whole(path.Join(d, src, name))...)
			}
		}
		if d == "." || len(out) > 0 {
			return out
		}
	}
}

// whole are the files with exactly this path, the extension aside.
func (g *graph) whole(p string) (out []int) {
	for _, i := range g.names[p] {
		if bare := codeExt.ReplaceAllString(g.Files[i], ""); bare == p || path.Dir(bare) == p {
			out = append(out, i)
		}
	}
	return out
}

func (g *graph) only(files []int, ext string) (out []int) {
	for _, i := range files {
		if strings.HasSuffix(g.Files[i], ext) {
			out = append(out, i)
		}
	}
	return out
}

// folder remembers readdir("content/posts"): its files may be read without their names.
func (s *scan) folder(ref string) {
	var found []string
	plain := path.Join(".", strings.TrimLeft(ref, "@~#./"))
	if here := path.Join(path.Dir(s.f), ref); strings.Contains(ref, "/") && s.dirs[here] && here != "." {
		found = []string{here}
	} else {
		for _, d := range s.folders[plain] {
			if d == plain || strings.Contains(plain, "/") {
				found = append(found, d)
			}
		}
	}
	if len(found) > 0 && s.isReader() {
		s.opens = append(s.opens, found...)
	}
}

// glob adds the files a pattern or a name built from parts can reach; from is the file whose
// folder it starts at.
func (s *scan) glob(from, ref string) {
	for strings.HasPrefix(ref, "*/") { // $DIR/prompts/$STEP.json
		ref = ref[2:]
	}
	before, _, _ := strings.Cut(ref, "*")
	if strings.Contains(before, "://") || strings.HasPrefix(ref, "**") {
		return
	}
	here, tail := path.Join(path.Dir(from), ref), strings.TrimLeft(ref, "@~#./")
	if !strings.Contains(before, "/") { // `${step}.schema.json` is a file near this one
		if strings.Contains(ref, "/") || path.Ext(ref) == "" {
			return
		}
		near := path.Dir(from)
		if up := path.Dir(near); up != "." {
			near = up
		}
		here = path.Join(near, "**", ref)
	}
	if !strings.Contains(before, "/") || strings.HasPrefix(tail, "*") {
		tail = ""
	}
	key := here + "\n" + tail
	if hits, ok := s.globs.Load(key); ok {
		s.add(hits.([]int))
		return
	}
	var hits []int
	end := ref[strings.LastIndex(ref, "*")+1:]
	near := strings.Trim(path.Base(strings.TrimSuffix(before, "/")), ".") // a cheap test before the real match
	for to, file := range s.Files {
		if !strings.Contains(file, near) || path.Ext(end) != "" && !strings.HasSuffix(file, end) {
			continue
		}
		if config.Match(here, file) || tail != "" && (config.Match("**/"+tail, file) || config.Match("**/"+tail+".*", file)) {
			hits = append(hits, to)
		}
	}
	s.globs.Store(key, hits)
	s.add(hits)
}

func (s *scan) python() {
	add := func(module string) {
		dots := len(module) - len(strings.TrimLeft(module, "."))
		p := strings.ReplaceAll(module[dots:], ".", "/")
		if dots > 0 {
			s.add(s.only(s.whole(path.Join(path.Dir(s.f), strings.Repeat("../", dots-1), p)), ".py"))
			return
		}
		s.add(s.only(s.names[p], ".py"))
	}
	for _, m := range pyImport.FindAllStringSubmatch(s.text, -1) {
		if m[1] == "" {
			for _, n := range pyName.FindAllString(m[3], -1) {
				add(n)
			}
			continue
		}
		add(m[1])
		for _, n := range pyName.FindAllString(m[2], -1) {
			add(strings.TrimSuffix(m[1], ".") + "." + n)
		}
	}
}

// oddNames looks for the names no pattern above can read, such as "my photo (1).png".
func (g *graph) oddNames() {
	var read []int
	for to, f := range g.Files {
		base := path.Base(f)
		if len(g.from[to]) > 0 || !strings.ContainsAny(base, " ()[]{}&,;'!=") {
			continue
		}
		if read == nil {
			for i := range g.text {
				if !g.silent(g.Files[i]) {
					read = append(read, i)
				}
			}
		}
		spaces := strings.ReplaceAll(base, " ", "%20")
		spelled := slices.Compact([]string{base, spaces})
		for _, i := range read {
			if i != to && slices.ContainsFunc(spelled, func(s string) bool { return strings.Contains(g.text[i], s) }) {
				g.from[to][i] = true
			}
		}
	}
}
