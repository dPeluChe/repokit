package doctor

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"os/signal"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/detect"
	"github.com/dPeluChe/repokit/internal/gitx"
	"github.com/dPeluChe/repokit/internal/hooks"
	"github.com/dPeluChe/repokit/internal/report"
	"github.com/dPeluChe/repokit/internal/runner"
	"github.com/dPeluChe/repokit/internal/tree"
)

const probeName = "repokit_lint_probe"

// language is what one linter takes: its files, the ones no lint is expected to read, the
// helpers it may leave out, and the part of the code, one in `main`, from which it has to see it.
type language struct {
	files, skip, aside *regexp.Regexp
	main               int
}

var (
	built     = regexp.MustCompile(`(?i)(^|/)(dist|public|_?generated)/|(^|/)\.`)
	aside     = regexp.MustCompile(`(?i)(^|/)(tests?|__tests__|scripts)/`)
	languages = []language{
		{regexp.MustCompile(`\.(ts|tsx|js|jsx|mjs|cjs|astro|vue|svelte)$`), regexp.MustCompile(built.String() + `|\.d\.ts$|\.(test|spec|config|min)\.`), aside, 10},
		{regexp.MustCompile(`\.py$`), built, aside, 10},
		{regexp.MustCompile(`\.go$`), built, aside, 10},
		{regexp.MustCompile(`\.swift$`), regexp.MustCompile(built.String() + `|(^|/)Package\.swift$`), aside, 10},
		{regexp.MustCompile(`\.(sh|bash)$`), built, nil, 2}, // as in detect: helper scripts are not the project
	}
)

// Broken in every parser, so a linter that opens the file complains. swiftlint leaves syntax to
// the compiler: the cast is for its default rules.
func broken(ext string) string {
	switch ext {
	case ".py":
		return "def (:\n"
	case ".go":
		return "package = ;\n"
	case ".swift":
		return "let = ;\nlet probe = 1 as! Int;\n"
	case ".sh", ".bash":
		return "if then\n"
	}
	return script(ext, "const = ;\n")
}

func script(ext, code string) string {
	switch ext {
	case ".astro":
		return "---\n" + code + "---\n<div></div>\n"
	case ".vue", ".svelte":
		return "<script>\n" + code + "</script>\n"
	}
	return code
}

// sloppy parses, and breaks a rule that every set of recommended ones has: ESLint reads .js and
// .mjs also when the config of the project has no rules for them.
func sloppy(ext string) string {
	switch ext {
	case ".py", ".go", ".swift", ".sh", ".bash":
		return ""
	}
	return script(ext, "debugger;\nif (repokitProbe = 2) {}\n")
}

// plant is a kind of file that a lint should see, and the folder that has most of them.
type plant struct {
	ext, dir string
	files    int
	side     bool // a small part of the code, or only helpers: worth a note, not a failure
}

// plants looks at the files of each `when` on its own, so every package of a monorepo gets its
// probes, and then at the files that no `when` takes.
func plants(files, whens []string) (out []plant) {
	in := map[string][]string{}
	code := 0
	for _, f := range files {
		if tree.Borrowed(f) {
			continue
		}
		if detect.IsCode(f) {
			code++
		}
		taken := false
		for _, w := range whens {
			if config.Match(w, f) {
				in[w], taken = append(in[w], f), true
			}
		}
		if !taken {
			in[""] = append(in[""], f)
		}
	}
	for _, when := range slices.Sorted(maps.Keys(in)) {
		total := code
		if when != "" {
			total = len(slices.DeleteFunc(slices.Clone(in[when]), func(f string) bool { return !detect.IsCode(f) }))
		}
		for _, l := range languages {
			for _, p := range l.plants(in[when], total) {
				// two patterns can lead to one folder, and some tools stop at the first broken file
				if i := slices.IndexFunc(out, func(o plant) bool { return o.dir == p.dir && o.ext == p.ext }); i >= 0 {
					out[i].files, out[i].side = max(out[i].files, p.files), out[i].side && p.side
				} else {
					out = append(out, p)
				}
			}
		}
	}
	return out
}

