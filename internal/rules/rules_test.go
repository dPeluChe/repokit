package rules

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/dPeluChe/repokit/internal/config"
)

func TestCodeLines(t *testing.T) {
	for file, c := range map[string]struct {
		text string
		want int
	}{
		"a.ts":       {"// one\nconst a = 1\n\n/* two\n three */\nconst b = 2 // c\n/** x */\n", 2},
		"a.py":       {"\"\"\"doc\nmore\n\"\"\"\n# c\nx = 1\n'''one'''\n", 1},
		"a.sql":      {"-- c\nselect 1;\n/* x */\n", 1},
		"a.sh":       {"#!/bin/sh\n# c\necho // x\n", 1},
		"Dockerfile": {"# c\nFROM x\n", 1},
		"a.html":     {"<!-- a\n b -->\n<p></p>\n", 1},
	} {
		if got := codeLines(file, c.text); got != c.want {
			t.Errorf("%s: %d, want %d", file, got, c.want)
		}
	}
}

func kinds(diff string) string {
	var ks []string
	for _, l := range Bar(diff) {
		ks = append(ks, l.Kind)
	}
	return strings.Join(ks, " ")
}

func diffOf(file string, lines ...string) string {
	return "diff --git a/" + file + " b/" + file + "\n--- a/" + file + "\n+++ b/" + file + "\n@@ -1 +1 @@\n" + strings.Join(lines, "\n") + "\n"
}

func TestBar(t *testing.T) {
	for _, c := range []struct {
		file  string
		lines []string
		want  string
	}{
		{"src/a.ts", []string{"+// eslint-disable-next-line no-console"}, "suppression"},
		{"src/a.ts", []string{"+// eslint-disable-next-line no-alert -- legacy widget"}, "suppression-reasoned"},
		{"a.go", []string{"+x() //nolint:errcheck // closing a reader"}, "suppression-reasoned"},
		{"a.go", []string{"+x() //nolint"}, "suppression"},
		{"a.sh", []string{"+# shellcheck disable=SC2086  # words are split on purpose"}, "suppression-reasoned"},
		{"a.py", []string{"+import x  # noqa"}, "suppression"},
		{"src/a.ts", []string{"+export const b = (x: unknown) => x as any;"}, "any"},
		{"src/a.ts", []string{"+  // not a boundary: any process reads it", "+ * takes: any value", "+const u = 'https://x/y' as any"}, "any"},
		{"a.py", []string{"+except Exception:  # noqa: BLE001  the next run retries"}, "suppression-reasoned"},
		{"a.py", []string{"+import x  # noqa: E402"}, "suppression"},
		{"a.rs", []string{"+#[allow(dead_code)] // used on Windows"}, "suppression-reasoned"},
		{"a.rs", []string{"+#[allow(dead_code)]"}, "suppression"},
		{"Makefile", []string{"+	xcrun simctl shutdown x 2>/dev/null || true"}, ""},
		{"Makefile", []string{"+	npm run lint || true"}, "gate-softened"},
		{"src/a.d.ts", []string{"+declare const x: any"}, ""},
		{"src/a.py", []string{"+x: any = 1"}, ""},
		{"tests/a.test.ts", []string{"+test.skip(\"a\", () => {"}, "test-skipped"},
		{"a_test.go", []string{"+	t.Skip(\"later\")"}, "test-skipped"},
		{"LoginTests.java", []string{"+  var names = users.stream().skip(1).toList();"}, ""},
		{"LoginTests.java", []string{"+  @Disabled"}, "test-skipped"},
		{"LoginTests.java", []string{"+  // @Disabled(\"flake\")", "+   * @Disabled"}, ""},
		{"tests/test_a.py", []string{"+    # @pytest.mark.skip(reason='no broker')"}, ""},
		{"tests/test_a.py", []string{"+@pytest.mark.skip(reason='no broker')"}, "test-skipped"},
		{"tests/a.test.ts", []string{"+  // it.skip('x', f)"}, ""},
		{"src/a.rs", []string{"+    #[ignore]"}, "test-skipped"},
		{"integrationTests/page.ts", []string{"+  return db.query.users().skip(10).limit(10)"}, ""},
		{"tests/a.spec.ts", []string{"+test.describe.only('cart', () => {"}, "test-skipped"},
		{"tests/a.test.ts", []string{"+it.skip.each([1])('x', f)"}, "test-skipped"},
		{"tests/a.test.ts", []string{"+  xit('x', f)"}, "test-skipped"},
		{"src/db.ts", []string{"+export const page = (q) => q.skip(10).limit(5);"}, ""},
		{"tests/a.test.ts", []string{"-  expect(a).toBe(1)", "-  expect(a).toBe(2)", "-  expect(a).toBe(3)"}, "assertions-lost"},
		{"tests/a.test.ts", []string{"-  expect(a).toBe(1)", "-  expect(a).toBe(2)", "-  expect(a).toBe(3)", "+  expect(b).toBe(3)"}, ""},
		{"vitest.config.ts", []string{"-  lines: 80,", "+  lines: 70,"}, "threshold"},
		{"vitest.config.ts", []string{"-  lines: 70,", "+  lines: 80,"}, ""},
		{".repokit.yml", []string{"-  file_lines: 500", "+  file_lines: 900"}, "threshold"},
		{"compose.yml", []string{"-port: 8080", "-timeout-minutes: 30", "+port: 3000", "+timeout-minutes: 15"}, ""},
		{"eslint.config.js", []string{`-  "no-console": "error",`, `+  "no-console": "off",`}, "rule-weakened"},
		{"eslint.config.js", []string{`-  eqeqeq: "error",`, `+  eqeqeq: "warn",`}, "rule-weakened"},
		{"eslint.config.js", []string{`-  "no-console": ["error", { allow: ["warn"] }],`, `+  "no-console": ["off", { allow: ["warn"] }],`}, "rule-weakened"},
		{"eslint.config.js", []string{`-  "no-console": "warn",`, `+  "no-console": "error",`}, ""},
		{"tsconfig.json", []string{`+  "strict": false,`}, "loosened"},
		{".github/workflows/ci.yml", []string{"+        continue-on-error: true"}, "gate-softened"},
		{"package.json", []string{`-  "lint": "eslint . --max-warnings 0"`, `+  "lint": "eslint ."`}, "gate-softened"},
		{"package.json", []string{`-  "lint": "eslint . --max-warnings 0"`, `+  "lint": "eslint src --max-warnings 0"`}, ""},
		{"release.sh", []string{"+git push --no-verify"}, "gate-softened"},
		{"release.sh", []string{"+rm x || true"}, ""},
		{"docs/RULES.md", []string{"+Never add eslint-disable or test.skip( here"}, ""},
	} {
		if got := kinds(diffOf(c.file, c.lines...)); got != c.want {
			t.Errorf("%s %v: %q, want %q", c.file, c.lines, got, c.want)
		}
	}
	gone := "--- a/tests/b.test.ts\n+++ /dev/null\n@@ -1 +0,0 @@\n-test()\n"
	if got := Bar(gone); len(got) != 1 || got[0].Kind != "test-deleted" || got[0].File != "tests/b.test.ts" {
		t.Errorf("deleted test: %v", got)
	}
	// the same key in another block is another setting
	two := diffOf("vitest.config.ts", "-  lines: 80,") + "@@ -9 +9 @@\n+  lines: 10,\n"
	if got := kinds(two); got != "" {
		t.Errorf("across blocks: %q", got)
	}
	if got := Bar(diffOf("src/a.ts", "+a", "+let x: any")); got[0].Line != 2 {
		t.Errorf("line: %v", got)
	}
}

