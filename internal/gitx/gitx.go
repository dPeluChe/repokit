// Package gitx wraps the few git calls repokit needs.
package gitx

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// Run returns git's stdout; the error carries its stderr.
func Run(dir string, args ...string) (string, error) { return RunWith(dir, nil, "", args...) }

// RunWith adds environment variables and stdin.
func RunWith(dir string, env []string, stdin string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if env != nil {
		cmd.Env = append(os.Environ(), env...)
	}
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(errb.String()); msg != "" {
			return "", errors.New(msg)
		}
		return "", fmt.Errorf("git %s: %w", args[0], err)
	}
	return strings.TrimRight(out.String(), "\n"), nil
}

// Settings a person can have that change what git prints. gitleaks reads that text too, and
// with colors or without prefixes it finds nothing and says nothing.
var plain = [][2]string{
	{"color.ui", "false"}, {"color.diff", "false"}, {"core.quotePath", "false"},
	{"diff.noprefix", "false"}, {"diff.mnemonicPrefix", "false"}, {"diff.srcPrefix", "a/"}, {"diff.dstPrefix", "b/"},
	{"diff.submodule", "short"}, {"diff.relative", "false"}, {"log.showSignature", "false"}, {"log.showRoot", "true"},
}

// Plain makes every git this process starts print its default format.
func Plain() error {
	n, _ := strconv.Atoi(os.Getenv("GIT_CONFIG_COUNT"))
	for _, kv := range plain {
		if err := errors.Join(os.Setenv(fmt.Sprintf("GIT_CONFIG_KEY_%d", n), kv[0]), os.Setenv(fmt.Sprintf("GIT_CONFIG_VALUE_%d", n), kv[1])); err != nil {
			return err
		}
		n++
	}
	return os.Setenv("GIT_CONFIG_COUNT", strconv.Itoa(n))
}

// Files runs a git command that takes -z and returns its paths.
func Files(dir string, args ...string) ([]string, error) {
	out, err := Run(dir, args...)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, f := range strings.Split(out, "\x00") {
		if f = strings.Trim(f, "\n"); f != "" {
			files = append(files, f)
		}
	}
	return files, nil
}

// Root is the top of the working tree that holds dir.
func Root(dir string) (string, error) { return Run(dir, "rev-parse", "--show-toplevel") }

// GitDir is where a push from a bare repo, or from inside .git, runs.
func GitDir(dir string) (string, error) { return Run(dir, "rev-parse", "--absolute-git-dir") }

// Staged lists the files in the index that the next commit writes; a T is a link that became a file.
func Staged(root string) ([]string, error) {
	return Files(root, "diff", "--cached", "--name-only", "--diff-filter=ACMRT", "-z")
}

// DefaultBranch is the ref the repo's work is compared with, or empty.
func DefaultBranch(root string) string {
	refs := []string{"refs/remotes/origin/HEAD", "refs/remotes/origin/main", "refs/remotes/origin/master", "refs/heads/main", "refs/heads/master"}
	out, _ := Run(root, append([]string{"for-each-ref", "--format=%(refname) %(symref)"}, refs...)...)
	found := map[string]string{}
	for l := range strings.SplitSeq(out, "\n") {
		ref, target, _ := strings.Cut(l, " ")
		if target == "" {
			target = ref
		}
		found[ref] = target
	}
	for _, ref := range refs {
		if target := found[ref]; target != "" {
			return strings.TrimPrefix(strings.TrimPrefix(target, "refs/remotes/"), "refs/heads/")
		}
	}
	return ""
}

// Path is a file inside the git folder of this checkout: never in a commit.
func Path(root, name string) (string, error) {
	return Run(root, "rev-parse", "--path-format=absolute", "--git-path", name)
}

// Blobs reads many objects (":file", "HEAD:file") with one process; missing ones are absent.
func Blobs(root string, specs []string) (map[string]string, error) {
	out, err := RunWith(root, nil, strings.Join(specs, "\n")+"\n", "cat-file", "--batch")
	if err != nil {
		return nil, err
	}
	blobs := map[string]string{}
	for _, spec := range specs {
		header, rest, _ := strings.Cut(out, "\n")
		out = rest
		f := strings.Fields(header)
		if len(f) != 3 || f[1] == "missing" {
			continue
		}
		size, err := strconv.Atoi(f[2])
		if err != nil {
			continue // "<name with spaces> missing"
		}
		size = min(size, len(out))
		blobs[spec] = out[:size]
		out = strings.TrimPrefix(out[size:], "\n")
	}
	return blobs, nil
}

// Push is one ref being pushed, as git gives it to pre-push.
type Push struct{ LocalRef, LocalSHA, RemoteSHA string }

// Range is the git log arguments for the commits this remote does not have. What another
// remote has does not count: a private repo can be pushed to a public one.
func Range(root, remote string, pushes []Push) []string {
	var tips []string
	known := []string{"--not", "--remotes=" + remote}
	for _, p := range pushes {
		tips = append(tips, p.LocalSHA)
		if isZero(p.RemoteSHA) {
			continue
		}
		// a remote tip never fetched would make an invalid range
		if _, err := Run(root, "cat-file", "-e", p.RemoteSHA+"^{commit}"); err == nil {
			known = append(known, p.RemoteSHA)
		}
	}
	return append(tips, known...)
}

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

// CleanEnv is the environment without the variables git exports to a hook: with them, a
// test that creates its own repo would act on the real one.
func CleanEnv(root string) []string {
	out, _ := Run(root, "rev-parse", "--local-env-vars")
	local := map[string]bool{}
	for _, v := range strings.Fields(out) {
		local[v] = true
	}
	var env []string
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); !local[name] {
			env = append(env, kv)
		}
	}
	return env
}
