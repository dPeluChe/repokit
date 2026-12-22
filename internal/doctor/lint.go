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
	"github.com/dPeluChe/repokit/internal/gitx"
	"github.com/dPeluChe/repokit/internal/hooks"
)

const probeName = "repokit_lint_probe"

// language groups the extensions that one linter takes, and the folders it is not expected in.
type language struct {
	files, skip *regexp.Regexp
}

var (
	elsewhere = `(^|/)(tests?|__tests__|scripts|dist|vendor|public|fixtures|testdata|_generated|generated)/|(^|/)\.`
	languages = []language{
		{regexp.MustCompile(`\.(ts|tsx|js|jsx|mjs|cjs|astro|vue|svelte)$`), regexp.MustCompile(`\.d\.ts$|\.(test|spec|config|min)\.|` + elsewhere)},
		{regexp.MustCompile(`\.py$`), regexp.MustCompile(elsewhere)},
		{regexp.MustCompile(`\.go$`), regexp.MustCompile(elsewhere)},
		{regexp.MustCompile(`\.swift$`), regexp.MustCompile(`(^|/)Package\.swift$|` + elsewhere)},
		{regexp.MustCompile(`\.(sh|bash)$`), regexp.MustCompile(`(^|/)(vendor|fixtures|testdata)/|(^|/)\.`)}, // scripts/ is where they live
	}
)

// Broken in every parser: a linter that opens the file has to complain, whatever its rules.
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
		return "let = ;\nlet probe = 1 as! Int;\n" // swiftlint leaves syntax to the compiler: the cast is for it
	case ".sh", ".bash":
		return "if then\n"
	}
	return "const = ;\n"
}

// kind is one extension: where most of its files are, and whether its language is a side one here.
type kind struct {
	ext, dir string
	files    int
	side     bool
}

// kinds finds what a lint should see. A language with less than a tenth of the code, like the two
// scripts of a web app, is a side one.
func kinds(files []string) (out []kind) {
	total, of := 0, make([]int, len(languages))
	dirs := map[string]map[string]int{}
	lang := map[string]int{}
	for _, f := range files {
		i := slices.IndexFunc(languages, func(l language) bool { return l.files.MatchString(f) && !l.skip.MatchString(f) })
		if i < 0 {
			continue
		}
		ext := path.Ext(f)
		if dirs[ext] == nil {
			dirs[ext] = map[string]int{}
		}
		dirs[ext][path.Dir(f)]++
		lang[ext] = i
		of[i]++
		total++
	}
	for _, ext := range slices.Sorted(maps.Keys(dirs)) {
		k := kind{ext: ext, side: of[lang[ext]]*10 < total}
		most := 0
		for _, dir := range slices.Sorted(maps.Keys(dirs[ext])) {
			n := dirs[ext][dir]
			k.files += n
			if n > most {
				k.dir, most = dir, n
			}
		}
		out = append(out, k)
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
	var lints []string
	if cfg != nil {
		for _, c := range cfg.Checks {
			if c.Name == "lint" || strings.HasPrefix(c.Name, "lint-") {
				lints = append(lints, c.Cmd)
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
	found := kinds(files)
	if len(found) == 0 {
		fmt.Fprintln(out, "nothing to prove: no JavaScript, TypeScript, Astro, Vue, Svelte, Python, Go, Swift or shell here")
		return nil
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM) // Ctrl-C must not leave probes behind
	defer cancel()
	var planted []string
	defer func() {
		for _, p := range planted {
			err = errors.Join(err, os.Remove(filepath.Join(root, p)))
		}
	}()
	for _, k := range found {
		p := path.Join(k.dir, probeName+k.ext)
		if err := os.WriteFile(filepath.Join(root, p), []byte(broken(k.ext)), 0o600); err != nil {
			return err
		}
		planted = append(planted, p)
	}
	index, done, err := gitx.WithNewFiles(root) // a lint may ask git for its files
	if err != nil {
		return err
	}
	defer done()
	env := append(append(gitx.CleanEnv(root), index...), "NO_COLOR=1")
	var log []byte
	for _, lint := range lints {
		cmd := exec.CommandContext(ctx, "sh", "-c", lint)
		cmd.Dir, cmd.Env, cmd.WaitDelay = root, env, time.Second
		b, _ := cmd.CombinedOutput() // it has to fail: what matters is what it says
		log = append(append(log, b...), '\n')
	}
	if ctx.Err() != nil {
		return errors.New("stopped")
	}
	r := &report{out: out}
	for _, k := range found {
		seen := regexp.MustCompile(probeName + regexp.QuoteMeta(k.ext) + `([^\w]|$)`).Match(log)
		if !seen && k.side {
			fmt.Fprintf(out, "note  %-10s not linted: %d files, a small part of this repo\n", k.ext, k.files)
			continue
		}
		r.line(seen, k.ext, "the lint sees these files", "NOT linted: a broken file in "+k.dir+"/ passed. Check the globs and the parser of `"+strings.Join(lints, "`, `")+"`")
	}
	if r.failed {
		return hooks.ErrBlocked
	}
	return nil
}
