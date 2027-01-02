// Package skills checks the agent skills of this machine: that every agent can load them, and
// that the clones they are linked from have the latest version.
package skills

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/dPeluChe/repokit/internal/gitx"
)

// Where each agent looks. All but Claude Code also read the shared folder.
var agents = []struct{ name, dir string }{
	{"shared", ".agents/skills"},
	{"Claude Code", ".claude/skills"},
	{"Codex", ".codex/skills"},
	{"opencode", ".config/opencode/skills"},
	{"Cursor", ".cursor/skills"},
	{"Gemini", ".gemini/skills"},
}

type Skill struct {
	Name, Path string // Path is where the agent finds it
	Real       string // Real is the folder behind the links
}

type Folder struct {
	Agent, Dir string
	real       string
	Skills     []Skill
}

type Report struct {
	Folders []Folder
	Broken  []string // an agent cannot load it
	renamed []string // the folder and the skill have different names
	Notes   []string
	Clones  []*Clone
	Copies  int // skills no clone holds: nothing here says whether they are current
	Lock    int // the copies `npx skills` put there and can update
}

// Read looks at the folders of every agent and changes nothing. It uses no network: Clone.State asks each remote.
func Read(home string) (*Report, error) {
	r := &Report{}
	seen := map[string]bool{} // an agent's whole folder can be a link to the shared one
	versions := map[string][]string{}
	clones, repos := map[string]*Clone{}, tracked{}
	locked := lock(home)
	for _, a := range agents {
		dir := filepath.Join(home, a.dir)
		real, err := filepath.EvalSymlinks(dir)
		if errors.Is(err, fs.ErrNotExist) {
			if _, err := os.Lstat(dir); err == nil {
				r.Broken = append(r.Broken, dir+"  is a link to a folder that is gone")
			}
			continue
		}
		if err != nil {
			return nil, err
		}
		f := Folder{Agent: a.name, Dir: dir, real: real}
		entries, err := os.ReadDir(real)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if s, problem := look(dir, real, e.Name()); s != nil {
				f.Skills = append(f.Skills, *s)
				if seen[real] {
					continue
				}
				r.judge(*s)
				if !slices.Contains(versions[s.Name], s.Real) {
					versions[s.Name] = append(versions[s.Name], s.Real)
					if c := cloneOf(clones, repos, home, s.Real); c != nil {
						c.Skills = append(c.Skills, *s)
					} else if r.Copies++; locked[s.Name] {
						r.Lock++
					}
				}
			} else if problem != "" && !seen[real] {
				r.Broken = append(r.Broken, problem)
			}
		}
		seen[real] = true
		r.Folders = append(r.Folders, f)
	}
	if len(r.renamed) > 0 {
		r.Notes = append(r.Notes, "some agents want the folder and the `name` in SKILL.md to be the same: "+strings.Join(r.renamed, ", "))
	}
	for _, name := range slices.Sorted(maps.Keys(versions)) {
		if len(versions[name]) > 1 {
			r.Notes = append(r.Notes, fmt.Sprintf("%s is installed more than once, and agents can load different ones: %s", name, strings.Join(versions[name], ", ")))
		}
	}
	for _, root := range slices.Sorted(maps.Keys(clones)) {
		r.Clones = append(r.Clones, clones[root])
		r.missing(clones[root])
	}
	return r, nil
}

// Find says whether some agent has the skill, and the clone it is linked from: nil for a copy.
func (r *Report) Find(name string) (from *Clone, ok bool) {
	named := func(s Skill) bool { return s.Name == name }
	for _, c := range r.Clones {
		if slices.ContainsFunc(c.Skills, named) {
			return c, true
		}
	}
	return nil, slices.ContainsFunc(r.Folders, func(f Folder) bool { return slices.ContainsFunc(f.Skills, named) })
}

// look returns nil for what is not a skill; problem is set when it should have been one.
func look(dir, realDir, name string) (s *Skill, problem string) {
	p := filepath.Join(dir, name)
	if strings.HasPrefix(name, ".") {
		return nil, ""
	}
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		to, _ := os.Readlink(p)
		return nil, fmt.Sprintf("%s  the link is broken: %s is gone", p, to)
	}
	if info, err := os.Stat(real); err != nil || !info.IsDir() {
		return nil, ""
	}
	if _, err := os.Stat(filepath.Join(real, "SKILL.md")); err == nil {
		return &Skill{Name: name, Path: p, Real: real}, ""
	}
	if real == filepath.Join(realDir, name) {
		return nil, "" // an agent or an app keeps its own things here
	}
	return nil, p + "  is linked but has no SKILL.md: no agent loads it"
}

