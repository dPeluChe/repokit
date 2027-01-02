package config

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestParse(t *testing.T) {
	c, err := Parse([]byte(`
checks:
  typecheck: tsc
  lint: eslint .
  smoke: {run: ./smoke.sh, when: "convex/{a*,lib/b*}"}
limits: {file_lines: 800}
off: [docs]
`), "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(c.Push, " "); got != "lint typecheck" {
		t.Errorf("default push: %q", got)
	}
	if c.Checks[0].Name != "typecheck" || c.Checks[2].When != "convex/{a*,lib/b*}" || c.FileLines() != 800 || c.Enabled("docs") || !c.Enabled("secrets") {
		t.Errorf("%+v", c)
	}
	b, err := yaml.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := Parse(b, "1.0.0"); err != nil || again.Checks[2] != c.Checks[2] {
		t.Errorf("does not survive a round trip: %v\n%s", err, b)
	}
}

func TestParseRefuses(t *testing.T) {
	for text, want := range map[string]string{
		"min_version: 2.0.0\nnew_key: 1":   "needs repokit 2.0.0",
		"chekcs: {}":                       "chekcs",
		"checks: {lint: }":                 "needs a command",
		"checks: {lint: {cmd: x}}":         "not \"cmd\"",
		"checks: {lint: a}\npush: [x]":     "\"x\" is not in checks",
		"off: [secrets]":                   "cannot be turned off",
		"block: [nope]":                    "block accepts: file-size, doc-links",
		"block: [lowered-bar]":             "is not a note of the gate",
		"off: [orphans]\nblock: [orphans]": "in off and in block",
		"ci: {runer: [x]}":                 "runer",
		"allow: [{rule: any, files: [x, y], why: z, until: 2027-01-01}]": "line 1: files of an allow entry is one text, not a list",
		"allow:\n  - rule: any\n    reason: z":                           `line 3: "reason" is not part of an allow entry: it has rule, files, until and why`,
		"allow: [any]":                                                   "line 1: an allow entry has rule, files, until and why",
		"allow: [{rule: any, files: x}]":                                 "needs rule, files, why and until",
		"allow: [{rule: any, files: x, why: y, until: soon}]":            "needs rule, files, why and until",
		"checks: {lint: {run: a, when: \"[\"}}":                          "bad pattern",
		"checks: {\"a\\n  b\": x}":                                       "a name is one line",
		"checks: {\"\\e[8mb\": x}":                                       "a name is one line",
		"checks: {-b: x}":                                                "a name is one line",
		"only: [\"[\"]":                                                  "bad pattern",
	} {
		if _, err := Parse([]byte(text), "1.9.9"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", text, err)
		}
	}
	if c, err := Parse(nil, "dev"); err != nil || c == nil {
		t.Errorf("an empty file: %v", err)
	}
}

func TestAllowed(t *testing.T) {
	c := &Config{Allow: []Allow{{"any", "src/**", "2026-05-01", "x"}, {"lowered-bar", "gen/", "2026-05-01", "x"}}}
	for _, x := range []struct {
		kind, file, today string
		want              bool
	}{
		{"any", "src/a/b.ts", "2026-05-01", true},
		{"any", "src/a/b.ts", "2026-05-02", false},
		{"threshold", "src/a.ts", "2026-01-01", false},
		{"threshold", "gen/deep/a.ts", "2026-01-01", true},
	} {
		if got := c.Allowed(x.kind, x.file, x.today); got != x.want {
			t.Errorf("%+v: %v", x, got)
		}
	}
	if (*Config)(nil).Allowed("any", "a", "2026-01-01") {
		t.Error("no config allows nothing")
	}
}

func TestTakes(t *testing.T) {
	c := &Config{Only: []string{"README.md", "docs/", "scripts/*.sh"}}
	for f, want := range map[string]bool{
		"README.md": true, "docs/a/b.md": true, "scripts/a.sh": true, File: true,
		"scripts/a/b.sh": false, "app/README.md": false, "a.ts": false,
	} {
		if c.Takes(f) != want {
			t.Errorf("%s: %v", f, !want)
		}
	}
	if !(*Config)(nil).Takes("a") || !(&Config{}).Takes("a") {
		t.Error("without `only` everything is taken")
	}
}

func TestOlder(t *testing.T) {
	for _, x := range []struct {
		have, need string
		want       bool
	}{{"1.2.3", "1.10.0", true}, {"1.10.0", "1.2.3", false}, {"v1.0.0", "1.0.0", false}, {"dev", "9.0.0", false}, {"1.0.0", "", false}} {
		if Older(x.have, x.need) != x.want {
			t.Errorf("%+v", x)
		}
	}
}

func TestWritesWhatItReads(t *testing.T) {
	const text = "checks:\n    lint: npm run lint\n    build:\n        run: npm run build\n        when: src/**\n        heavy: true\npush: [lint]\n"
	c, err := Parse([]byte(text), "dev")
	if err != nil {
		t.Fatal(err)
	}
	if b, err := yaml.Marshal(c); err != nil || !strings.HasPrefix(string(b), text) {
		t.Errorf("%v\n%s", err, b)
	}
}

func TestReadsDocs(t *testing.T) {
	for when, want := range map[string]bool{
		"": false, "src/**": false, "web/**": false, "{App,Kit}/**": false, "**/*.mdc": false, "mydocs/**": false, "**/*.mdx": false,
		"**": true, "**/*": true, "**/*.md": true, "{cmd/**,README.md}": true, "docs/": true, "{src/**,docs/**}": true, "web/docs/**": true,
		"**/*.{md,mdx}": true, "*.{ts,md}": true, "{docs,guides}/**": true,
	} {
		if (Check{When: when}).ReadsDocs() != want {
			t.Errorf("%q: %v", when, !want)
		}
	}
}
