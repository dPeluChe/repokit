package rules

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

var (
	workflow = regexp.MustCompile(`^\.github/workflows/[^/]+\.ya?ml$`)
	pinned   = regexp.MustCompile(`@[0-9a-f]{40,64}$`)
)

type job struct {
	Uses        yaml.Node `yaml:"uses"`
	RunsOn      yaml.Node `yaml:"runs-on"`
	Timeout     yaml.Node `yaml:"timeout-minutes"`
	Permissions yaml.Node `yaml:"permissions"`
	Steps       []struct {
		Uses yaml.Node `yaml:"uses"`
	} `yaml:"steps"`
}

type flow struct {
	On          yaml.Node      `yaml:"on"`
	Permissions yaml.Node      `yaml:"permissions"`
	Jobs        map[string]job `yaml:"jobs"`
}

// Flows are workflows as they are and as they were at the fork.
type Flows struct {
	files    []string
	now, was map[string]flow
	gone     []flow // of a file that is no longer there: what it had may be in one with a new name
}

// Workflows reads the ones in files.
func Workflows(root, fork string, files []string) (Flows, error) {
	names, before, err := atFork(root, fork, files, workflow.MatchString)
	fs := Flows{files: names, now: map[string]flow{}, was: map[string]flow{}}
	read := func(text string) (w flow) {
		if yaml.Unmarshal([]byte(text), &w) != nil { // GitHub says it better
			return flow{}
		}
		return w
	}
	for _, f := range names {
		b, missing := os.ReadFile(filepath.Join(root, f))
		fs.now[f], fs.was[f] = read(string(b)), read(before[f])
		if missing != nil {
			fs.gone = append(fs.gone, fs.was[f])
		}
	}
	return fs, err
}

// before is what the workflow f could have taken its jobs from.
func (fs Flows) before(f string) []flow { return append(slices.Clone(fs.gone), fs.was[f]) }

// Endless lists the CI jobs that are new since fork and have no time limit. One that calls another
// workflow cannot have a limit of its own.
func (fs Flows) Endless() (out []string) {
	for _, f := range fs.files {
		for _, name := range slices.Sorted(maps.Keys(fs.now[f].Jobs)) {
			if j := fs.now[f].Jobs[name]; j.Uses.IsZero() && j.Timeout.IsZero() && !had(name, fs.before(f)) {
				out = append(out, f+"  "+name)
			}
		}
	}
	return out
}

func had(name string, before []flow) bool {
	return slices.ContainsFunc(before, func(w flow) bool { _, ok := w.Jobs[name]; return ok })
}

// open is a job whose token can do whatever the repo's default says. One that lost its limit is as open as a new one.
func (w flow) open(name string) bool {
	j, ok := w.Jobs[name]
	return ok && w.Permissions.IsZero() && j.Permissions.IsZero()
}

// Exposed lists what a change since fork lets into CI: the code of somebody else by a name they can
// move, a job with whatever the token can do, and the code of a pull request on a machine of the owner.
// us is the owner of this repo, who is no third party. seen says "public", "private" or "" when nobody knows.
func (fs Flows) Exposed(us string, seen func() string) (out []string) {
	for _, f := range fs.files {
		before, old := fs.before(f), map[string]bool{}
		for _, b := range before {
			for ref := range b.borrowed(us) {
				old[ref] = true
			}
		}
		w := fs.now[f]
		refs := w.borrowed(us)
		for _, ref := range slices.SortedFunc(maps.Keys(refs), func(a, b string) int { return refs[a] - refs[b] }) {
			if !old[ref] {
				out = append(out, fmt.Sprintf("%s:%d  %s  whoever controls that name can change what runs: use its commit, `@<sha> # v1`", f, refs[ref], ref))
			}
		}
		var open []string
		for _, name := range slices.Sorted(maps.Keys(w.Jobs)) {
			j := w.Jobs[name]
			if w.open(name) && !slices.ContainsFunc(before, func(b flow) bool { return b.open(name) }) {
				open = append(open, name)
			}
			if w.lends(j) && !slices.ContainsFunc(before, flow.lent) { // one that did already decided it
				who := map[string]string{"public": "this repo is public, so anybody's", "": "anybody's if this repo is public, which could not be checked"}[seen()]
				if who != "" {
					out = append(out, fmt.Sprintf("%s:%d  %s  runs the code of a pull request on your own machine: %s", f, j.RunsOn.Line, name, who))
				}
			}
		}
		if len(open) > 0 {
			out = append(out, fmt.Sprintf("%s:1  %s  with no `permissions:`, the token can do what the repo's default says: start with `contents: read`", f, strings.Join(open, ", ")))
		}
	}
	return out
}