func (l language) plants(files []string, total int) (out []plant) {
	main, helpers := map[string]map[string]int{}, map[string]map[string]int{} // files by ext and folder
	all := 0
	for _, f := range files {
		if !l.files.MatchString(f) {
			continue
		}
		all++
		if l.skip.MatchString(f) {
			continue
		}
		in, ext := main, path.Ext(f)
		if l.aside != nil && l.aside.MatchString(f) {
			in = helpers
		}
		if in[ext] == nil {
			in[ext] = map[string]int{}
		}
		in[ext][path.Dir(f)]++
	}
	for _, ext := range slices.Sorted(maps.Keys(main)) {
		out = append(out, most(ext, main[ext], all*l.main < total))
	}
	for _, ext := range slices.Sorted(maps.Keys(helpers)) {
		if main[ext] == nil {
			out = append(out, most(ext, helpers[ext], true))
		}
	}
	return out
}

func most(ext string, dirs map[string]int, side bool) plant {
	p := plant{ext: ext, side: side}
	for _, dir := range slices.Sorted(maps.Keys(dirs)) {
		if p.files += dirs[dir]; dirs[dir] > dirs[p.dir] {
			p.dir = dir
		}
	}
	return p
}

var public = regexp.MustCompile(`(^|/)public/`)

// untried are, by kind, the files in public/ of a kind that gets no probe. Most are copies or builds,
// but a project can write one by hand there, and silence reads as a pass.
func untried(files []string, tried []plant) map[string][]string {
	left := map[string][]string{}
	for _, f := range files {
		ext, inside := path.Ext(f), public.ReplaceAllString(f, "$1") // what would be skipped anywhere else is no news here
		if inside != f && !tree.Borrowed(f) &&
			slices.ContainsFunc(languages, func(l language) bool { return l.files.MatchString(f) && !l.skip.MatchString(inside) }) &&
			!slices.ContainsFunc(tried, func(p plant) bool { return p.ext == ext }) {
			left[ext] = append(left[ext], f)
		}
	}
	return left
}

// rename: a linter is only known by its name. A formatter or a compiler also complains about a
// broken file, and proves nothing about a lint.
const rename = ". If another check lints them, name it `lint-<something>`"

