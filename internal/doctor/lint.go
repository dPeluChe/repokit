package doctor

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"

	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/gitx"
	"github.com/dPeluChe/repokit/internal/hooks"
)

const probeName = "repokit_lint_probe"

var (
	lintable = regexp.MustCompile(`\.(ts|tsx|js|jsx|mjs|cjs|astro|vue|svelte|py)$`)
	notASrc  = regexp.MustCompile(`\.d\.ts$|\.(test|spec|config|min)\.|(^|/)(tests?|__tests__|scripts|dist|vendor|public|fixtures|_generated|generated)/|(^|/)\.`)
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
	}
	return "const = ;\n"
}

// Lint plants a broken file next to a real one of each kind and runs the repo's own lint:
// a kind it does not complain about is a kind nobody is checking.
func Lint(out io.Writer, root, version string) (err error) {
	cfg, err := config.Load(root, version)
	if err != nil {
		return err
	}
	lint, ok := cfg.Find("lint")
	if !ok {
		return fmt.Errorf("%s has no check named lint", config.File)
	}
	files, err := gitx.Files(root, "ls-files", "-z")
	if err != nil {
		return err
	}
	var exts, planted []string
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM) // Ctrl-C must not leave probes behind
	defer func() {
		signal.Stop(stop)
		for _, p := range planted {
			err = errors.Join(err, os.Remove(p))
		}
	}()
	for _, f := range files {
		ext := path.Ext(f)
		if !lintable.MatchString(f) || notASrc.MatchString(f) || slices.Contains(exts, ext) {
			continue
		}
		p := filepath.Join(root, path.Dir(f), probeName+ext)
		if err := os.WriteFile(p, []byte(broken(ext)), 0o600); err != nil {
			return err
		}
		exts, planted = append(exts, ext), append(planted, p)
	}
	if len(exts) == 0 {
		fmt.Fprintln(out, "nothing to prove: no JavaScript, TypeScript, Astro, Vue, Svelte or Python here")
		return nil
	}
	cmd := exec.Command("sh", "-c", lint.Cmd)
	cmd.Dir, cmd.Env = root, append(gitx.CleanEnv(root), "NO_COLOR=1")
	var log strings.Builder
	cmd.Stdout, cmd.Stderr = &log, &log
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait() // it has to fail: what matters is what it says
		close(done)
	}()
	select {
	case <-stop:
		_ = cmd.Process.Kill()
		return errors.New("stopped")
	case <-done:
	}
	r := &report{out: out}
	for _, ext := range exts {
		seen := regexp.MustCompile(probeName + regexp.QuoteMeta(ext) + `([^\w]|$)`).MatchString(log.String())
		r.line(seen, ext, "the lint sees these files", "NOT linted: a broken file passed. Check the globs and the parser of `"+lint.Cmd+"`")
	}
	if r.failed {
		return hooks.ErrBlocked
	}
	return nil
}
