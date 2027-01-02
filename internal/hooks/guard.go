package hooks

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/gitx"
	"github.com/dPeluChe/repokit/internal/secrets"
)

// guardStaged looks at what the next commit adds. In a merge, that is what neither side
// had: somebody else's file is not this person's to fix.
func (h Hook) guardStaged(cfg *config.Config, files []string) error {
	if len(files) == 0 {
		return nil
	}
	in := scope{scans: []secrets.Diff{{Args: []string{"diff", "--cached"}}},
		env:    "Unstage it with `git restore --staged <file>`. A template can be named .env.example",
		secret: "Move the value to an environment variable and stage the file again."}
	if theirs := gitx.MergeHeads(h.Root); len(theirs) > 0 {
		var err error
		if files, in.scans, err = h.own(append([]string{"HEAD"}, theirs...), "--cached"); err != nil {
			return err
		}
	}
	return h.guard(cfg, files, in)
}

// own is what a merge has and none of its parents had. after is the other side of the diff.
func (h Hook) own(parents []string, after string) (files []string, scans []secrets.Diff, err error) {
	for i, p := range parents {
		args := []string{"diff", p, after}
		if after == "--cached" {
			args = []string{"diff", after, p}
		}
		changed, err := gitx.Files(h.Root, append(args, "--no-renames", "--name-only", "--diff-filter=ACMRT", "-z")...)
		if err != nil {
			return nil, nil, err
		}
		if i == 0 {
			files = changed
		} else {
			files = slices.DeleteFunc(files, func(f string) bool { return !slices.Contains(changed, f) })
		}
		scans = append(scans, secrets.Diff{Args: args})
	}
	return files, scans, nil
}

// guardCommits returns every file the commits touch, deleted ones and both sides of a merge
// too: there is nothing to guard in them, but they can break the build.
func (h Hook) guardCommits(cfg *config.Config, commits gitx.Commits, left func([]string) ([]string, error)) ([]string, error) {
	plain, err := gitx.NoAttributes(h.Root)
	if err != nil {
		return nil, err
	}
	list := func(args ...string) ([]string, error) {
		args = append(append([]string{plain, "log", "--no-renames", "--name-only", "--format=", "-z"}, args...), commits.Args...)
		files, err := gitx.FilesWith(h.Root, commits.Stdin, append(args, "--")...)
		return unique(files), err
	}
	all, err := list("-m")
	if err != nil {
		return nil, err
	}
	if len(all) == 0 { // a commit with no files still has a message
		last, err := gitx.RunWith(h.Root, nil, commits.Stdin, slices.Concat([]string{"log", "-1", "--format=%H"}, commits.Args, []string{"--"})...)
		if err != nil || last == "" {
			return nil, err
		}
	}
	added, err := list("--remerge-diff", "--diff-filter=ACMRT")
	if err != nil {
		return nil, err
	}
	in := scope{scans: []secrets.Diff{secrets.Commits(commits)},
		env:    "It is in a commit not pushed yet: take it out of that commit, and change the keys if they were real.",
		secret: "It is in a commit not pushed yet: change the key, then take it out of that commit.", left: left}
	if err := h.guard(cfg, added, in); err != nil {
		return all, err
	}
	// --remerge-diff shows nothing for a merge of three or more
	wide, err := gitx.RunWith(h.Root, nil, commits.Stdin, slices.Concat([]string{"log", "--min-parents=3", "--format=%H %P"}, commits.Args, []string{"--"})...)
	if err != nil {
		return nil, err
	}
	for l := range strings.Lines(wide) {
		shas := strings.Fields(l)
		files, scans, err := h.own(shas[1:], shas[0])
		if err != nil {
			return nil, err
		}
		in.scans = scans
		if err := h.guard(cfg, files, in); err != nil {
			return all, err
		}
	}
	return all, nil
}

func unique(files []string) []string {
	slices.Sort(files)
	return slices.Compact(files)
}

var (
	envFile     = regexp.MustCompile(`(?i)(^|/)\.env(\.[^/]+)?$`) // macOS takes .ENV for the same file
	envTemplate = regexp.MustCompile(`(?i)\.env(\.[^/]+)*\.(example|ejemplo|sample|template|dist)$`)
)

// IsEnv is true for a real .env file, false for a template.
func IsEnv(file string) bool { return envFile.MatchString(file) && !envTemplate.MatchString(file) }

// scope is where guard looks and how to fix what it finds there.
type scope struct {
	scans       []secrets.Diff // a finding counts when all of them have it
	env, secret string
	left        func([]string) ([]string, error) // the files that are still there after the last commit
}

// scan returns the findings that are in every diff of the scope. The line is the one in the
// new file, so the same finding has the same place in each.
func (h Hook) scan(diffs []secrets.Diff) ([]secrets.Finding, error) {
	var found []secrets.Finding
	for i, d := range diffs {
		if i == 0 {
			d.Unread = func(file, why string) {
				h.note("secrets", file+" "+why+": nobody looked for secrets in all of it. Check it yourself", nil)
			}
		}
		now, err := secrets.Scan(h.Root, d)
		if err != nil {
			return nil, fmt.Errorf("the secret scan did not finish: %w", err)
		}
		if i > 0 {
			now = slices.DeleteFunc(now, func(f secrets.Finding) bool {
				return !slices.ContainsFunc(found, func(g secrets.Finding) bool { return f.Place() == g.Place() })
			})
		}
		if found = now; len(found) == 0 {
			return nil, nil
		}
	}
	return found, nil
}

// guard holds the rules that block.
func (h Hook) guard(cfg *config.Config, files []string, in scope) error {
	var envs, outside []string
	for _, f := range files {
		if IsEnv(f) {
			envs = append(envs, f)
		}
		if !cfg.Takes(f) {
			outside = append(outside, f)
		}
	}
	blocked := false
	if len(outside) > 0 && in.left != nil {
		var err error
		if outside, err = in.left(outside); err != nil { // an earlier commit could touch one that the list still had
			return err
		}
	}
	if len(outside) > 0 {
		blocked = true
		h.block("only", "this repo takes only the files listed under `only` in "+config.File, outside)
		fmt.Fprintln(h.Out, "It is probably the root of a workspace: commit inside the project's own repo.")
	}
	if len(envs) > 0 && cfg.Enabled("env-files") {
		blocked = true
		h.block("env-files", ".env files never go into a commit", envs)
		fmt.Fprintln(h.Out, in.env)
	}
	found, err := h.scan(in.scans)
	if err != nil {
		return err
	}
	if len(found) > 0 {
		blocked = true
		var lines []string
		for _, f := range found {
			lines = append(lines, f.String())
		}
		h.block("secrets", "possible secrets", lines)
		fmt.Fprintln(h.Out, in.secret)
		fmt.Fprintf(h.Out, "Only if a person says that it is not a secret, add this line to .gitleaksignore: %s\n", found[0].Fingerprint)
	}
	if blocked {
		return ErrBlocked
	}
	return nil
}
