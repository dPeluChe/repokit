// Package gitx wraps the few git calls repokit needs.
package gitx

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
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
	{"diff.renames", "true"}, {"i18n.logOutputEncoding", "UTF-8"},
}

// Plain makes every git this process starts print its default format. It goes last in what
// `git -c` fills, which a hook inherits: that wins over GIT_CONFIG_COUNT and over any file.
func Plain() error {
	set := os.Getenv("GIT_CONFIG_PARAMETERS")
	for _, kv := range plain {
		set += fmt.Sprintf(" '%s'='%s'", kv[0], kv[1])
	}
	return errors.Join(os.Setenv("GIT_CONFIG_PARAMETERS", strings.TrimSpace(set)),
		// a push sends the real commits, not what `git replace` or a graft shows in their place
		os.Setenv("GIT_NO_REPLACE_OBJECTS", "1"), os.Setenv("GIT_GRAFT_FILE", os.DevNull))
}

// Files runs a git command that takes -z and returns its paths.
func Files(dir string, args ...string) ([]string, error) { return FilesWith(dir, "", args...) }

// FilesWith adds stdin.
func FilesWith(dir, stdin string, args ...string) ([]string, error) {
	out, err := RunWith(dir, nil, stdin, args...)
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

// CommonDir is the git folder that every worktree of a clone shares.
func CommonDir(dir string) (string, error) {
	return Run(dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
}

// Worktrees are the folders with files of a clone that git has written down, its own first unless it is bare. One can
// be gone, or be another repo by now.
func Worktrees(root string) (all []string, err error) {
	lines, err := Files(root, "worktree", "list", "--porcelain", "-z")
	for _, l := range lines {
		if folder, ok := strings.CutPrefix(l, "worktree "); ok {
			all = append(all, folder)
		} else if l == "bare" {
			all = all[:len(all)-1]
		}
	}
	return all, err
}

// MainClone is the folder a worktree was made from, or root itself.
func MainClone(root string) string {
	if common, err := CommonDir(root); err == nil && filepath.Base(common) == ".git" {
		return filepath.Dir(common)
	}
	return root
}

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

var ownerRepo = regexp.MustCompile(`([\w.-]+/[\w.-]+?)(\.git)?/?$`)

// RemoteName is owner/name when there is an origin on a server, or else the name of the folder.
func RemoteName(root string) string {
	url, _ := Run(root, "remote", "get-url", "origin")
	if m := ownerRepo.FindStringSubmatch(url); m != nil && !filepath.IsAbs(url) {
		return m[1]
	}
	return filepath.Base(root)
}

// Owner is who has the repo on its server, or nothing when there is no origin.
func Owner(root string) string {
	owner, _, ok := strings.Cut(RemoteName(root), "/")
	if !ok {
		return ""
	}
	return owner
}

var notRepos = []string{"node_modules", "vendor", "target", "dist", "build", ".git"}

// Below finds dir and the git repos in its folders, down to depth, workspaces included.
func Below(dir string, depth int) (out []string) {
	if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
		out = append(out, dir)
	}
	if depth == 0 {
		return out
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		switch sub := filepath.Join(dir, e.Name()); {
		case !e.IsDir():
		case slices.Contains(notRepos, e.Name()):
			out = append(out, Below(sub, 0)...) // it can be a repo with that name, and holds none
		default:
			out = append(out, Below(sub, depth-1)...)
		}
	}
	return out
}

// Path is a file inside the git folder of this checkout: never in a commit.
func Path(root, name string) (string, error) {
	return Run(root, "rev-parse", "--path-format=absolute", "--git-path", name)
}

// Save writes a file in the git folder: never in a commit. It returns where.
func Save(root, name string, b []byte) (string, error) {
	p, err := Path(root, name)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return "", err
	}
	return p, os.WriteFile(p, b, 0o600)
}

var oneWord = regexp.MustCompile(`^[\w./@+-]+$`)

// Word is a text as one argument in a command that a person reads: in quotes only when it needs them.
func Word(s string) string {
	if oneWord.MatchString(s) {
		return s
	}
	return Quote(s)
}

// Quote makes a path safe for sh.
func Quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// Blobs reads many objects (":file", "HEAD:file") with one process; missing ones are absent.
func Blobs(root string, specs []string) (map[string]string, error) {
	out, err := RunWith(root, nil, strings.Join(specs, "\n")+"\n", "cat-file", "--batch")
	if err != nil {
		return nil, err
	}
	out += "\n" // RunWith takes the last line breaks, and they can be of the last file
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
		out += strings.Repeat("\n", max(0, size-len(out)))
		blobs[spec] = out[:size]
		out = strings.TrimPrefix(out[size:], "\n")
	}
	return blobs, nil
}

// Generated are the files that .gitattributes calls linguist-generated, at a commit or, with "",
// as the folder is now. Only the files of the repo say so, which a PR shows: not what this machine has of its own.
func Generated(root, commit string, files []string) (map[string]bool, error) {
	if len(files) == 0 {
		return nil, nil
	}
	own, err := Path(root, "info/attributes")
	if err != nil {
		return nil, err
	}
	if b, _ := os.ReadFile(own); bytes.Contains(b, []byte("linguist-generated")) {
		return nil, nil // git has no option to leave this file out
	}
	args := []string{"-c", "core.attributesFile=" + os.DevNull, "check-attr", "-z", "--stdin", "linguist-generated"}
	if commit != "" {
		args = slices.Insert(args, 3, "--source="+commit)
	}
	out, err := RunWith(root, []string{"GIT_ATTR_NOSYSTEM=1"}, strings.Join(files, "\x00")+"\x00", args...)
	made, fields := map[string]bool{}, strings.Split(out, "\x00") // file, attribute, value
	for i := 2; i < len(fields); i += 3 {
		if fields[i] == "set" || fields[i] == "true" {
			made[fields[i-2]] = true
		}
	}
	return made, err
}

// NoAttributes is the option that reads .gitattributes from an empty tree: `*.json binary` in
// a repo cannot hide a file, and no merge driver of the person runs.
func NoAttributes(root string) (string, error) {
	empty, err := EmptyTree(root)
	return "--attr-source=" + empty, err
}

// by repo, because its hash is another one with SHA-256
var emptyTrees sync.Map

// EmptyTree is a tree with no files: against it, the whole repo is new.
func EmptyTree(root string) (string, error) {
	if known, ok := emptyTrees.Load(root); ok {
		return known.(string), nil
	}
	hash, err := Run(root, "hash-object", "-t", "tree", os.DevNull)
	if err == nil {
		emptyTrees.Store(root, hash)
	}
	return hash, err
}

// MergeHeads are the commits being merged, none outside a merge.
func MergeHeads(root string) []string {
	p, err := Path(root, "MERGE_HEAD")
	if err != nil {
		return nil
	}
	b, _ := os.ReadFile(p)
	return strings.Fields(string(b))
}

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
