package migrate

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/detect"
	"github.com/dPeluChe/repokit/internal/gitx"
)

const remote = "dPeluChe/skills"

var (
	lefthookFiles = []string{"lefthook.yml", "lefthook-local.yml"}
	otherConfigs  = func() (names []string) {
		for _, dir := range []string{"", ".", ".config/"} {
			for _, ext := range []string{"yml", "yaml", "toml", "json", "jsonc"} {
				if name := dir + "lefthook." + ext; !slices.Contains(lefthookFiles, name) {
					names = append(names, name)
				}
			}
		}
		return names
	}()
)

// Wired says whether a repo still gets its hooks from flowkit.
func Wired(root string) bool {
	return slices.ContainsFunc(lefthookFiles, func(f string) bool { return strings.Contains(detect.Read(root, f), remote) })
}

// Step is one change; nothing happens until Do.
type Step struct {
	Text string
	Do   func() error
}

type plan struct {
	root, backup string
	hooks        []string // the files in the hooks folder of git
	steps        []Step
	notes        []string
}

func (p *plan) add(text string, do func() error) { p.steps = append(p.steps, Step{text, do}) }

// remove deletes a file, keeping a copy unless the last commit has exactly the same.
func (p *plan) remove(file, why string) {
	p.add("remove "+p.short(file)+"  "+why, func() error { return stash(file, p.backup, p.committed(file)) })
}

func (p *plan) committed(file string) bool {
	if _, err := gitx.Run(p.root, "ls-files", "--error-unmatch", "--", file); err != nil {
		return false
	}
	_, err := gitx.Run(p.root, "diff", "--quiet", "HEAD", "--", file)
	return err == nil
}

func (p *plan) short(file string) string {
	if rel, err := filepath.Rel(p.root, file); err == nil && !strings.HasPrefix(rel, "..") {
		return rel
	}
	return file
}

func stash(file, backup string, committed bool) error {
	if committed {
		return os.Remove(file)
	}
	if err := os.MkdirAll(backup, 0o755); err != nil {
		return err
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	name := filepath.Join(backup, strings.TrimPrefix(filepath.Base(file), "."))
	to := name
	for n := 1; ; n++ { // the copy of an earlier run stays
		if old, err := os.ReadFile(to); err != nil || bytes.Equal(old, b) {
			break
		}
		to = fmt.Sprintf("%s.%d", name, n)
	}
	if err := os.WriteFile(to, b, 0o600); err != nil {
		return err
	}
	return os.Remove(file)
}

// Repo lists what takes flowkit out of a repo. The project's own lefthook jobs stay.
func Repo(root, version string) (steps []Step, notes []string, err error) {
	git, err := gitx.CommonDir(root)
	if err != nil {
		return nil, nil, err
	}
	p := &plan{root: root, backup: filepath.Join(git, "repokit", "flowkit")}
	cfg, err := config.Load(root, version)
	if err != nil {
		return nil, nil, err
	}
	p.hooks, _ = filepath.Glob(filepath.Join(git, "hooks", "*"))
	scripts := p.callers()
	if !locked(root) && !isDir(filepath.Join(git, "info", "lefthook-remotes")) && !slices.ContainsFunc(lefthookFiles, func(f string) bool {
		t := detect.Read(root, f)
		return strings.Contains(t, remote) || strings.Contains(t, "lefthook-base.yml")
	}) {
		return nil, p.notes, nil // lefthook alone is the project's own
	}
	if cfg == nil {
		proposed, source := Propose(root)
		if source == "" {
			p.notes = append(p.notes, "no commands found for "+config.File+": only secrets, .env files and signatures will be checked")
		} else {
			text, err := Render(version, proposed)
			if err != nil {
				return nil, nil, err
			}
			indented := "\n        " + strings.ReplaceAll(strings.TrimSpace(text), "\n", "\n        ")
			p.add("write "+config.File+"  from "+source+indented, func() error { return Write(root, text) })
			for _, c := range proposed.Checks {
				if strings.Contains(c.Cmd, "flowkit") {
					p.notes = append(p.notes, "check "+c.Name+" still calls flowkit")
				}
			}
		}
	} else if locked(root) && len(cfg.Only) == 0 {
		return nil, nil, errors.New("this workspace root is locked by lefthook and " + config.File + " has no `only`: add it first")
	}
	if doc := declared(root, &config.Config{}); doc != "" {
		p.notes = append(p.notes, "the preship config in "+doc+" still has commands, and "+config.File+" is the one that counts: take them out of there; keep the rest, such as merge_policy")
	}
	// lefthook reads more names than the two flowkit wrote
	lefthookStays := slices.ContainsFunc(otherConfigs, func(f string) bool { return detect.Exists(root, f) })
	rest := ""
	for _, f := range lefthookFiles {
		left, err := p.lefthook(filepath.Join(root, f))
		if err != nil {
			return nil, nil, err
		}
		rest += left
	}
	lefthookStays = lefthookStays || rest != ""
	if detect.Exists(root, ".floor-guard-allow") && cfg == nil {
		p.remove(filepath.Join(root, ".floor-guard-allow"), "now `allow` in "+config.File)
	}
	if locked(root) {
		p.allowed(rest)
	}
	p.tracked()
	p.baseline()
	p.gitFolder(git, lefthookStays)
	p.leaning(scripts)
	p.advice()
	return p.steps, p.notes, nil
}

// baseline removes the empty list of old findings flowkit wrote for gitleaks, unless a file that
// is not a doc names it. One with findings holds what a person decided about each.
func (p *plan) baseline() {
	const name = ".gitleaks-baseline.json"
	if !detect.Exists(p.root, name) {
		return
	}
	var findings []any
	if json.Unmarshal([]byte(detect.Read(p.root, name)), &findings) != nil || len(findings) > 0 {
		p.notes = append(p.notes, name+" stays: it is not an empty list, and somebody may have reviewed its findings. repokit does not read it, because it only looks at new commits")
		return
	}
	if users := p.users(name); len(users) > 0 {
		p.notes = append(p.notes, name+" is empty, but it stays: "+some(users)+" names it")
		return
	}
	p.remove(filepath.Join(p.root, name), "it was empty")
}

var (
	stubParts = regexp.MustCompile(`(?ms)^#[^\n]*$|^if \[ "\$LEFTHOOK(?:_VERBOSE)?".*?^fi$|^call_lefthook\(\)\s*\{.*?^\}$`)
	stubCall  = regexp.MustCompile(`^(?:exec )?(?:call_)?lefthook run \S+ "\$@"$`)
)

// stubs are the hooks that do nothing but call lefthook, and the ones that also do.
func stubs(dir string) (pure, mixed []string) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		file := filepath.Join(dir, e.Name())
		b, err := os.ReadFile(file)
		if err != nil || strings.Contains(e.Name(), ".") || !strings.Contains(string(b), "lefthook") {
			continue
		}
		if stubCall.MatchString(strings.TrimSpace(stubParts.ReplaceAllString(string(b), ""))) {
			pure = append(pure, file)
		} else {
			mixed = append(mixed, file)
		}
	}
	return pure, mixed
}

