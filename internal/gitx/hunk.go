package gitx

import (
	"regexp"
	"strconv"
	"strings"
)

var hunk = regexp.MustCompile(`^@@ -\d+(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

// Hunk reads the header of one: how many lines it takes out, how many it adds, and from which line on.
func Hunk(line string) (removed, added, start int, ok bool) {
	if !strings.HasPrefix(line, "@@ ") {
		return 0, 0, 0, false
	}
	m := hunk.FindStringSubmatch(line)
	if m == nil {
		return 0, 0, 0, false
	}
	count := func(s string) int {
		if s == "" {
			return 1
		}
		n, _ := strconv.Atoi(s)
		return n
	}
	return count(m[1]), count(m[3]), count(m[2]), true
}