// readSome stops at 1 MB: the file can be a link to anything, also to one that never ends.
func readSome(file string) ([]byte, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return io.ReadAll(io.LimitReader(f, 1<<20))
}

const maxDescription = 1024 // the limit of agentskills.io

func (r *Report) judge(s Skill) {
	b, err := readSome(filepath.Join(s.Real, "SKILL.md"))
	if err != nil {
		r.Broken = append(r.Broken, err.Error())
		return
	}
	var head struct{ Name, Description string }
	text := strings.ReplaceAll(string(b), "\r\n", "\n")
	top, _, closed := strings.Cut(strings.TrimPrefix(text, "---\n"), "\n---")
	switch err := yaml.Unmarshal([]byte(top), &head); {
	case !strings.HasPrefix(text, "---\n") || !closed:
		r.Broken = append(r.Broken, s.Path+"  SKILL.md does not start with a --- block that has name and description")
	case err != nil:
		r.Broken = append(r.Broken, fmt.Sprintf("%s  the top of SKILL.md is not valid YAML, and some agents skip it: %s", s.Path, strings.Join(strings.Fields(err.Error()), " ")))
	case strings.TrimSpace(head.Description) == "":
		r.Broken = append(r.Broken, s.Path+"  has no description: agents do not know when to use it")
	case head.Name != "" && head.Name != s.Name:
		r.renamed = append(r.renamed, s.Name+" is "+head.Name)
	case len([]rune(head.Description)) > maxDescription:
		r.Notes = append(r.Notes, fmt.Sprintf("%s has a description of %d characters: some agents take %d", s.Path, len([]rune(head.Description)), maxDescription))
	}
}

// missing compares each folder with the clone it links to: a skill that arrived later has no
// link. Taking only some can be on purpose, so it is a note.
func (r *Report) missing(c *Clone) {
	for _, f := range r.Folders {
		whole := slices.ContainsFunc(r.Folders, func(o Folder) bool { return o.Dir != f.Dir && o.real == f.real && o.Dir == o.real })
		if whole || !c.in(f) {
			continue
		}
		here := map[string]bool{}
		for _, s := range f.Skills {
			here[s.Name] = true
		}
		out := slices.DeleteFunc(c.names(), func(n string) bool { return here[n] })
		if len(out) > 0 {
			r.Notes = append(r.Notes, fmt.Sprintf("%s does not have %s, from %s: `ln -s %s/<name> %s/`", f.Agent, strings.Join(out, ", "), c.Name, c.home(), f.Dir))
		}
	}
}

// lock is what `npx skills` wrote down about the ones it copied.
func lock(home string) map[string]bool {
	b, _ := os.ReadFile(filepath.Join(home, ".agents", ".skill-lock.json"))
	var l struct{ Skills map[string]any }
	_ = json.Unmarshal(b, &l) // without it they are copies like any other
	names := map[string]bool{}
	for n := range l.Skills {
		names[n] = true
	}
	return names
}

// tracked remembers, per folder, its repo and the SKILL.md files in it that git knows.
type tracked map[string]struct {
	root  string
	files []string
}

// cloneOf returns nil for a folder that no repo tracks.
func cloneOf(clones map[string]*Clone, seen tracked, home, real string) *Clone {
	dir := filepath.Dir(real)
	if _, err := os.Stat(filepath.Join(real, ".git")); err == nil {
		dir = real
	}
	t, known := seen[dir]
	if !known {
		if root, err := gitx.Root(dir); err == nil {
			t.root = root
			t.files, _ = gitx.Files(root, "ls-files", "-z", "--", filepath.Join(dir, "*SKILL.md"))
		}
		seen[dir] = t
	}
	root := t.root
	if root == "" || strings.HasPrefix(home+"/", root+"/") { // dotfiles are not a clone of skills
		return nil
	}
	file, err := filepath.Rel(root, filepath.Join(real, "SKILL.md"))
	if err != nil || !slices.Contains(t.files, filepath.ToSlash(file)) {
		return nil
	}
	if clones[root] == nil {
		clones[root] = &Clone{Root: root, Name: gitx.RemoteName(root)}
	}
	return clones[root]
}