func (p *plan) gitFolder(git string, lefthookStays bool) {
	hooks := filepath.Join(git, "hooks")
	if remotes := filepath.Join(git, "info", "lefthook-remotes"); isDir(remotes) && !lefthookStays {
		p.add("remove "+p.short(remotes)+"  the copy of flowkit's scripts", func() error { return os.RemoveAll(remotes) })
	}
	if lefthookStays {
		p.notes = append(p.notes, "lefthook stays for the project's own jobs; repokit runs before it")
		return
	}
	pure, mixed := stubs(hooks)
	for _, s := range pure {
		p.remove(s, "it only called lefthook")
	}
	for _, s := range mixed {
		p.notes = append(p.notes, p.short(s)+" also runs commands of its own: take its lefthook line out by hand")
	}
	if sum := filepath.Join(git, "info", "lefthook.checksum"); detect.Exists(filepath.Dir(sum), filepath.Base(sum)) {
		p.remove(sum, "lefthook's own record")
	}
	if own, _ := gitx.Run(p.root, "config", "--local", "--get", "core.hooksPath"); own == hooks {
		p.add("unset core.hooksPath in this repo  flowkit had pinned it", func() error {
			_, err := gitx.Run(p.root, "config", "--local", "--unset", "core.hooksPath")
			return err
		})
	}
	exclude := filepath.Join(git, "info", "exclude")
	if b, err := os.ReadFile(exclude); err == nil && slices.Contains(strings.Split(string(b), "\n"), "lefthook.yml") {
		p.add("drop lefthook.yml from .git/info/exclude", func() error {
			lines := slices.DeleteFunc(strings.Split(string(b), "\n"), func(l string) bool { return l == "lefthook.yml" })
			return os.WriteFile(exclude, []byte(strings.Join(lines, "\n")), 0o644)
		})
	}
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// Machine lists what takes flowkit's global hooks out. It comes last: a repo still on
// flowkit loses its lefthook jobs when the wrappers go.
func Machine() (steps []Step, notes []string, err error) {
	dir := globalHooks()
	if dir == "" {
		return nil, nil, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, nil, err
	}
	p := &plan{root: dir, backup: filepath.Join(home, ".config", "repokit", "flowkit")}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, err
	}
	others := []string{}
	for _, e := range entries {
		file := filepath.Join(dir, e.Name())
		b, _ := os.ReadFile(file)
		switch {
		case strings.Contains(e.Name(), "."): // a backup, git never runs it
		case strings.Contains(string(b), wrapper):
			p.add("remove "+file+"  flowkit's wrapper", func() error { return stash(file, p.backup, false) })
		default:
			others = append(others, e.Name())
		}
	}
	if len(p.steps) == 0 {
		return nil, nil, nil
	}
	if len(others) > 0 {
		return p.steps, []string{"core.hooksPath stays: " + dir + " also has " + strings.Join(others, ", ")}, nil
	}
	p.add("unset core.hooksPath in your global git config  each repo's own hooks run again", func() error {
		_, err := gitx.Run("", "config", "--global", "--unset", "core.hooksPath")
		return err
	})
	return p.steps, nil, nil
}

// State is one line per repo for the overview.
func State(root string) string {
	has := detect.Exists(root, config.File)
	switch wired := Wired(root) || locked(root); {
	case has && wired:
		return "both"
	case has:
		return "repokit"
	case wired:
		return "flowkit"
	}
	return "none"
}
