package e2e

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// docker answers with these containers and volumes; the sizes are by name.
func (b *box) docker(containers, volumes, networks []string, sizes ...string) {
	b.t.Helper()
	dir := filepath.Join(b.home, "docker")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		b.t.Fatal(err)
	}
	list := func(all []string) string { return "[" + strings.Join(all, ",") + "]" }
	for name, text := range map[string]string{
		"ps--aq": strings.Repeat("x\n", len(containers)), "container-inspect": list(containers), "volume-ls": strings.Repeat("x\n", len(volumes)),
		"volume-inspect": list(volumes), "network-ls": strings.Repeat("x\n", len(networks)), "network-inspect": list(networks), "system-df": list(sizes),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			b.t.Fatal(err)
		}
	}
}

func daysAgo(n int) string {
	return time.Now().Add(-time.Duration(n) * 24 * time.Hour).UTC().Format(time.RFC3339)
}

func box1(name, state, project, folder string, volumes ...string) string {
	mounts := make([]string, len(volumes))
	for i, v := range volumes {
		mounts[i] = fmt.Sprintf(`{"Type":"volume","Name":%q,"Destination":"/data"}`, v)
	}
	labels := ""
	if project != "" {
		labels = fmt.Sprintf(`"com.docker.compose.project":%q,"com.docker.compose.project.working_dir":%q`, project, folder)
	}
	return fmt.Sprintf(`{"Name":"/%s","Created":%q,"State":{"Running":%t,"FinishedAt":%q},"Config":{"Labels":{%s}},"Mounts":[%s],"SizeRw":1000}`,
		name, daysAgo(9), state == "running", daysAgo(5), labels, strings.Join(mounts, ","))
}

func vol(name, label string) string {
	labels := `{"com.docker.compose.project":"` + label + `"}`
	switch label {
	case "":
		labels = "null"
	case "anonymous":
		labels = `{"com.docker.volume.anonymous":""}`
	}
	return fmt.Sprintf(`{"Name":%q,"CreatedAt":%q,"Labels":%s}`, name, daysAgo(20), labels)
}

func size(name, n string) string { return fmt.Sprintf(`{"Name":%q,"Size":%q}`, name, n) }

func (b *box) file(name, text string) {
	b.t.Helper()
	p := filepath.Join(b.dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		b.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		b.t.Fatal(err)
	}
}

