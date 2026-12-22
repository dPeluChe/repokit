package migrate

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/detect"
	"github.com/dPeluChe/repokit/internal/gitx"
)

const remote = "dPeluChe/skills"

var lefthookFiles = []string{"lefthook.yml", "lefthook-local.yml"}

// Wired says whether a repo still gets its hooks from flowkit.
func Wired(root string) bool {
	return slices.ContainsFunc(lefthookFiles, func(f string) bool { return strings.Contains(read(root, f), remote) })
}

// Step is one change; nothing happens until Do.
type Step struct {
	Text string
	Do   func() error
}

type plan struct {
	root, backup string
	steps        []Step
	notes        []string
}

func (p *plan) add(text string, do func() error) { p.steps = append(p.steps, Step{text, do}) }

// remove deletes a file, keeping a copy when git has none.
func (p *plan) remove(file, why string) {
	p.add("remove "+p.short(file)+"  "+why, func() error { return stash(file, p.backup, p.tracked(file)) })
}

func (p *plan) tracked(file string) bool {
	_, err := gitx.Run(p.root, "ls-files", "--error-unmatch", "--", file)
	return err == nil
}

func (p *plan) short(file string) string {
	if rel, err := filepath.Rel(p.root, file); err == nil && !strings.HasPrefix(rel, "..") {
		return rel
	}
	return file
}

func stash(file, backup string, tracked bool) error {
	if tracked {
		return os.Remove(file)
	}
	if err := os.MkdirAll(backup, 0o755); err != nil {
		return err
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(backup, strings.TrimPrefix(filepath.Base(file), ".")), b, 0o600); err != nil {
		return err
	}
	return os.Remove(file)
}

// Repo lists what takes flowkit out of a repo. The project's own lefthook jobs stay.
func Repo(root, version string) (steps []Step, notes []string, err error) {
	git, err := gitx.Run(root, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return nil, nil, err
	}
	p := &plan{root: root, backup: filepath.Join(git, "repokit", "flowkit")}
	cfg, err := config.Load(root, version)
	if err != nil {
		return nil, nil, err
	}
	locked := strings.Contains(read(root, "lefthook.yml"), "lock-root")
	if !locked && !slices.ContainsFunc(lefthookFiles, func(f string) bool {
		t := read(root, f)
		return strings.Contains(t, remote) || strings.Contains(t, "lefthook-base.yml")
	}) && !hasStub(filepath.Join(git, "hooks")) {
		return nil, nil, nil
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
	} else if locked && len(cfg.Only) == 0 {
		return nil, nil, errors.New("this workspace root is locked by lefthook and " + config.File + " has no `only`: add it first")
	}
	lefthookStays := false
	for _, f := range lefthookFiles {
		stays, err := p.lefthook(filepath.Join(root, f))
		if err != nil {
			return nil, nil, err
		}
		lefthookStays = lefthookStays || stays
	}
	if detect.Exists(root, ".floor-guard-allow") && cfg == nil {
		p.remove(filepath.Join(root, ".floor-guard-allow"), "now `allow` in "+config.File)
	}
	p.gitFolder(git, lefthookStays)
	return p.steps, p.notes, nil
}

// lefthook takes flowkit's part out of one file and says whether the project uses the rest.
func (p *plan) lefthook(file string) (stays bool, err error) {
	b, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return false, fmt.Errorf("%s: %w", p.short(file), err)
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return false, nil
	}
	top := doc.Content[0]
	changed := false
	for i := 0; i+1 < len(top.Content); {
		key, value := top.Content[i].Value, top.Content[i+1]
		before := len(value.Content)
		switch key {
		case "remotes":
			value.Content = slices.DeleteFunc(value.Content, func(n *yaml.Node) bool { return strings.Contains(field(n, "git_url"), remote) })
		case "extends":
			value.Content = slices.DeleteFunc(value.Content, func(n *yaml.Node) bool { return strings.Contains(n.Value, "lefthook-base.yml") })
		default:
			for j := 0; j+1 < len(value.Content); j += 2 {
				if jobs := value.Content[j+1]; value.Content[j].Value == "jobs" {
					n := len(jobs.Content)
					jobs.Content = slices.DeleteFunc(jobs.Content, func(n *yaml.Node) bool { return field(n, "name") == "lock-root" })
					changed = changed || len(jobs.Content) != n
					if len(jobs.Content) == 0 {
						value.Content = nil
					}
				}
			}
		}
		if len(value.Content) != before {
			changed = true
		}
		if value.Kind != yaml.ScalarNode && len(value.Content) == 0 {
			top.Content = slices.Delete(top.Content, i, i+2)
			continue
		}
		i += 2
	}
	own := false
	for i := 0; i < len(top.Content); i += 2 {
		own = own || !slices.Contains([]string{"output", "min_version", "colors", "no_tty", "skip_output"}, top.Content[i].Value)
	}
	switch {
	case !changed:
		return own, nil
	case !own:
		p.remove(file, "it only wired flowkit")
		return false, nil
	}
	p.add("edit "+p.short(file)+"  drop flowkit, keep the project's own jobs", func() error {
		var out strings.Builder
		enc := yaml.NewEncoder(&out)
		enc.SetIndent(2)
		if err := enc.Encode(&doc); err != nil {
			return err
		}
		return os.WriteFile(file, []byte(out.String()), 0o644)
	})
	return true, nil
}

func field(n *yaml.Node, key string) string {
	for i := 0; i+1 < len(n.Content) && n.Kind == yaml.MappingNode; i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1].Value
		}
	}
	return ""
}

var stub = regexp.MustCompile(`(?i)lefthook`)

func stubs(dir string) (out []string) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if b, err := os.ReadFile(filepath.Join(dir, e.Name())); err == nil && !strings.HasSuffix(e.Name(), ".sample") && stub.Match(b) {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out
}

func hasStub(dir string) bool { return len(stubs(dir)) > 0 }

func (p *plan) gitFolder(git string, lefthookStays bool) {
	hooks := filepath.Join(git, "hooks")
	if remotes := filepath.Join(git, "info", "lefthook-remotes"); isDir(remotes) && !lefthookStays {
		p.add("remove "+p.short(remotes)+"  the copy of flowkit's scripts", func() error { return os.RemoveAll(remotes) })
	}
	if lefthookStays {
		p.notes = append(p.notes, "lefthook stays for the project's own jobs; repokit runs before it")
		return
	}
	for _, s := range stubs(hooks) {
		p.remove(s, "it only called lefthook")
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
	dir, _ := gitx.Run("", "config", "--global", "--type=path", "--get", "core.hooksPath")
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
		case strings.Contains(string(b), "Chain wrapper (flowkit)"):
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
	switch wired := Wired(root) || strings.Contains(read(root, "lefthook.yml"), "lock-root"); {
	case has && wired:
		return "both"
	case has:
		return "repokit"
	case wired:
		return "flowkit"
	}
	return "none"
}

// Repos finds the git repos below dir, workspaces included.
func Repos(dir string) (out []string) {
	skip := []string{"node_modules", "vendor", "target", "dist", "build", ".git"}
	var walk func(string, int)
	walk = func(d string, depth int) {
		if detect.Exists(d, ".git") {
			out = append(out, d)
		}
		entries, _ := os.ReadDir(d)
		for _, e := range entries {
			if depth > 0 && e.IsDir() && !slices.Contains(skip, e.Name()) {
				walk(filepath.Join(d, e.Name()), depth-1)
			}
		}
	}
	walk(dir, 3)
	return out
}
