package doctor

import (
	"fmt"
	"slices"
	"testing"
)

func many(n int, pattern string) (files []string) {
	for i := range n {
		files = append(files, fmt.Sprintf(pattern, i))
	}
	return files
}

func TestPlants(t *testing.T) {
	for name, c := range map[string]struct {
		files, whens []string
		want         []plant
	}{
		"one project": {
			files: append(many(30, "src/ui/%d.tsx"), "install.sh", "scripts/a.sh", "scripts/b.sh", "scripts/seed.ts", "Package.swift", "internal/testdata/x.go",
				".github/x.sh", "src/a.test.ts", "tool.py", "ios/Pods/x.swift", "src/a.astro", "cmd/main.go", "internal/a.go", "internal/b.go", "internal/c.go", "internal/d.go"),
			want: []plant{
				{".astro", "src", 1, false}, // one file, but of the main language
				{".tsx", "src/ui", 30, false},
				{".ts", "scripts", 1, true}, // helpers a lint may leave out, but it has to say so
				{".py", ".", 1, true},
				{".go", "internal", 5, false},
				{".sh", "scripts", 3, true},
			},
		},
		"packages": {
			files: append(append(many(40, "web/src/%d.tsx"), many(5, "admin/%d.tsx")...), "api/a.go", "api/b.go", "api/Tests/c.go", "tools/x.ts", "run.sh"),
			whens: []string{"web/**", "admin/**", "api/"},
			want: []plant{
				{".ts", "tools", 1, true},
				{".sh", ".", 1, true},
				{".tsx", "admin", 5, false},
				{".go", "api", 2, false},
				{".tsx", "web/src", 40, false},
			},
		},
		"scripts of a language with no probe": {
			files: append(many(20, "src/%d.rs"), "a.sh"),
			want:  []plant{{".sh", ".", 1, true}},
		},
		"only helpers": {
			files: append(many(3, "scripts/%d.mjs"), "src/a.ts", "eslint.config.js", "tests/b.mjs", "tests/c.ts"),
			want:  []plant{{".ts", "src", 1, false}, {".mjs", "scripts", 4, true}},
		},
		"patterns that overlap": {
			files: []string{"api/src/a.go", "go.mod"},
			whens: []string{"api/**", "api/src/**"},
			want:  []plant{{".go", "api/src", 1, false}},
		},
		"mostly tests": {
			files: append(many(10, "tests/t%d.go"), "src/main.go"),
			want:  []plant{{".go", "src", 1, false}},
		},
		"shell": {
			files: append(many(20, "lib/%d.sh"), many(5, "tools/%d.py")...),
			want:  []plant{{".py", "tools", 5, false}, {".sh", "lib", 20, false}},
		},
	} {
		if got := plants(c.files, c.whens); !slices.Equal(got, c.want) {
			t.Errorf("%s\ngot  %v\nwant %v", name, got, c.want)
		}
	}
}
