package rules

import (
	"os"
	"regexp"
	"slices"
	"testing"
)

func TestKindsHasEveryKind(t *testing.T) {
	named := regexp.MustCompile(`(?:emit\(|Lowered\{|append\(kinds, )"([a-z-]+)"`)
	n := 0
	for _, f := range []string{"bar.go", "branch.go"} {
		text, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range named.FindAllStringSubmatch(string(text), -1) {
			if n++; !slices.Contains(allowKinds, m[1]) {
				t.Errorf("%s finds %q and allowKinds does not have it", f, m[1])
			}
		}
	}
	if n < 10 {
		t.Errorf("read only %d kinds: the pattern no longer sees them", n)
	}
}
