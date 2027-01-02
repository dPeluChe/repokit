// Package doctor proves that the checks really work, instead of reading that they should.
package doctor

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dPeluChe/repokit/internal/agent"
	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/gitx"
	"github.com/dPeluChe/repokit/internal/hooks"
	"github.com/dPeluChe/repokit/internal/migrate"
)

type proof struct {
	out    io.Writer
	failed bool
}

func (r *proof) line(ok bool, name, good, bad string) {
	if ok {
		fmt.Fprintf(r.out, "ok    %-10s %s\n", name, good)
		return
	}
	r.failed = true
	fmt.Fprintf(r.out, "FAIL  %-10s %s\n", name, bad)
}

func (r *proof) note(name, text string) { fmt.Fprintf(r.out, "note  %-10s %s\n", name, text) }

// Machine commits a fake secret in a throwaway repo, through your real git config.
func Machine(out io.Writer) error {
	r := &proof{out: out}
	fmt.Fprintln(out, "This machine, for every repo:")
	cmd, installed := hooks.Installed("pre-commit")
	r.line(installed, "hooks", "registered: "+strings.TrimSuffix(cmd, " hook pre-commit"), "not registered: `repokit install`")
	if installed {
		if err := probe(r); err != nil {
			return err
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		for _, f := range slices.Sorted(maps.Keys(agent.Agents(home))) {
			if agent.Behind(f) {
				r.note("agents", f+" has the hooks of an older repokit: `repokit update`")
			}
		}
	}
	if r.failed {
		return hooks.ErrBlocked
	}
	return nil
}

func probe(r *proof) error {
	dir, err := os.MkdirTemp("", "repokit-doctor-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	git := func(args ...string) (string, error) {
		c := exec.Command("git", append([]string{"-c", "user.name=repokit", "-c", "user.email=repokit@localhost", "-c", "commit.gpgsign=false", "-c", "protocol.file.allow=always"}, args...)...)
		c.Dir, c.Env = dir, append(gitx.CleanEnv(dir), "REPOKIT_NO_UPDATE=1")
		b, err := c.CombinedOutput()
		return string(b), err
	}
	if out, err := git("init", "-q"); err != nil {
		return errors.New(out)
	}
	try := func(name, text string) (string, error) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			return "", err
		}
		if out, err := git("add", "-f", name); err != nil {
			return out, err
		}
		return git("commit", "-q", "-m", "probe\n\nCo-Authored-By: Claude <noreply@anthropic.com>")
	}
	// put together here so this file does not hold a secret itself
	out, err := try("probe.txt", "key = \"gh"+"p_x7Kq2mZ9vR4tB1nW8sD3fG6hJ5kL0pQaYcUe\"\n")
	r.line(err != nil && strings.Contains(out, "BLOCKED secrets"), "secrets", "a planted token was blocked", "a planted token got into a commit:\n"+out)
	_, _ = git("rm", "-q", "-f", "--cached", "probe.txt")
	out, err = try(".env", "A=1\n")
	r.line(err != nil && strings.Contains(out, "BLOCKED env-files"), "env-files", "a planted .env was blocked", "a planted .env got into a commit:\n"+out)
	_, _ = git("rm", "-q", "-f", "--cached", ".env")
	out, err = try("ok.txt", "hello\n")
	msg, _ := git("log", "-1", "--format=%B")
	r.line(err == nil && !strings.Contains(msg, "Claude"), "signature", "a clean commit passed without the agent signature", "a clean commit failed or kept the agent signature:\n"+out+msg)
	return push(r, dir, git, try)
}

func push(r *proof, dir string, git func(...string) (string, error), try func(string, string) (string, error)) error {
	if out, err := git("init", "-q", "--bare", "remote.git"); err != nil {
		return errors.New(out)
	}
	if out, err := try(config.File, "checks: {probe: exit 1}\npush: [probe]\n"); err != nil {
		return errors.New(out)
	}
	cfg, err := config.Load(dir, "")
	if err != nil {
		return err
	}
	if err := hooks.Trust(dir, cfg); err != nil {
		return err
	}
	out, err := git("push", "-q", "./remote.git", "HEAD:refs/heads/main")
	r.line(err != nil && strings.Contains(out, "FAIL probe"), "push", "a push with a failing check was stopped", "a push with a failing check went through, or failed for another reason:\n"+out)
	return nil
}

// Repo checks what the repo says, and then what this clone needs for the hooks to reach it.
func Repo(out io.Writer, root, version string) error {
	r := &proof{out: out}
	fmt.Fprintln(out, "\nThe repo, the same in every clone:")
	cfg, err := config.Load(root, version)
	switch {
	case err != nil:
		r.line(false, "config", "", err.Error())
	case cfg == nil:
		r.note("config", "no "+config.File+": only the rules run. `repokit prompt` explains how to write it")
	default:
		r.line(true, "config", fmt.Sprintf("%d checks, %d on commit, %d on push", len(cfg.Checks), len(cfg.Commit), len(cfg.Push)), "")
	}
	if migrate.Wired(root) {
		r.note("flowkit", "this repo still has flowkit: see `repokit clean`")
	}
	fmt.Fprintln(out, "\nThis clone, which only matters to commit and push from it:")
	reached := true
	for _, e := range hooks.Events {
		if list, err := gitx.Run(root, "hook", "list", e); err != nil || !slices.Contains(strings.Fields(strings.ReplaceAll(list, "\t", ":")), "repokit-"+e) { // "disabled<tab>name" is off
			reached = false
			r.line(false, "hooks", "", "git does not run repokit on "+e+" here: look at `git hook list "+e+"`")
		}
	}
	if reached {
		r.line(true, "hooks", "git runs repokit here", "")
	}
	if cfg != nil && len(cfg.Commit)+len(cfg.Push) > 0 {
		r.line(hooks.Trusted(root, cfg), "trust", "this clone may run the checks", "nobody approved the commands, so "+hooks.Untrusted+": read "+config.File+", then `repokit trust`")
	}
	if r.failed {
		return hooks.ErrBlocked
	}
	return nil
}
