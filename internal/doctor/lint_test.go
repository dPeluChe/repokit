package doctor

import (
	"fmt"
	"slices"
	"testing"
)

func TestKinds(t *testing.T) {
	files := []string{"install.sh", "scripts/a.sh", "scripts/b.sh", "scripts/seed.ts", "Package.swift", "internal/testdata/x.go", ".github/x.sh", "src/a.test.ts", "tool.py"}
	for i := range 30 {
		files = append(files, fmt.Sprintf("src/ui/%d.tsx", i))
	}
	files = append(files, "src/a.astro", "cmd/main.go", "internal/a.go", "internal/b.go", "internal/c.go")
	want := []kind{
		{".astro", "src", 1, false}, // one file, but of the main language
		{".go", "internal", 4, false},
		{".py", ".", 1, true},
		{".sh", "scripts", 3, true},
		{".tsx", "src/ui", 30, false},
	}
	if got := kinds(files); !slices.Equal(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
}