// Whose is it: a wrong owner is the data of somebody else.
func TestJanitorDocker(t *testing.T) {
	b := sandbox(t)
	b.commit("compose.yml", "name: shop\nservices: {}\n", "x")
	b.gh()
	other := sandbox2(b, "other/repo") // the same folder name, another project
	gone := filepath.Join(b.home, "gone", "repo")
	b.docker([]string{
		box1("repo-db-1", "exited", "repo", b.dir, "repo_db", "lent_db", "hand_db"),
		box1("repo-cache-1", "exited", "repo", filepath.Join(b.dir, "deploy"), "aaaa"),
		box1("live-db", "running", "live", b.dir, "live_db", "bbbb"),
		box1("copy-db", "exited", "copy", gone, "copy_db"),
		box1("theirs-db", "exited", "repo", other.dir, "theirs_db"),
		box1("far-db", "exited", "far", filepath.Join(b.home, "far"), "far_db"),
		box1("by-hand", "exited", "", "", "cccc"),
		box1("solo-app", "exited", "solo", b.dir),
	}, []string{
		vol("repo_db", "repo"), vol("aaaa", "anonymous"), vol("live_db", "live"), vol("bbbb", "anonymous"), vol("copy_db", "copy"), vol("theirs_db", "repo"),
		vol("far_db", "far"), vol("cccc", "anonymous"), vol("shop_db", "shop"), vol("dddd", "anonymous"), vol("apart_db", "apart"), vol("plain", ""), vol("solo_db", "solo"),
		vol("lent_db", "lender"), vol("hand_db", ""),
	}, []string{`{"Name":"solo_default","Labels":{"com.docker.compose.project":"solo"}}`, `{"Name":"copy_default","Labels":{"com.docker.compose.project":"copy"}}`, `{"Name":"live_default","Labels":{"com.docker.compose.project":"live"}}`},
		size("repo_db", "2.5GB"), size("aaaa", "300MB"), size("bbbb", "12MB"), size("copy_db", "98.3kB"), size("cccc", "165MB"), size("dddd", "0B"))
	out := b.must("repokit", "janitor")
	own, rest, _ := strings.Cut(out, "nothing proves it")
	maybe, loose, ok := strings.Cut(rest, "no repo here claims")
	if !ok {
		t.Fatalf("no group for what has no owner:\n%s", out)
	}
	b.says(own, "approves each one, 300 MB (3)", "300 MB  container repo-cache-1  stopped 5 days ago: `docker rm -v repo-cache-1`", "1 kB  container repo-db-1  stopped 5 days ago: `docker rm -v repo-db-1`")
	b.silent(own, "docker volume rm", "docker network rm") // nothing in Docker proves whose they are
	b.says(maybe, "container copy-db  stopped 5 days ago, started from "+gone, "volume copy_db", "network copy_default  nothing runs on it: `docker network rm copy_default`",
		"2.5 GB  volume repo_db  used by repo-db-1, to delete first, of the compose project repo: `docker volume rm repo_db`",
		"volume lent_db  used by repo-db-1, to delete first, of the compose project lender", "volume hand_db  used by repo-db-1",
		"volume solo_db  used by nothing", "network solo_default", // only the name of the project says that they are
		"volume shop_db  used by nothing, created 20 days ago", "note  repo-cache-1 keeps /data in a volume with no name (300 MB)", "note  live-db keeps /data")
	b.says(loose, "165 MB  container by-hand", "volume dddd", "volume plain")
	for _, no := range []string{"theirs", "far", "apart", "live_d", "container live", "volume aaaa", "volume bbbb", "volume cccc"} {
		if strings.Contains(out, no) {
			t.Errorf("%s is in:\n%s", no, out)
		}
	}
	for l := range strings.SplitSeq(b.read("../docker/log"), "\n") {
		if l != "" && !slices.Contains([]string{"ps", "container", "volume", "network", "system"}, strings.Fields(l)[0]) || strings.Contains(l, " rm ") {
			t.Errorf("docker %s", l)
		}
	}

	all := *b
	all.dir = b.home
	out = all.must("repokit", "janitor", "--repos")
	b.says(out, "2 repos in "+b.home, "other/repo", "Docker 2.8 GB", "total: 2.8 GB", "volume far_db", "volume apart_db  used by nothing, created 20 days ago, of the compose project apart", "volume dddd")
	if strings.Contains(out, "container theirs-db") {
		t.Errorf("it has an owner:\n%s", out)
	}
}

func TestJanitorWithNoDocker(t *testing.T) {
	b := sandbox(t)
	b.commit("a.txt", "a\n", "x")
	b.gh()
	b.says(b.must("repokit", "janitor"), "note  Docker was not checked: it does not answer", "ok    nothing of this repo to clean")
	empty := sandbox2(b, "none")
	empty.dir = filepath.Join(b.home, "tmp")
	empty.file("x", "")
	empty.fails([]string{"no git repo in"}, "repokit", "janitor", "--repos")
}

func TestJanitorFolders(t *testing.T) {
	b := sandbox(t)
	b.commit(".gitignore", "target/\nnode_modules/\ndist\n.env\n/data/\nbuild/\n", "x")
	b.gh()
	for _, f := range []string{"target/a", "web/node_modules/x/index.js", "my app/dist/a.js", "-x/dist/a.js", "data/local.db", "build/a", ".env"} {
		b.file(f, strings.Repeat("x", 9000))
	}
	b.file("out/target/a", "x\n")
	b.must("git", "add", "-f", "out")
	b.must("git", "commit", "-q", "-m", "a target that git has")
	tree := filepath.Join(b.home, "tree")
	b.must("git", "worktree", "add", "-q", tree)
	side := *b
	side.dir = tree
	side.file("target/a", strings.Repeat("x", 9000))

	// git still has a worktree there, and it is another project now
	reused := filepath.Join(b.home, "reused")
	b.must("git", "worktree", "add", "-q", "--detach", reused)
	if err := os.RemoveAll(reused); err != nil {
		t.Fatal(err)
	}
	sandbox2(b, "reused").file("dist/theirs", "x")
	sandbox2(b, "reused").file(".gitignore", "dist\n")

	old := time.Now().Add(-10 * 24 * time.Hour)
	temp := filepath.Join(b.home, "tmp", fmt.Sprintf("claude-%d", os.Getuid()), "s")
	side.dir = temp
	for _, f := range []string{"1/scratchpad/pg/base", "2/scratchpad/copy/a", "3/scratchpad/new", "4/scratchpad/x"} {
		side.file(f, strings.Repeat("x", 9000))
	}
	b.must("git", "worktree", "add", "-q", "--detach", filepath.Join(temp, "4/scratchpad/w"))
	for _, s := range []string{"1", "2", "4"} {
		if err := filepath.WalkDir(filepath.Join(temp, s), func(p string, _ os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			return os.Chtimes(p, old, old)
		}); err != nil {
			t.Fatal(err)
		}
	}
	out := b.must("repokit", "janitor")
	b.says(out, "makes again, ", "(5)", "`rm -rf ./-x/dist`", "  target  written today: `rm -rf target`", "web/node_modules  written today", "`rm -rf 'my app/dist'`", "`rm -rf "+tree+"/target`",
		"/s/4  last written 10 days ago", "with a checkout of this repo in it: look for work that was not pushed",
		"nothing in them says of which repo", "/s/1  last written 10 days ago, most of it in pg", "/s/2  ")
	for _, no := range []string{"data", ".env", "build", "out/target", reused} {
		if strings.Contains(out, "  "+no) || strings.Contains(out, temp+"/3") {
			t.Errorf("%s is in:\n%s", no, out)
		}
	}
	if _, err := os.Stat(filepath.Join(b.dir, "target/a")); err != nil {
		t.Error("it deleted something")
	}
}