// file-size asks to split a long test file, and this rule blocked the split.
func TestMovedTests(t *testing.T) {
	const one, two, three = "\tt.Error(1)", "\tt.Error(2)", "\tt.Error(3)"
	gone := func(file string, lines ...string) string {
		return "--- a/" + file + "\n+++ /dev/null\n@@ -1 +0,0 @@\n" + strings.Join(lines, "\n") + "\n"
	}
	left := diffOf("a_test.go", "-"+one, "-"+two, "-"+three)
	for name, c := range map[string]struct{ diff, want string }{
		"to two files":             {left + diffOf("b_test.go", "+"+one, "+"+two) + diffOf("c_test.go", "+\t"+three), ""},
		"the new file comes first": {diffOf("A_test.go", "+"+one, "+"+two, "+"+three) + left, ""},
		"others in their place":    {left + diffOf("b_test.go", "+\tt.Error(4)", "+\tt.Error(5)", "+\tt.Error(6)"), "assertions-lost a_test.go"},
		"to code that is no test":  {left + diffOf("b.go", "+"+one, "+"+two, "+"+three), "assertions-lost a_test.go"},
		"one copy for two files":   {left + diffOf("b_test.go", "-"+one, "-"+two, "-"+three) + diffOf("c_test.go", "+"+one, "+"+two, "+"+three), "assertions-lost b_test.go"},
		"they hide no other loss":  {left + diffOf("b_test.go", "+"+one, "+"+two, "+"+three, "-\tt.Error(4)", "-\tt.Error(5)", "-\tt.Error(6)"), "assertions-lost b_test.go"},
		"the old file is gone":     {gone("a_test.go", "-func TestA(t *testing.T) {", "-"+one) + diffOf("b_test.go", "+func TestA(t *testing.T) {", "+"+one), ""},
		"gone with one test":       {gone("a_test.go", "-func TestA(t *testing.T) {", "-"+one) + diffOf("b_test.go", "+func TestB(t *testing.T) {", "+"+one), "test-deleted a_test.go"},
		"gone, nothing to compare": {gone("tests/data.json", "-{}") + diffOf("b_test.go", "+"+one), "test-deleted tests/data.json"},
	} {
		var got string
		for _, l := range Bar(c.diff) {
			got += l.Kind + " " + l.File
		}
		if got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func TestConfigWeakened(t *testing.T) {
	parse := func(s string) *config.Config {
		c, err := config.Parse([]byte(s), "dev")
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	before := parse("checks: {lint: a, test: b, build: c}\ncommit: [lint]\npush: [lint, test]")
	after := parse("checks: {lint: a, test: echo, extra: d}\ncommit: []\npush: [lint, extra]\noff: [docs]")
	var got []string
	for _, l := range ConfigWeakened(before, after) {
		got = append(got, l.Text)
	}
	want := []string{"check test changed, it was: b", "check build removed", "lint no longer runs on commit", "test no longer runs on push", "rule docs turned off"}
	if !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	if ConfigWeakened(nil, after) != nil || ConfigWeakened(before, before) != nil || len(ConfigWeakened(before, nil)) != 1 {
		t.Error("new, same or deleted config")
	}
}

func TestNewLines(t *testing.T) {
	const diff = "+++ b/a.md\n@@ -1,0 +2,2 @@\n+++ b/not-a-file\n+two\n@@ -9 +11 @@\n-old\n+three\n+++ b/b.md\n@@ -1 +0,0 @@\n-gone\n"
	var got []string
	for l := range newLines(diff) {
		got = append(got, fmt.Sprintf("%s:%d %s", l.File, l.Line, l.Text))
	}
	if want := "a.md:2 ++ b/not-a-file|a.md:3 two|a.md:11 three"; strings.Join(got, "|") != want {
		t.Errorf("%q", got)
	}
}
