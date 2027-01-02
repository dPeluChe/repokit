package rules

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestExposed(t *testing.T) {
	const file = ".github/workflows/ci.yml"
	sha := strings.Repeat("a1", 20)
	good := "on: [push, pull_request]\npermissions:\n  contents: read\njobs:\n  a:\n    runs-on: ubuntu-latest\n    steps:\n      - uses: actions/checkout@v7\n      - uses: ./here\n      - uses: docker://alpine@sha256:1\n      - uses: them/act@" + sha + " # v2\n"
	for _, c := range []struct {
		name, before, after string
		want                []string
	}{
		{"a good one", "", good, nil},
		{"an action by its tag", "", good + "      - uses: them/act/sub@v2\n", []string{":12  them/act/sub@v2"}},
		{"one that was there", good + "      - uses: them/act@v2\n", good + "      - uses: them/act@v2\n      - run: x\n", nil},
		{"a newer tag", good + "      - uses: them/act@v2\n", good + "      - uses: them/act@v3\n", []string{":12  them/act@v3"}},
		{"a workflow of somebody else", "", "permissions: {}\njobs:\n  a:\n    uses: them/x/.github/workflows/y.yml@main\n", []string{":4  them/x/.github/workflows/y.yml@main"}},
		{"no permissions", "", "on: push\njobs:\n  a: {runs-on: x}\n  b: {runs-on: x, permissions: {}}\n  c: {runs-on: x}\n", []string{":1  a, c"}},
		{"jobs that were there", "on: push\njobs:\n  a: {runs-on: x}\n", "on: push\njobs:\n  a: {runs-on: y}\n", nil},
		{"permissions taken out", "on: push\npermissions:\n  contents: read\njobs:\n  a: {runs-on: x}\n", "on: push\njobs:\n  a: {runs-on: x}\n", []string{":1  a"}},
		{"permissions of a job taken out", "on: push\njobs:\n  a: {runs-on: x, permissions: {}}\n  b: {runs-on: x}\n", "on: push\njobs:\n  a: {runs-on: x}\n  b: {runs-on: x}\n", []string{":1  a"}},
		{"permissions that move to the job", "on: push\npermissions: {}\njobs:\n  a: {runs-on: x}\n", "on: push\njobs:\n  a: {runs-on: x, permissions: {}}\n", nil},
		{"it had none", "on: push\njobs:\n  a: {runs-on: x}\n", "on: pull_request\njobs:\n  a: {runs-on: y}\n", nil},
		{"own machine", "", "on:\n  pull_request:\n    branches: [main]\npermissions: {}\njobs:\n  a:\n    runs-on: [self-hosted, linux]\n", []string{":7  a"}},
		{"own machine, on push", "", "on: push\npermissions: {}\njobs:\n  a:\n    runs-on: self-hosted\n", nil},
		{"one more on its own machine", "on: pull_request\npermissions: {}\njobs:\n  a: {runs-on: self-hosted}\n", "on: pull_request\npermissions: {}\njobs:\n  a: {runs-on: self-hosted}\n  b: {runs-on: self-hosted}\n", nil},
		{"a job that moves to its own machine", "on: pull_request\npermissions: {}\njobs:\n  a: {runs-on: x}\n", "on: pull_request\npermissions: {}\njobs:\n  a: {runs-on: self-hosted}\n", []string{":4  a"}},
		{"its own machine opens to pull requests", "on: push\njobs:\n  a: {runs-on: self-hosted}\n", "on: [push, pull_request]\njobs:\n  a: {runs-on: self-hosted}\n", []string{":3  a"}},
		{"not YAML", "", "on: [\n", nil},
	} {
		got := workflows(t, map[string]string{file: c.before}, map[string]string{file: c.after})
		if len(got) != len(c.want) || !slices.EqualFunc(got, c.want, func(g, w string) bool { return strings.HasPrefix(g, file+w+"  ") }) {
			t.Errorf("%s: %q", c.name, got)
		}
	}
	old := "on: push\njobs:\n  a:\n    steps:\n      - uses: them/act@v2\n"
	if got := workflows(t, map[string]string{file: old}, map[string]string{".github/workflows/new.yml": old}); len(got) > 0 {
		t.Errorf("a new name for the file: %q", got)
	}
}

func TestStrange(t *testing.T) {
	const file, head = ".github/workflows/ci.yml", "on: push\njobs:\n"
	for _, c := range []struct{ name, before, after, want string }{
		{"a new job", "", "  a:\n    runs-on: ubuntu-latest\n", ":4  a  runs on ubuntu-latest,"},
		{"one of ours", "", "  a: {runs-on: Team-Small}\n", ""},
		{"one of ours, with the labels of its machine", "", "  a: {runs-on: [self-hosted, team-small]}\n", ""},
		{"a group", "", "  a: {runs-on: {group: big, labels: [x]}}\n", ":3  a  runs on big, x,"},
		{"an expression", "", "  a: {runs-on: \"${{ matrix.os }}\"}\n", ""},
		{"another workflow", "", "  a: {uses: us/x/.github/workflows/y.yml@main}\n", ""},
		{"it was there", "  a: {runs-on: x}\n", "  a: {runs-on: x, timeout-minutes: 5}\n", ""},
		{"it moves", "  a: {runs-on: team-small}\n", "  a: {runs-on: x}\n", ":3  a  runs on x,"},
	} {
		fs := flows(t, map[string]string{file: head + c.before}, map[string]string{file: head + c.after})
		got := strings.Join(fs.Strange([]string{"team-small"}), "|")
		if c.want == "" && got != "" || !strings.HasPrefix(got, file+c.want) && c.want != "" || fs.Strange(nil) != nil {
			t.Errorf("%s: %q", c.name, got)
		}
	}
}

func TestOwnMachineInAPrivateRepo(t *testing.T) {
	fs := flows(t, map[string]string{"x": ""}, map[string]string{".github/workflows/ci.yml": "on: pull_request\npermissions: {}\njobs:\n  a: {runs-on: self-hosted}\n"})
	for seen, want := range map[string]string{"private": "", "public": "this repo is public", "": "could not be checked"} {
		got := strings.Join(fs.Exposed("us", func() string { return seen }), "|")
		if want == "" && got != "" || !strings.Contains(got, want) {
			t.Errorf("%q: %q", seen, got)
		}
	}
}

func workflows(t *testing.T, before, after map[string]string) []string {
	t.Helper()
	return flows(t, before, after).Exposed("us", func() string { return "" })
}

func flows(t *testing.T, before, after map[string]string) Flows {
	t.Helper()
	root, git := repoWith(t, before)
	git("remote", "add", "origin", "https://github.com/us/app.git")
	for f := range before {
		if _, still := after[f]; !still {
			if err := os.Remove(filepath.Join(root, f)); err != nil {
				t.Fatal(err)
			}
		}
	}
	put(t, root, after)
	fs, err := Workflows(root, git("rev-parse", "HEAD"), []string{".github/workflows/ci.yml", ".github/workflows/new.yml"})
	if err != nil {
		t.Fatal(err)
	}
	return fs
}

func TestLabelsOfAnAliasThatHoldsItself(t *testing.T) {
	for text, want := range map[string]string{"&x [*x]": "", "[&x a, *x, b]": "a b", "&x {labels: [*x, a]}": "a"} {
		var n yaml.Node
		if err := yaml.Unmarshal([]byte(text), &n); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(labels(n.Content[0]), " "); got != want {
			t.Errorf("%s: %q", text, got)
		}
	}
}
