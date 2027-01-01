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

	"github.com/dPeluChe/repokit/internal/gitx"
)

var (
	workflow = regexp.MustCompile(`^\.github/workflows/[^/]+\.ya?ml$`)
	pinned   = regexp.MustCompile(`@[0-9a-f]{40,64}$`)
	owner    = regexp.MustCompile(`[/:]([\w.-]+)/[\w.-]+/?$`)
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

// flows are the workflows in files, as they are and as they were at the fork. gone are the ones of a
// file that is no longer there: what they had may be in one with a new name.
func flows(root, fork string, files []string) (names []string, now, was map[string]flow, gone []flow, err error) {
	names, before, err := atFork(root, fork, files, workflow.MatchString)
	now, was = map[string]flow{}, map[string]flow{}
	read := func(text string) (w flow) {
		if yaml.Unmarshal([]byte(text), &w) != nil { // GitHub says it better
			return flow{}
		}
		return w
	}
	for _, f := range names {
		b, missing := os.ReadFile(filepath.Join(root, f))
		now[f], was[f] = read(string(b)), read(before[f])
		if missing != nil {
			gone = append(gone, was[f])
		}
	}
	return names, now, was, gone, err
}

// Endless lists the CI jobs that are new since fork and have no time limit. One that calls another
// workflow cannot have a limit of its own.
func Endless(root, fork string, files []string) (out []string, err error) {
	names, now, was, gone, err := flows(root, fork, files)
	for _, f := range names {
		for _, name := range slices.Sorted(maps.Keys(now[f].Jobs)) {
			if j := now[f].Jobs[name]; j.Uses.IsZero() && j.Timeout.IsZero() && !had(name, append(gone, was[f])) {
				out = append(out, f+"  "+name)
			}
		}
	}
	return out, err
}

func had(name string, before []flow) bool {
	return slices.ContainsFunc(before, func(w flow) bool { _, ok := w.Jobs[name]; return ok })
}

// Exposed lists what a change since fork lets into CI: the code of somebody else by a name they can
// move, a job with whatever the token can do, and the code of a pull request on a machine of the owner.
func Exposed(root, fork string, files []string) (out []string, err error) {
	names, now, was, gone, err := flows(root, fork, files)
	if len(names) == 0 || err != nil {
		return nil, err
	}
	url, _ := gitx.Run(root, "remote", "get-url", "origin") // with none, nobody is the owner
	us := ""
	if m := owner.FindStringSubmatch(strings.TrimSuffix(url, ".git")); m != nil {
		us = m[1]
	}
	for _, f := range names {
		before, old := append(gone, was[f]), map[string]bool{}
		for _, b := range before {
			for ref := range b.borrowed(us) {
				old[ref] = true
			}
		}
		w := now[f]
		refs := w.borrowed(us)
		for _, ref := range slices.SortedFunc(maps.Keys(refs), func(a, b string) int { return refs[a] - refs[b] }) {
			if !old[ref] {
				out = append(out, fmt.Sprintf("%s:%d  %s  whoever controls that name can change what runs: use its commit, `@<sha> # v1`", f, refs[ref], ref))
			}
		}
		var open []string
		for _, name := range slices.Sorted(maps.Keys(w.Jobs)) {
			j := w.Jobs[name]
			if had(name, before) {
				continue
			}
			if w.Permissions.IsZero() && j.Permissions.IsZero() {
				open = append(open, name)
			}
			if w.lends(j) && !slices.ContainsFunc(before, flow.lent) { // one that did already decided it
				out = append(out, fmt.Sprintf("%s:%d  %s  runs the code of a pull request on your own machine: in a public repo, anybody's", f, j.RunsOn.Line, name))
			}
		}
		if len(open) > 0 {
			out = append(out, fmt.Sprintf("%s:1  %s  with no `permissions:`, the token can do what the repo's default says: start with `contents: read`", f, strings.Join(open, ", ")))
		}
	}
	return out, nil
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
	return words(w.On, "pull_request", "pull_request_target") && words(j.RunsOn, "self-hosted")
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
