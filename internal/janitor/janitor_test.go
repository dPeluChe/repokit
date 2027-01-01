package janitor

import (
	"os/exec"
	"strings"
	"testing"
)

// A wrong Done loses work, so each way out of judge is here, with what it needs to get there.
func TestJudge(t *testing.T) {
	root := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "core.hooksPath=/dev/null"}, args...)...)
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
		return strings.TrimSpace(string(out))
	}
	commit := func(title string) string {
		git("commit", "-q", "--allow-empty", "-m", title)
		return git("rev-parse", "HEAD")
	}
	git("init", "-q", "-b", "main")
	commit("start")
	git("switch", "-qc", "work")
	first, second := commit("one"), commit("two")

	pr := func(state, base, sha string) map[string][]pull {
		return map[string][]pull{"work": {{Number: 7, State: state, Base: base, SHA: sha}}}
	}
	known := map[string][]pull{"other": {{Number: 1, State: open}}}
	for name, c := range map[string]struct {
		branch, sha, ahead string
		prs                map[string][]pull
		bases              map[string]int
		want               Fate
		why                string
	}{
		"nothing of its own":             {"work", second, "0", known, nil, Done, "every commit is in main"},
		"its PR is open":                 {"work", second, "0", pr(open, "main", second), nil, Stays, "#7 is open"},
		"a deploy reads it":              {"staging", second, "0", known, nil, Stays, "deploy"},
		"a PR goes into it":              {"work", second, "0", known, map[string]int{"work": 9}, Stays, "#9 is open against it"},
		"merged as it is":                {"work", second, "2", pr(merged, "main", second), nil, Done, "#7 merged"},
		"merged, and the clone is older": {"work", first, "1", pr(merged, "main", second), nil, Done, "#7 merged"},
		"one more commit after it":       {"work", second, "2", pr(merged, "main", first), nil, Decide, "did not merge"},
		"merged into another branch":     {"work", second, "2", pr(merged, "develop", second), nil, Decide, "went into develop"},
		"closed":                         {"work", second, "2", pr("CLOSED", "main", second), nil, Decide, "closed without a merge"},
		"GitHub did not answer":          {"work", second, "2", nil, nil, Decide, "its PR is unknown"},
		"no PR":                          {"work", second, "2", known, nil, Decide, "commits in no PR"},
	} {
		cl := clone{root: root, base: "main", main: "main", prs: c.prs, bases: c.bases, titles: func() map[string]string { return nil }}
		cl.trees = cl.readTrees
		got := cl.judge(Item{Branch: c.branch, SHA: c.sha, ahead: c.ahead})
		if got.Fate != c.want || !strings.Contains(got.Why, c.why) {
			t.Errorf("%s: %v %q, want %v %q", name, got.Fate, got.Why, c.want, c.why)
		}
	}

	r := Report{Items: []Item{{Branch: "a", Fate: Done}, {Branch: "b", Fate: Done, Folder: "/x y"}, {Branch: "c", Fate: Decide}, {Branch: "d", Fate: Stays}}}
	if some := r.Deletable(); len(some) != 1 || some[0].Branch != "a" {
		t.Errorf("it would delete %v", some)
	}
	if cmds := r.Commands(); len(cmds) != 1 || cmds[0] != "git worktree remove '/x y'" {
		t.Errorf("%q", cmds)
	}
}
