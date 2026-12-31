package gitx

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
)

// Push is one ref being pushed, as git gives it to pre-push.
type Push struct{ LocalRef, LocalSHA, RemoteSHA string }

// ParsePushes reads pre-push's stdin; deleted refs are left out.
func ParsePushes(stdin string) []Push {
	var ps []Push
	for _, line := range strings.Split(stdin, "\n") {
		f := strings.Fields(line)
		if len(f) == 4 && !isZero(f[1]) {
			ps = append(ps, Push{f[0], f[1], f[3]})
		}
	}
	return ps
}

func isZero(sha string) bool { return strings.Trim(sha, "0") == "" }

// Commits selects commits for git log: Stdin holds the lists too long for a command line.
type Commits struct {
	Args  []string
	Stdin string
}

// ToPush selects the commits that the repo at url does not have, by what it says. The branches that
// this clone keeps of its remotes only tell when to ask: after `git remote set-url` they are still the
// ones of the other repo, and a private repo can be pushed to a public one.
func ToPush(root, url string, pushes []Push) Commits {
	var tips, theirs []string
	ask := false
	for _, p := range pushes {
		tips = append(tips, p.LocalSHA)
		if isZero(p.RemoteSHA) {
			ask = true // a new branch: git says nothing of the others
		} else {
			theirs = append(theirs, p.RemoteSHA)
		}
	}
	fresh := func() (c Commits, unknown bool) {
		known := Resolve(root, theirs)
		revs := slices.Clone(tips)
		for _, sha := range known {
			revs = append(revs, "^"+sha)
		}
		return Commits{Args: []string{"--stdin"}, Stdin: strings.Join(revs, "\n") + "\n"}, len(known) < len(theirs)
	}
	c, _ := fresh()
	if !ask && !fetched(root, c) {
		return c
	}
	theirs = slices.AppendSeq(theirs, maps.Values(Heads(root, url)))
	c, unknown := fresh()
	if unknown && fetched(root, c) { // its main branch moved on: only with it can this clone tell what is there
		if _, err := Remote(root, os.Environ(), "fetch", "--quiet", "--no-tags", "--no-write-fetch-head", "--no-auto-maintenance", "--no-recurse-submodules", "--", url, "HEAD"); err == nil {
			c, _ = fresh()
		}
	}
	return c
}

// fetched says whether some of these commits are in the copy of a remote's branches, of any remote.
func fetched(root string, c Commits) bool {
	count := func(args ...string) string {
		out, _ := RunWith(root, nil, c.Stdin, append([]string{"rev-list", "--count"}, append(c.Args, args...)...)...)
		return out
	}
	return count() != count("--not", "--remotes")
}

// Remote runs a git command that uses the network: it never asks for a password and never hangs.
func Remote(root string, env []string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir, cmd.Env, cmd.WaitDelay = root, append(env, "GIT_TERMINAL_PROMPT=0"), time.Second
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		if msg, _, _ := strings.Cut(strings.TrimSpace(errb.String()), "\n"); msg != "" && ctx.Err() == nil {
			return "", errors.New(msg)
		}
		return "", err
	}
	return out.String(), nil
}

// Heads asks the remote for its branches. With no answer every commit is judged.
func Heads(root, url string) map[string]string {
	if url == "" {
		return nil
	}
	out, err := Remote(root, os.Environ(), "ls-remote", "--heads", "--", url)
	if err != nil {
		return nil
	}
	at := map[string]string{}
	for l := range strings.SplitSeq(out, "\n") {
		if sha, name, ok := strings.Cut(l, "\trefs/heads/"); ok {
			at[name] = sha
		}
	}
	return at
}

// Resolve gives the commits behind these objects; what this clone does not have is left out.
func Resolve(root string, shas []string) (commits []string) {
	if len(shas) == 0 {
		return nil
	}
	out, _ := RunWith(root, nil, strings.Join(shas, "^{commit}\n")+"^{commit}\n", "cat-file", "--batch-check=%(objectname)")
	for l := range strings.SplitSeq(out, "\n") {
		if l != "" && !strings.Contains(l, " ") {
			commits = append(commits, l)
		}
	}
	return commits
}