// Strange lists the jobs that a change puts on a runner outside of these labels.
func (fs Flows) Strange(runners []string) (out []string) {
	if len(runners) == 0 {
		return nil
	}
	ours := func(l string) bool {
		return strings.Contains(l, "${{") || anyCase(runners, l)
	}
	for _, f := range fs.files {
		for _, name := range slices.Sorted(maps.Keys(fs.now[f].Jobs)) {
			j := fs.now[f].Jobs[name]
			on := labels(&j.RunsOn)
			was := slices.ContainsFunc(fs.before(f), func(w flow) bool {
				b := w.Jobs[name]
				return slices.Equal(labels(&b.RunsOn), on)
			})
			if len(on) > 0 && !was && !slices.ContainsFunc(on, ours) { // a runner has all the labels of the list: one is enough
				out = append(out, fmt.Sprintf("%s:%d  %s  runs on %s, which is not in `ci.runners`", f, j.RunsOn.Line, name, strings.Join(on, ", ")))
			}
		}
	}
	return out
}

// labels are the values of a runs-on: a word, a list, or a map with group and labels.
func labels(n *yaml.Node) (out []string) {
	seen := map[*yaml.Node]bool{} // an alias can hold itself
	var visit func(*yaml.Node)
	visit = func(n *yaml.Node) {
		if seen[n] {
			return
		}
		seen[n] = true
		switch n.Kind {
		case yaml.AliasNode:
			visit(n.Alias)
		case yaml.ScalarNode:
			out = append(out, n.Value)
		case yaml.SequenceNode:
			for _, c := range n.Content {
				visit(c)
			}
		case yaml.MappingNode:
			for i := 1; i < len(n.Content); i += 2 {
				visit(n.Content[i])
			}
		}
	}
	visit(n)
	return out
}

// borrowed are the actions of a third party that are not fixed to a commit, and the line of each.
// GitHub's own run with the same trust as the runner.
func (w flow) borrowed(us string) map[string]int {
	out := map[string]int{}
	add := func(n yaml.Node) {
		from, _, repo := strings.Cut(n.Value, "/")
		if !repo || !strings.Contains(n.Value, "@") || strings.Contains(from, ":") || pinned.MatchString(n.Value) ||
			slices.Contains([]string{".", "actions", "github", strings.ToLower(us)}, strings.ToLower(from)) {
			return
		}
		if at, twice := out[n.Value]; !twice || n.Line < at {
			out[n.Value] = n.Line
		}
	}
	for _, j := range w.Jobs {
		add(j.Uses)
		for _, s := range j.Steps {
			add(s.Uses)
		}
	}
	return out
}

// lends is a job that runs a pull request on a machine of the owner.
func (w flow) lends(j job) bool {
	return words(w.On, "pull_request", "pull_request_target") && slices.Contains(labels(&j.RunsOn), "self-hosted")
}

func (w flow) lent() bool {
	return slices.ContainsFunc(slices.Collect(maps.Values(w.Jobs)), w.lends)
}

// words looks in a YAML value written as a word, a list or a map.
func words(n yaml.Node, any ...string) bool {
	return slices.Contains(any, n.Value) || slices.ContainsFunc(n.Content, func(c *yaml.Node) bool {
		return slices.Contains(any, c.Value) || c.Kind == yaml.SequenceNode && words(*c, any...)
	})
}
