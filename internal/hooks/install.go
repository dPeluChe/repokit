package hooks

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/gitx"
)

var Events = []string{"pre-commit", "commit-msg", "pre-push"}

const trustKey = "repokit.trusted"

// Untrusted is what the hooks do with commands nobody approved in this clone.
const Untrusted = "a commit skips them and a push that needs them stops"

// Trusted lives in the clone's own git config, which a repository cannot ship: a global
// hook must not run commands from a repo somebody just cloned, or that a pull changed. Each
// approved set of commands stays, so two branches do not ask in turns.
func Trusted(root string, cfg *config.Config) bool {
	v, _ := gitx.Run(root, "config", "--local", "--get-all", trustKey)
	return slices.Contains(strings.Fields(v), commands(cfg))
}

func Trust(root string, cfg *config.Config) error {
	if Trusted(root, cfg) {
		return nil
	}
	_, err := gitx.Run(root, "config", "--local", "--add", trustKey, commands(cfg))
	return err
}

// Waiting is what to say where the checks do run, when the hooks of this clone will not run them.
func Waiting(root string, cfg *config.Config) string {
	if _, on := Installed("pre-push"); !on || len(cfg.Quick()) == 0 || Trusted(root, cfg) { // CI has no hooks
		return ""
	}
	return "this clone has not approved the commands in " + config.File + ", or they changed: " + Untrusted + ". Read them, then run `repokit trust`"
}

func commands(cfg *config.Config) string {
	var all strings.Builder
	for _, c := range cfg.Checks {
		fmt.Fprintf(&all, "%q %q\n", c.Name, c.Cmd)
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(all.String())))[:16]
}

// Install registers the hooks once per machine, next to whatever hooks a repo has.
func Install() (string, error) {
	if err := supported(); err != nil {
		return "", err
	}
	// the name on PATH survives an upgrade; the resolved path of this binary may not
	bin, err := exec.LookPath("repokit")
	if err != nil {
		return "", errors.New("repokit is not on your PATH: git needs a fixed place to find it")
	}
	for _, e := range Events {
		for _, kv := range [][2]string{{"command", gitx.Quote(bin) + " hook " + e}, {"event", e}} {
			if _, err := gitx.Run("", "config", "--global", "--replace-all", section(e)+"."+kv[0], kv[1]); err != nil {
				return "", err
			}
		}
	}
	return bin, nil
}

func Uninstall() error {
	for _, e := range Events {
		if _, ok := Installed(e); ok {
			if _, err := gitx.Run("", "config", "--global", "--remove-section", section(e)); err != nil {
				return err
			}
		}
	}
	return nil
}

func Installed(event string) (string, bool) {
	v, err := gitx.Run("", "config", "--global", section(event)+".command")
	return v, err == nil && v != ""
}

func section(event string) string { return "hook.repokit-" + event }

// NeedsGit is the first version with hooks in its config.
const NeedsGit = "2.54"

var gitVersion = regexp.MustCompile(`(\d+)\.(\d+)`)

// NewEnough reads what `git version` says.
func NewEnough(version string) bool {
	m := gitVersion.FindStringSubmatch(version)
	if m == nil {
		return false
	}
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	return major > 2 || major == 2 && minor >= 54
}

func supported() error {
	out, err := gitx.Run("", "version")
	if err != nil || NewEnough(out) {
		return err
	}
	return fmt.Errorf("global hooks need git %s or newer and this is %q", NeedsGit, out)
}