// Lint plants a broken file next to the real ones of each kind and runs the repo's own lint:
// a kind it does not complain about is a kind nobody is checking.
func Lint(out io.Writer, root, version string, strict bool) error {
	cfg, err := config.Load(root, version)
	if err != nil {
		return err
	}
	var lints, whens []string
	var types []config.Check
	if cfg != nil {
		for _, c := range cfg.Checks {
			if strings.HasPrefix(c.Name, "typecheck") {
				types = append(types, c)
			}
			if !c.IsLint() {
				continue
			}
			lints = append(lints, c.Cmd)
			if c.When != "" && !slices.Contains(whens, c.When) {
				whens = append(whens, c.When)
			}
		}
	}
	if len(lints) == 0 {
		return fmt.Errorf("%s has no check named lint", config.File)
	}
	files, err := gitx.Files(root, "ls-files", "-z")
	if err != nil {
		return err
	}
	files = slices.DeleteFunc(files, func(f string) bool { // a sparse checkout does not have them all
		_, err := os.Lstat(filepath.Join(root, f))
		return err != nil
	})
	type probe struct {
		plant
		file string
	}
	var found []probe
	var ids []string
	kinds := plants(files, whens)
	r := &proof{out: out}
	away := untried(files, kinds)
	for _, ext := range slices.Sorted(maps.Keys(away)) {
		some := away[ext]
		r.note(ext, fmt.Sprintf("not tried: %d files in public/, such as %s. If somebody writes them by hand, check that a lint reads them", len(some), some[0]))
	}
	for i, k := range kinds {
		ids = append(ids, strconv.Itoa(i))
		found = append(found, probe{k, fmt.Sprintf("%s_%d%s", probeName, i, k.ext)}) // a log may leave the folder out
	}
	if len(found) == 0 {
		fmt.Fprintln(out, "nothing to prove: no kind of code here that this can test")
		return nil
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM) // Ctrl-C must not leave probes behind
	defer cancel()
	defer runner.Alone(out, root)()
	fmt.Fprintln(out, "broken files go into this folder until this ends: a build or a lint started by hand now can fail because of them")
	probes := func() ([]string, error) { return gitx.Files(root, "ls-files", "-o", "-z", "--", "*"+probeName+"*") } // ignored ones too
	mine, err := probes()
	if err != nil {
		return err
	}
	// a lint that compiles leaves its own copy of a probe, and the next lint would read it: probe_0.d.ts, probe_0/index.js
	ours := regexp.MustCompile(`(^|/)(rules_)?` + probeName + `_(` + strings.Join(ids, "|") + `)(\D|$)`)
	var planted []string
	sweep := func() error {
		now, err := probes()
		if err != nil {
			now = planted
		}
		for _, f := range now {
			if ours.MatchString(f) && !slices.Contains(mine, f) {
				err = errors.Join(err, os.Remove(filepath.Join(root, f)))
				if dir := filepath.Dir(f); ours.MatchString(filepath.Base(dir)) {
					_ = os.Remove(filepath.Join(root, dir)) // only an empty one goes
				}
			}
		}
		planted = nil
		return err
	}
	put := func(dir, name, text string) error {
		if text == "" {
			return nil
		}
		p := filepath.Join(root, dir, name)
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // never over a file that is there
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("%s is already there, maybe from a run that was killed: look at it and delete it", p)
		}
		if err != nil {
			return err
		}
		planted = append(planted, filepath.Join(dir, name))
		_, err = f.WriteString(text)
		return errors.Join(err, f.Close())
	}
	type failure struct{ cmd, out string }
	try := func(kinds []probe, cmds []string) (failed []failure, err error) {
		defer func() { err = errors.Join(err, sweep()) }()
		for _, k := range kinds {
			if err := errors.Join(put(k.dir, k.file, broken(k.ext)), put(k.dir, "rules_"+k.file, sloppy(k.ext))); err != nil {
				return nil, err
			}
		}
		index, done, err := gitx.WithNewFiles(root) // a lint may ask git for its files
		if err != nil {
			return nil, err
		}
		defer done()
		for _, c := range cmds {
			cmd := exec.CommandContext(ctx, "sh", "-c", c)
			cmd.Dir, cmd.Env, cmd.WaitDelay = root, append(runner.Env(root, c), index...), time.Second
			// it has to fail and to name the file: a command that passes may only be listing it
			if b, err := cmd.CombinedOutput(); err != nil {
				failed = append(failed, failure{c, string(b)})
			}
		}
		if ctx.Err() != nil {
			return nil, errors.New("stopped")
		}
		return failed, nil
	}
	in := func(log, file string) bool {
		return regexp.MustCompile(`(^|[^\w])` + regexp.QuoteMeta(file) + `([^\w]|$)`).MatchString(log)
	}
	log := ""
	named := func(file string) bool { return in(log, file) }
	other := map[string][]string{} // the lints that failed for a reason of their own
	left := found
	for len(left) > 0 { // `tsc && eslint` stops at the first: what it did not reach gets another try
		failed, err := try(left, lints)
		if err != nil {
			return err
		}
		for _, f := range failed {
			log += f.out + "\n"
			if len(left) == len(found) && !strings.Contains(f.out, probeName) {
				other[f.cmd] = report.Tail(f.out)
			}
		}
		still := slices.DeleteFunc(slices.Clone(left), func(k probe) bool { return named(k.file) })
		if len(still) == len(left) {
			break
		}
		left = still
	}
	typed := map[string]string{} // what no lint sees, and the check of types that does
	for _, c := range types {
		if len(left) == 0 {
			break
		}
		failed, err := try(left, []string{c.Cmd})
		if err != nil {
			return err
		}
		for _, k := range left {
			if len(failed) > 0 && in(failed[0].out, k.file) {
				typed[k.file] = ". `" + c.Name + "` does read them, so code that does not compile stops there, and no lint rule looks at it"
			}
		}
	}
	for _, k := range found {
		where := k.dir + "/"
		if k.dir == "." {
			where = "the root"
		}
		seen, hint := named(k.file), cmp.Or(typed[k.file], rename)
		if !seen && k.side && !strict {
			r.note(k.ext, fmt.Sprintf("NOT linted, tried in %s: %d files, only helpers or a small part of the code%s", where, k.files, hint))
			continue
		}
		if seen && sloppy(k.ext) != "" && !named("rules_"+k.file) {
			r.note(k.ext, fmt.Sprintf("only the syntax: in %s, no rule complained about `debugger` and an unknown name. Its config may have no rules for %s, unless it stops at the first error", where, k.ext))
			continue
		}
		r.line(seen, k.ext, "the lint sees them in "+where, "NOT linted: a broken file in "+where+" passed. Check the globs and the parser of `"+strings.Join(lints, "`, `")+"`"+hint)
	}
	if r.failed {
		for _, lint := range slices.Sorted(maps.Keys(other)) {
			r.note("lint", "`"+lint+"` failed and named none of them: it may not work here at all")
			for _, l := range other[lint] {
				fmt.Fprintln(out, "  | "+l)
			}
		}
		return hooks.ErrBlocked
	}
	return nil
}
