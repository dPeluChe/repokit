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

// language is what one linter takes: its files, the ones no lint is expected to read, and the
// part of the code, one in `main`, from which a lint has to see it.
type language struct {
	files, skip *regexp.Regexp
	main        int
}

var (
	built     = `(?i)(^|/)(dist|public|_?generated)/|(^|/)\.`
	aside     = regexp.MustCompile(built + `|(^|/)(tests?|__tests__|scripts)/`)
	languages = []language{
		{regexp.MustCompile(`\.(ts|tsx|js|jsx|mjs|cjs|astro|vue|svelte)$`), regexp.MustCompile(aside.String() + `|\.d\.ts$|\.(test|spec|config|min)\.`), 10},
		{regexp.MustCompile(`\.py$`), aside, 10},
		{regexp.MustCompile(`\.go$`), aside, 10},
		{regexp.MustCompile(`\.swift$`), regexp.MustCompile(aside.String() + `|(^|/)Package\.swift$`), 10},
		{regexp.MustCompile(`\.(sh|bash)$`), regexp.MustCompile(built), 2}, // as in detect: helper scripts are not the project
	}
)

// Broken in every parser, so a linter that opens the file complains. swiftlint leaves syntax to
// the compiler: the cast is for its default rules.
func broken(ext string) string {
	switch ext {
	case ".py":
		return "def (:\n"
	case ".astro":
		return "---\nconst = ;\n---\n<div></div>\n"
	case ".vue", ".svelte":
		return "<script>\nconst = ;\n</script>\n"
	case ".go":
		return "package = ;\n"
	case ".swift":
		return "let = ;\nlet probe = 1 as! Int;\n"
	case ".sh", ".bash":
		return "if then\n"
	}
	return "const = ;\n"
}

// plant is a kind of file that a lint should see, and the folder that has most of them.
type plant struct {
	ext, dir string
	files    int
	side     bool // a small part of the code: worth a note, not a failure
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
	dirs := map[string]map[string]int{}
	all, count := 0, map[string]int{}
	for _, f := range files {
		if !l.files.MatchString(f) {
			continue
		}
		all++
		if l.skip.MatchString(f) {
			continue
		}
		ext := path.Ext(f)
		if dirs[ext] == nil {
			dirs[ext] = map[string]int{}
		}
		dirs[ext][path.Dir(f)]++
		count[ext]++
	}
	for _, ext := range slices.Sorted(maps.Keys(dirs)) {
		most := slices.MaxFunc(slices.Sorted(maps.Keys(dirs[ext])), func(a, b string) int { return cmp.Compare(dirs[ext][a], dirs[ext][b]) })
		out = append(out, plant{ext, most, count[ext], all*l.main < total})
	}
	return out
}

// Lint plants a broken file next to the real ones of each kind and runs the repo's own lint:
// a kind it does not complain about is a kind nobody is checking.
func Lint(out io.Writer, root, version string) (err error) {
	cfg, err := config.Load(root, version)
	if err != nil {
		return err
	}
	var lints, whens []string
	if cfg != nil {
		for _, c := range cfg.Checks {
			if c.Name != "lint" && !strings.HasPrefix(c.Name, "lint-") {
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
	for i, k := range found {
		p := filepath.Join(root, k.dir, name(i))
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // never over a file that is there
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("%s is already there, maybe from a run that was killed: look at it and delete it", p)
		}
		if err != nil {
			return err
		}
		planted = append(planted, p)
		_, err = f.WriteString(broken(k.ext))
		if err := errors.Join(err, f.Close()); err != nil {
			return err
		}
	}
	index, done, err := gitx.WithNewFiles(root) // a lint may ask git for its files
	if err != nil {
		return err
	}
	defer done()
	env := append(append(gitx.CleanEnv(root), index...), "NO_COLOR=1")
	var log []byte
	other := map[string][]string{} // the lints that failed for a reason of their own
	for _, lint := range lints {
		cmd := exec.CommandContext(ctx, "sh", "-c", lint)
		cmd.Dir, cmd.Env, cmd.WaitDelay = root, env, time.Second
		// it has to fail and to name the file: a command that passes may only be listing it
		if b, err := cmd.CombinedOutput(); err != nil {
			log = append(append(log, b...), '\n')
			if !strings.Contains(string(b), probeName) {
				other[lint] = report.Tail(string(b))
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
		seen := regexp.MustCompile(regexp.QuoteMeta(name(i)) + `([^\w]|$)`).Match(log)
		if !seen && k.side {
			r.note(k.ext, fmt.Sprintf("not linted in %s: %d files, a small part of the code", where, k.files))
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
