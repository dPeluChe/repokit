package doctor

import (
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
	"strings"
	"syscall"
	"time"

	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/detect"
	"github.com/dPeluChe/repokit/internal/gitx"
	"github.com/dPeluChe/repokit/internal/hooks"
	"github.com/dPeluChe/repokit/internal/report"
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

// mayLint: a linter can have a name of its own, such as `scripts` for shellcheck. Only the checks
// of commit and push, which are quick; a compiler sees every file and proves nothing about a lint.
func mayLint(cfg *config.Config, c config.Check) bool {
	for _, not := range []string{"typecheck", "build", "test"} {
		if strings.HasPrefix(c.Name, not) {
			return false
		}
	}
	return slices.Contains(cfg.Commit, c.Name) || slices.Contains(cfg.Push, c.Name)
}

// Lint plants a broken file next to the real ones of each kind and runs the repo's own lint:
// a kind it does not complain about is a kind nobody is checking.
func Lint(out io.Writer, root, version string) (err error) {
	cfg, err := config.Load(root, version)
	if err != nil {
		return err
	}
	var lints, whens []string
	var others []config.Check
	if cfg != nil {
		for _, c := range cfg.Checks {
			if c.Name != "lint" && !strings.HasPrefix(c.Name, "lint-") {
				if mayLint(cfg, c) {
					others = append(others, c)
				}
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
	found := plants(files, whens)
	if len(found) == 0 {
		fmt.Fprintln(out, "nothing to prove: no kind of code here that this can test")
		return nil
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM) // Ctrl-C must not leave probes behind
	defer cancel()
	var planted []string
	defer func() {
		for _, p := range planted {
			err = errors.Join(err, os.Remove(p))
		}
	}()
	name := func(i int) string { return fmt.Sprintf("%s_%d%s", probeName, i, found[i].ext) } // a log may leave the folder out
	put := func(dir, name, text string) error {
		p := filepath.Join(root, dir, name)
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // never over a file that is there
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("%s is already there, maybe from a run that was killed: look at it and delete it", p)
		}
		if err != nil {
			return err
		}
		planted = append(planted, p)
		_, err = f.WriteString(text)
		return errors.Join(err, f.Close())
	}
	for i, k := range found {
		if err := put(k.dir, name(i), broken(k.ext)); err != nil {
			return err
		}
		if text := sloppy(k.ext); text != "" {
			if err := put(k.dir, "rules_"+name(i), text); err != nil {
				return err
			}
		}
	}
	index, done, err := gitx.WithNewFiles(root) // a lint may ask git for its files
	if err != nil {
		return err
	}
	defer done()
	env := append(append(gitx.CleanEnv(root), index...), "NO_COLOR=1")
	// it has to fail and to name the file: a command that passes may only be listing it
	try := func(command string) string {
		cmd := exec.CommandContext(ctx, "sh", "-c", command)
		cmd.Dir, cmd.Env, cmd.WaitDelay = root, env, time.Second
		b, err := cmd.CombinedOutput()
		if err == nil {
			return ""
		}
		return string(b) + "\n"
	}
	log := ""
	other := map[string][]string{} // the lints that failed for a reason of their own
	for _, lint := range lints {
		said := try(lint)
		log += said
		if said != "" && !strings.Contains(said, probeName) {
			other[lint] = report.Tail(said)
		}
	}
	named := func(log, file string) bool {
		return regexp.MustCompile(`(^|[^\w])` + regexp.QuoteMeta(file) + `([^\w]|$)`).MatchString(log)
	}
	by := map[int]string{} // the kinds that only a check with another name sees
	for _, c := range others {
		var left []int
		for i, k := range found {
			if by[i] == "" && !named(log, name(i)) && (c.When == "" || config.Match(c.When, path.Join(k.dir, name(i)))) {
				left = append(left, i)
			}
		}
		if len(left) == 0 {
			continue
		}
		said := try(c.Cmd)
		for _, i := range left {
			if named(said, name(i)) {
				by[i] = c.Name
			}
		}
	}
	if ctx.Err() != nil {
		return errors.New("stopped")
	}
	r := &proof{out: out}
	for i, k := range found {
		where := k.dir + "/"
		if k.dir == "." {
			where = "the root"
		}
		if by[i] != "" {
			r.line(true, k.ext, "the check `"+by[i]+"` sees them in "+where, "")
			continue
		}
		seen := named(log, name(i))
		if !seen && k.side {
			r.note(k.ext, fmt.Sprintf("NOT linted, tried in %s: %d files, only helpers or a small part of the code", where, k.files))
			continue
		}
		if seen && sloppy(k.ext) != "" && !named(log, "rules_"+name(i)) {
			r.note(k.ext, fmt.Sprintf("only the syntax: in %s, no rule complained about `debugger` and an unknown name. Its config may have no rules for %s, unless it stops at the first error", where, k.ext))
			continue
		}
		r.line(seen, k.ext, "the lint sees them in "+where, "NOT linted: a broken file in "+where+" passed. Check the globs and the parser of `"+strings.Join(lints, "`, `")+"`")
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