// Git forgets a worktree when its entry goes, and its folder stays.
func TestJanitorForgottenWorktrees(t *testing.T) {
	b := sandbox(t)
	b.commit(".gitignore", "node_modules/\ndist\ntarget/\n.build/\n.next/\n.turbo/\n", "x")
	b.gh()
	in, out := filepath.Join(b.dir, ".claude/worktrees"), filepath.Join(b.home, "elsewhere")
	if err := errors.Join(os.MkdirAll(filepath.Dir(in), 0o755), os.Mkdir(out, 0o755), os.Symlink(out, in)); err != nil {
		t.Fatal(err) // git writes down the real path of these worktrees
	}
	for _, name := range []string{"live", "lost-a", "group/live", "group/lost-b", "deep/a/b/dist/live", "dist", "target/live"} {
		b.must("git", "worktree", "add", "-q", "--detach", filepath.Join(in, name))
	}
	for _, name := range []string{"lost-a", "lost-b"} {
		if err := os.RemoveAll(filepath.Join(b.dir, ".git/worktrees", name)); err != nil {
			t.Fatal(err)
		}
	}
	other := sandbox2(b, "other")
	other.commit("a.txt", "a\n", "x")
	other.must("git", "worktree", "add", "-q", "--detach", filepath.Join(in, "foreign-live"))
	other.must("git", "worktree", "add", "-q", "--detach", filepath.Join(in, ".turbo/foreign-live"))
	b.must("git", "clone", "-q", b.dir, filepath.Join(in, "cloned-live"))
	b.must("git", "clone", "-q", b.dir, filepath.Join(in, ".next/cloned-live"))
	b.file(".claude/worktrees/lost-a/node_modules/x/a.js", strings.Repeat("x", 9000))
	b.file(".claude/worktrees/hollow/.DS_Store", "x")
	b.file(".claude/worktrees/node_modules/y/a.js", "x")

	said := b.must("repokit", "janitor")
	_, rest, _ := strings.Cut(said, "git no longer knows")
	b.says(rest, "(3)", "  .claude/worktrees/lost-a  written today\n", "  .claude/worktrees/group/lost-b  written today\n",
		".claude/worktrees/hollow  no file in it: `rm -rf .claude/worktrees/hollow`")
	b.silent(rest, "live", "node_modules")
	b.silent(said, "lost-a/node_modules")
	// without the link, git lists what is inside them too
	if err := errors.Join(os.Remove(in), os.Rename(out, in)); err != nil {
		t.Fatal(err)
	}
	// where nobody made worktrees, and Swift has its dependencies
	other.must("git", "worktree", "add", "-q", "--detach", filepath.Join(b.dir, "target/foreign-live"))
	b.must("git", "clone", "-q", b.dir, filepath.Join(b.dir, ".build/checkouts/dependency"))
	said = b.must("repokit", "janitor")
	b.says(said, "`rm -rf .claude/worktrees/node_modules`", "`rm -rf .build`", "  .claude/worktrees/lost-a  written today\n")
	b.silent(said, "lost-a/node_modules", "rm -rf .claude/worktrees/dist", "rm -rf .claude/worktrees/target", "rm -rf .claude/worktrees/.", "rm -rf target")
	b.says(b.must("repokit", "janitor", "--repos"), "agent folders ", "note  git cannot read "+filepath.Join(in, "lost-a"))
}
