// Package e2e runs the real binary through real git, in a home of its own.
package e2e

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dPeluChe/repokit/internal/hooks"
)

var binDir string

// with it, each sandbox leaves there a folder with what the binary ran. Not GOCOVERDIR: `go test -cover` changes it
var coverDir = os.Getenv("E2E_COVERDIR")

// The hooks of these tests live in the git config, and older versions do not have that.
func TestMain(m *testing.M) {
	if coverDir != "" && !filepath.IsAbs(coverDir) { // the binary runs in other folders
		panic("E2E_COVERDIR has to be an absolute path: " + coverDir)
	}
	out, _ := exec.Command("git", "version").Output() // with no git, the version is empty and says so
	if !hooks.NewEnough(string(out)) {
		// it fails: `go test` hides what a package that passes prints, and nothing ran
		fmt.Printf("not run: e2e needs git %s or newer and this is %q. The rest: go test ./internal/... ./cmd/...\n", hooks.NeedsGit, strings.TrimSpace(string(out)))
		os.Exit(1)
	}
	dir, err := os.MkdirTemp("", "repokit-e2e-")
	if err != nil {
		panic(err)
	}
	binDir = dir
	build := []string{"build", "-ldflags", "-X main.version=1.0.0", "-o", filepath.Join(dir, "repokit")}
	if coverDir != "" {
		build = append(build, "-cover", "-coverpkg=github.com/dPeluChe/repokit/...")
	}
	if out, err := exec.Command("go", append(build, "../cmd/repokit")...).CombinedOutput(); err != nil {
		panic(string(out))
	}
	// never the Docker of this machine: it answers what a test leaves in its home, or nothing
	docker := "#!/bin/sh\n[ -d \"$HOME/docker\" ] || exit 1\necho \"$*\" >> \"$HOME/docker/log\"\ncat \"$HOME/docker/$1-$2\" 2>/dev/null\nexit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(docker), 0o755); err != nil {
		panic(err)
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// go test caches a pass by the files the tests open, and it does not see what `go build` reads.
func TestCacheKnowsTheSources(t *testing.T) {
	if err := filepath.WalkDir("..", func(p string, d os.DirEntry, err error) error {
		if ext := filepath.Ext(p); err != nil || d.IsDir() || ext != ".go" && ext != ".toml" {
			return err
		}
		_, err = os.ReadFile(p)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// Put together at run time: this repo is scanned by the tool it tests.
var token = "gh" + "p_x7Kq2mZ9vR4tB1nW8sD3fG6hJ5kL0pQaYcUe"

type box struct {
	t         *testing.T
	home, dir string
	env       []string
	asks      bool // leave out the --yes of the commands that run what the repo says
}

// sandbox is an empty repo with the hooks installed in a throwaway global config.
func sandbox(t *testing.T) *box {
	t.Helper()
	t.Parallel()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b := &box{t: t, home: home, dir: filepath.Join(home, "repo")}
	cover := ""
	if coverDir != "" { // one for each: every run writes the same file again, and two at once fight over it
		if cover, err = os.MkdirTemp(coverDir, "box-"); err != nil {
			t.Fatal(err)
		}
	}
	b.env = []string{"HOME=" + home, "GIT_CONFIG_GLOBAL=" + filepath.Join(home, ".gitconfig"), "GIT_CONFIG_NOSYSTEM=1",
		"PATH=" + binDir + string(os.PathListSeparator) + os.Getenv("PATH"), "REPOKIT_NO_UPDATE=1", "TMPDIR=" + t.TempDir(), "CLAUDE_CODE_TMPDIR=" + filepath.Join(home, "tmp"), "GOCOVERDIR=" + cover}
	b.must("git", "config", "--global", "user.name", "t")
	b.must("git", "config", "--global", "user.email", "t@example.org")
	b.must("git", "config", "--global", "init.defaultBranch", "main")
	// settings people have that change what git prints
	b.must("git", "config", "--global", "color.ui", "always")
	b.must("git", "config", "--global", "diff.noprefix", "true")
	b.must("git", "init", "-q", b.dir)
	b.must("repokit", "install")
	return b
}

// sandbox2 is another empty repo in the same home.
func sandbox2(b *box, name string) *box {
	c := *b
	c.dir = filepath.Join(b.home, name)
	b.must("git", "init", "-q", c.dir)
	return &c
}

func (b *box) run(name string, args ...string) (string, error) {
	b.t.Helper()
	if name == "repokit" && !b.asks && (args[0] == "run" || args[0] == "gate" || args[0] == "doctor" && len(args) > 1) {
		args = append(slices.Clone(args), "--yes")
	}
	cmd := exec.Command(name, args...)
	if name == "repokit" {
		cmd = exec.Command(filepath.Join(binDir, name), args...)
	}
	cmd.Dir, cmd.Env = b.dir, b.env
	if _, err := os.Stat(b.dir); err != nil {
		cmd.Dir = b.home
	}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (b *box) must(name string, args ...string) string {
	b.t.Helper()
	out, err := b.run(name, args...)
	if err != nil {
		b.t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
	return out
}

// fails wants an error that says every one of these.
func (b *box) fails(says []string, name string, args ...string) string {
	b.t.Helper()
	out, err := b.run(name, args...)
	if err == nil {
		b.t.Fatalf("%s %v should fail\n%s", name, args, out)
	}
	b.says(out, says...)
	return out
}

func (b *box) says(out string, want ...string) {
	b.t.Helper()
	for _, w := range want {
		if !strings.Contains(out, w) {
			b.t.Errorf("missing %q in:\n%s", w, out)
		}
	}
}

func (b *box) silent(out string, not ...string) {
	b.t.Helper()
	for _, w := range not {
		if strings.Contains(out, w) {
			b.t.Errorf("unexpected %q in:\n%s", w, out)
		}
	}
}

func (b *box) write(file, text string) {
	b.t.Helper()
	p := filepath.Join(b.dir, file)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		b.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		b.t.Fatal(err)
	}
}

func (b *box) read(file string) string {
	b.t.Helper()
	c, err := os.ReadFile(filepath.Join(b.dir, file))
	if err != nil {
		b.t.Fatal(err)
	}
	return string(c)
}

func (b *box) has(file string) bool {
	_, err := os.Stat(filepath.Join(b.dir, file))
	return err == nil
}

func (b *box) commit(file, text, msg string) string {
	b.t.Helper()
	b.write(file, text)
	b.must("git", "add", "-f", file)
	return b.must("git", "commit", "-m", msg)
}

// remote gives the repo an origin that already has main.
func (b *box) remote() {
	b.t.Helper()
	b.must("git", "init", "-q", "--bare", filepath.Join(b.home, "origin.git"))
	b.must("git", "remote", "add", "origin", filepath.Join(b.home, "origin.git"))
	b.commit("README.md", "# x\n", "start")
	b.must("git", "push", "-u", "origin", "main")
	b.must("git", "remote", "set-head", "origin", "main")
}
