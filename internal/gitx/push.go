package gitx

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"os"
	"os/exec"
	"regexp"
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

// ToPush selects the commits this remote does not have. What another remote has does not
// count: a private repo can be pushed to a public one.
func ToPush(root, remote, url string, pushes []Push) Commits {
	var revs, theirs []string
	for _, p := range pushes {
		revs = append(revs, p.LocalSHA)
		if !isZero(p.RemoteSHA) {
			theirs = append(theirs, p.RemoteSHA)
		}
	}
	args := []string{"--stdin"}
	if follows(root, remote, url) {
		args = append(args, "--not", "--remotes="+remote)
	} else {
		theirs = slices.AppendSeq(theirs, maps.Values(Heads(root, url))) // by URL, or to a remote it does not fetch
	}
	for _, sha := range Resolve(root, theirs) {
		revs = append(revs, "^"+sha)
	}
	return Commits{Args: args, Stdin: strings.Join(revs, "\n") + "\n"}
}

// follows says whether this clone keeps its own copy of the branches of url up to date.
func follows(root, remote, url string) bool {
	if remote == "" {
		return false
	}
	// with a pushurl it fetches from one repo and pushes to another
	if from, err := Run(root, "remote", "get-url", remote); err == nil && url != "" && address(from) != address(url) {
		return false
	}
	if fetch, _ := Run(root, "config", "--get-all", "remote."+remote+".fetch"); fetch == "" {
		return false
	}
	fetched, _ := Run(root, "for-each-ref", "--count=1", "refs/remotes/"+remote+"/")
	return fetched != ""
}

var scheme = regexp.MustCompile(`^(?:[a-z+]+://)?(?:[^@/]+@)?`)

// address is the same for git@host:a/b.git and https://host/a/b.
func address(url string) string {
	url = scheme.ReplaceAllString(strings.TrimSpace(url), "")
	return strings.TrimSuffix(strings.TrimSuffix(strings.Replace(url, ":", "/", 1), "/"), ".git")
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

// heads asks the remote for its branches. With no answer every commit is judged.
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
