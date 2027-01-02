package tree

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// repo makes a repo from "path: text" files; git does not need a commit to list them.
func repo(t *testing.T, files map[string]string) *Tree {
	t.Helper()
	root := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", root).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	for name, text := range files {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	tr, err := Read(root)
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

func TestOrphans(t *testing.T) {
	for name, c := range map[string]struct {
		files map[string]string
		keep  []string
		want  map[string]Why
	}{
		"web": {
			files: map[string]string{
				"package.json": `{"scripts":{"seed":"node scripts/seed.mjs"}}`, "tsconfig.json": "{}", "vite.config.ts": "",
				"index.html":   `<script src="/src/main.tsx"></script>`,
				"src/main.tsx": `import { a } from "./used.js"; import "@/lib/alias"; const x = import("./lazy")`,
				"src/used.ts":  "", "src/lib/alias.ts": "", "src/lazy/index.tsx": "",
				"src/dead.ts": `import "./deadToo"`, "src/deadToo.ts": "",
				"src/tested.ts": "", "src/tested.test.ts": `import "./tested"`,
				"scripts/seed.mjs": "", "public/robots.txt": "",
			},
			want: map[string]Why{"src/dead.ts": Nobody, "src/deadToo.ts": OnlyHere, "src/tested.ts": NotCode},
		},
		"aliases of one word": {
			files: map[string]string{
				"web/package.json": "{}", "web/src/main.tsx": `import { A } from "@/types"; import t from "~/theme"; import link from "next/link"`,
				"web/src/types/index.ts": "", "web/theme.ts": "", "web/src/link.tsx": "", "docs/x.md": "@/orders", "web/src/orders.ts": "",
				"kit/package.json": "{}", "kit/src/routes/a.svelte": `import "$lib/db"`, "kit/src/lib/db.ts": "", "kit/src/db.ts": "",
			},
			want: map[string]Why{"docs/x.md": Nobody, "web/src/link.tsx": Nobody, "web/src/orders.ts": Nobody, "kit/src/db.ts": Nobody},
		},
		"an alias is not any file with that name": {
			files: map[string]string{
				"package.json": "{}", "src/main.tsx": `import "./components/Button"; import "../kit/src/main"`, "src/components/Button.tsx": `import { A } from "@/types"`,
				"src/types.ts": "", "src/components/types.ts": "", "kit/jsconfig.json": "{}", "kit/src/main.ts": `import "@/types"`, "kit/types.ts": "",
			},
			want: map[string]Why{"src/components/types.ts": Nobody},
		},
		"names built from parts and folders read whole": {
			files: map[string]string{
				"package.json":   `{"main":"src/index.ts","scripts":{"x":"sh scripts/run.sh"}}`,
				"src/index.ts":   "const a = `./img/${n}.webp`; readdirSync('data/posts')",
				"src/img/a.webp": "", "src/img/a.png": "", "data/posts/one.json": "",
				"scripts/run.sh": `cat "$DIR/$1.schema.json"`, "scripts/prompts/x.schema.json": "{}",
			},
			want: map[string]Why{"src/img/a.png": Nobody, "data/posts/one.json": InFolder},
		},
		"files the system loads": {
			files: map[string]string{
				".repokit.yml": "", "AGENTS.md": "[d](docs/a.md)", "docs/a.md": "", "Dockerfile": "", ".github/workflows/ci.yml": "",
				"docs/lost.md": "", "press/logo.svg": "",
			},
			keep: []string{"press/**"},
			want: map[string]Why{"docs/lost.md": Nobody},
		},
		"odd names and encoded URLs": {
			files: map[string]string{
				"index.html":       `<img src="a/img%5Bfinal%5D.png"><img src="a/my%20photo%20(1).png"><img src="a/x%28y%29.png">`,
				"a/img[final].png": "", "a/my photo (1).png": "", "a/x(y).png": "", "a/z(y).png": "",
			},
			want: map[string]Why{"a/z(y).png": Nobody},
		},
		"python": {
			files: map[string]string{
				"pyproject.toml": "[project]\nname='x'\n[project.scripts]\nx='app.main:run'", "app/__init__.py": "",
				"app/main.py": "from .db import query\nfrom app.core import (\n  a,\n  b,\n)\n", "app/db/__init__.py": "", "app/db/query.py": "",
				"app/core/a.py": "", "app/core/b.py": "", "app/old.py": "", "app/management/commands/doit.py": "",
			},
			want: map[string]Why{"app/old.py": Nobody},
		},
		"go and rust": {
			files: map[string]string{
				"go.mod": "module example.org/x\n", "main.go": "package main\nimport \"example.org/x/internal/a\"\n",
				"internal/a/a.go": "package a\n", "internal/b/b.go": "package b\n", "internal/b/b_test.go": "package b\nimport \"example.org/x/internal/testdb\"\nimport \"example.org/x/internal/c\"\nimport \"example.org/x/internal/latest\"\nimport \"example.org/x/internal/attestation\"\nimport \"example.org/x/internal/apitest\"\n",
				"internal/testdb/db.go": "package testdb\n", "internal/c/c.go": "package c\n", "internal/latest/l.go": "package latest\n", "internal/attestation/a.go": "package attestation\n", "internal/apitest/a.go": "package apitest\n",
				"r/Cargo.toml": "", "r/src/main.rs": "mod used;\n", "r/src/used.rs": "", "r/src/lost.rs": "", "r/src/bin/tool.rs": "",
			},
			want: map[string]Why{"internal/b/b.go": Nobody, "internal/c/c.go": NotCode, "internal/latest/l.go": NotCode, "internal/attestation/a.go": NotCode, "r/src/lost.rs": Nobody},
		},
		"rust modules of a test": {
			files: map[string]string{
				"Cargo.toml": "", "src/main.rs": "mod a;\n#[cfg(test)]\n#[path = \"main_tests.rs\"]\nmod tests;\n", "src/a.rs": "", "README.md": "src/order.rs src/lost.rs\n",
				"src/main_tests.rs": "#[path = \"order.rs\"]\nmod by_order;\nmod helpers;\nmod more;\n", "src/order.rs": "", "src/helpers.rs": "mod deep;\n", "src/helpers/deep.rs": "", "src/main_tests/more.rs": "", "src/lost.rs": "",
			},
			want: map[string]Why{"src/lost.rs": NotCode},
		},
		"rust tests that load a real module, or one with the name of a lost file": {
			files: map[string]string{
				"Cargo.toml": "", "src/main.rs": "mod a;\n#[cfg(test)]\nmod a_tests;\n", "src/a.rs": "const Q: &str = include_str!(\"q.sql\");\n", "src/q.sql": "",
				"src/a_tests.rs": "#[path = \"a.rs\"]\nmod again;\nmod real;\n#[cfg_attr(test, path = \"cfg.rs\")]\n#[cfg(test)]\npub(crate) mod by_cfg;\n// #[path = \"said.rs\"]\nmod inner {\n    #[path = \"helper.rs\"]\n    mod h;\n}\n", "src/a_tests/real.rs": "", "src/real.rs": "",
				"src/said.rs": "", "src/helper.rs": "", "src/cfg.rs": "",
			},
			want: map[string]Why{"src/real.rs": NotCode, "src/said.rs": NotCode, "src/helper.rs": NotCode},
		},
		"convex by name": {
			files: map[string]string{
				"package.json": `{"main":"bin/run.mjs"}`, "bin/run.mjs": "await client.mutation(\"seed:start\", {}); call('admin/tools:wipe'); go(`http:x`)",
				"e2e/a.test.mjs": "call('fixtures:fill')", "convex/fixtures.ts": "",
				"convex/seed.ts": "", "convex/admin/tools.ts": "", "convex/old.ts": "", "convex/schema.ts": "", "convex/http.ts": "", "seed.ts": "",
			},
			want: map[string]Why{"convex/old.ts": Nobody, "seed.ts": Nobody, "convex/fixtures.ts": NotCode},
		},
		"the links of a list of tasks": {
			files: map[string]string{
				"README.md": "", "src/old.sh": "", "docs/a.md": "", "docs/b.md": "", "docs/c.md": "", "docs/said.md": "", "docs/past.md": "",
				"docs/TASK_TODO.md": "- [ ] [a](a.md#part) [s](../src/old.sh), and take out said.md\n\n[b]: ./b.md\n", "docs/TASK_COMPLETED/2701.md": "[p](../past.md)", "x.test.ts": "'docs/c.md'",
			},
			want: map[string]Why{"src/old.sh": Nobody, "docs/said.md": Nobody, "docs/past.md": Nobody, "docs/c.md": NotCode},
		},
		"swift": {
			files: map[string]string{
				"Package.swift": "", "Sources/App.swift": "@main struct App { let v = Home() }",
				"Sources/Home.swift": "struct Home {}", "Sources/Old.swift": "struct OldScreen {}",
			},
			want: map[string]Why{"Sources/Old.swift": Nobody},
		},
		"go embed": {
			files: map[string]string{
				"go.mod": "module x", "main.go": "package main\n\nimport _ \"x/ui\"\n\n//go:embed schema.sql \"seed data.json\"\nvar f embed.FS\n",
				"schema.sql": "", "seed data.json": "", "other.sql": "",
				"ui/ui.go":          "package ui\n\n//go:embed web\n//go:embed tpl/*.html all:raw\nvar f embed.FS\n",
				"ui/web/index.html": "", "ui/web/js/app.js": "", "ui/web/_draft.html": "", "ui/tpl/a.html": "", "ui/tpl/b.txt": "", "ui/raw/_c.html": "",
				"dead/dead.go": "package dead\n\n//go:embed page.html web\nvar s string\n", "dead/page.html": "", "dead/web/x.html": "",
			},
			want: map[string]Why{"other.sql": Nobody, "ui/web/_draft.html": Nobody, "ui/tpl/b.txt": Nobody, "dead/dead.go": Nobody, "dead/page.html": OnlyHere, "dead/web/x.html": OnlyHere},
		},
	} {
		t.Run(name, func(t *testing.T) {
			got := map[string]Why{}
			for _, o := range Orphans(repo(t, c.files), c.keep).Orphans {
				got[o.File] = o.Why
			}
			for f, why := range c.want {
				if w, ok := got[f]; !ok || w != why {
					t.Errorf("%s: want reason %d, got %d (listed: %v)", f, why, w, ok)
				}
				delete(got, f)
			}
			if len(got) > 0 {
				t.Errorf("used files in the list: %v", got)
			}
		})
	}
}

func TestDocsWrittenAsCode(t *testing.T) {
	tr := repo(t, map[string]string{
		"convex/_generated/dataModel.d.ts": "", "src/lib/money.ts": "", "internal/job/job.go": "package job\n\nfunc Classify() {}\n",
		"README.md": "`convex/_generated/dataModel` `src/lib/money` `internal/job.Classify` `internal/job.Classify.String`\n`src/lib/mony` `internal/job.Clasify` `internal/work.Classify` `internal/job.go`\n[a link needs the name of the file](src/lib/money)",
	})
	var got []string
	broken, _ := Docs(tr)
	for _, b := range broken {
		got = append(got, b.Target)
		if b.Kind != Link && tr.Had(b) {
			t.Errorf("%s: missing, and Had says it is there", b.Target)
		}
	}
	if want := []string{"src/lib/mony", "internal/job.Clasify", "internal/work.Classify", "internal/job.go", "src/lib/money"}; !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
	if !tr.Had(Broken{File: "README.md", Kind: Path, Target: "internal/job.Classify"}) {
		t.Error("Had does not know a Go name")
	}
}

func TestDocsThatDenyACommand(t *testing.T) {
	for text, want := range map[string]int{
		"Sin `npm run x`": 0, "No uses `npm run x`.": 0, "Starts without `npm run x`": 0, "**Do not run** `npm run x`": 0, "There is no `make x`": 0, "Don't use `make x`": 0,
		"Run `npm run x`": 1, "Do not forget to run `npm run x`": 1, "No olvides correr `npm run x`": 1, "No. Run `npm run x`": 1, "Not only `npm run x`": 1,
		"There is no config: run `npm run x`": 1, "Sin `npm run x`, usa `npm run y`": 1, "Kino `npm run x`": 1,
		"Commands without Docker include `npm run x`": 1, "Don't expect `npm run x` to build the app": 1, "No need to run `npm run x`": 0, "Ya no hace falta correr `npm run x`": 0,
	} {
		broken, _ := Docs(repo(t, map[string]string{"package.json": `{"scripts":{"dev":"x"}}`, "Makefile": "up:\n", "README.md": text}))
		if len(broken) != want {
			t.Errorf("%q: %v", text, broken)
		}
	}
}

func TestDocs(t *testing.T) {
	tr := repo(t, map[string]string{
		"package.json": `{"scripts":{"dev":"x"}}`, "Makefile": "up down: x\n\techo\n", "src/a.ts": "", "docs/Guide.md": "", "docs/f(x).md": "", "docs/g[1].md": "", "docs/h i.md": "",
		"README.md": strings.Join([]string{
			"[ok](docs/Guide.md#top) [web](https://x.org/a.md) [gone](docs/GONE.md) [case](docs/guide.md)",
			"`npm run dev` `npm run nope` `make up` `make nope` `src/a.ts` `src/b.ts` `other/x.ts`",
			"[a](docs/f%28x%29.md) [b](docs/f(x).md) [c](docs/g%5B1%5D.md) [d](<docs/h i.md>) [e](docs/h%20i.md \"title\")",
			"````", "```", "[in code](nope.md)", "```", "[in code](nope.md)", "````", "`[span](nope.md)`",
		}, "\n"),
		"docs/JOURNAL/2611.md":   "[old](gone.md)",
		"docs/RESEARCH/study.md": "`src/theirs.ts` [gone](gone.md) [code as it was](../../src/old.ts)",
		".gitignore":             "target/\n*.log\n",
		"docs/BUILD.md":          "`src/target/x` `src/target` `src/run.log`",
	})
	var got []string
	broken, seen := Docs(tr)
	broken = tr.Unbuilt(broken)
	for _, b := range broken {
		got = append(got, b.Kind.String()+" "+b.File+" "+b.Target)
	}
	want := []string{"link README.md docs/GONE.md", "link README.md docs/guide.md", "command README.md npm run nope", "command README.md make nope",
		"path README.md src/b.ts", "link docs/RESEARCH/study.md gone.md"}
	for _, kind := range []Kind{Command, Path} {
		if repo(t, map[string]string{"a.md": ""}).Had(Broken{Kind: kind, Target: "npm run dev"}) {
			t.Errorf("an empty repo had a %s", kind)
		}
	}
	if !tr.Had(Broken{Kind: Command, Target: "make up"}) || tr.Had(Broken{Kind: Command, Target: "make nope"}) {
		t.Error("Had does not know the make targets")
	}
	if !tr.Had(Broken{File: "docs/x.md", Kind: Path, Target: "Guide.md"}) || tr.Had(Broken{File: "x.md", Kind: Path, Target: "Guide.md"}) {
		t.Error("Had does not start a path at its doc")
	}
	if want := (Seen{Docs: 7, Of: [3]int{Link: 9, Path: 5, Command: 4}}); seen != want {
		t.Errorf("seen %+v, want %+v", seen, want)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// git check-ignore stops at the first path behind a link and answers for none.
func TestUnbuiltWithAPathBehindALink(t *testing.T) {
	tr := repo(t, map[string]string{".gitignore": "target/\n", "agents/a.md": "a", "README.md": "`src/target` `linked/skills/gone`\n", "src/a.ts": "a"})
	if err := os.Symlink(filepath.Join(tr.root, "agents"), filepath.Join(tr.root, "linked")); err != nil {
		t.Fatal(err)
	}
	left := tr.Unbuilt([]Broken{{Kind: Path, Target: "src/target"}, {Kind: Path, Target: "linked/skills/gone"}})
	if len(left) != 1 || left[0].Target != "linked/skills/gone" {
		t.Errorf("%v", left)
	}
}
