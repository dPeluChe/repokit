package rules

import (
	"bytes"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/dPeluChe/repokit/internal/gitx"
)

// A comment inside says why, so only a block with nothing in it counts. In Python, naming the
// error is saying which one can be ignored.
var (
	emptyCatch  = regexp.MustCompile(`\bcatch\s*(\([^)]*\)\s*)?\{\s*\}|\.catch\(\s*(async\s*)?(\([^)]*\)|\w+)\s*=>\s*\{\s*\}\s*\)`)
	emptyExcept = regexp.MustCompile(`(?m)^[ \t]*except\b[ \t]*(\(?[^:#\n]*\b(Base)?Exception\b[^:#\n]*)?:[ \t]*(\n[ \t]*)?(pass|\.\.\.)[ \t]*$`)
	compiled    = regexp.MustCompile(`(^|/)(public|static|dist|build|vendor|assets)/.*\.js$`)
	// what may fail with nothing to do about it: browser storage, and cleaning up
	harmless = regexp.MustCompile(`(?i)\b(local|session)Storage\b|removeItem|\bos\.remove\(|\brmtree\(|\b(unlink|rm|rmdir|close|kill|abort|dispose|destroy|disconnect|terminate|cancel|stop)(Sync|All|Recursive)?\(`)
	try      = regexp.MustCompile(`\btry\b`)
	catches  = regexp.MustCompile(`(?i)\.([cm]?[jt]sx?|vue|svelte|astro|java|kt|kts|cs|swift|dart|php|scala|groovy)$`)
)

// swallows is what to look for in a file, or nil.
func swallows(file string) *regexp.Regexp {
	switch {
	case testPath.MatchString(file) || notCode.MatchString(file) || compiled.MatchString(file):
		return nil
	case path.Ext(file) == ".py":
		return emptyExcept
	case catches.MatchString(file):
		return emptyCatch
	}
	return nil
}

// Swallowed lists the errors that the change since fork catches and says nothing about. Moving
// one to another file is not adding it.
func Swallowed(root, fork, diff string, files []string) ([]string, error) {
	files = slices.DeleteFunc(slices.Clone(files), func(f string) bool { return swallows(f) == nil || strings.Contains(f, "\n") })
	if len(files) == 0 {
		return nil, nil
	}
	specs := make([]string, len(files))
	for i, f := range files {
		specs[i] = fork + ":" + f
	}
	before, err := gitx.Blobs(root, specs)
	if err != nil {
		return nil, err
	}
	fresh := addedLines(diff)
	more := 0
	var out []string
	for _, f := range files {
		b, _ := os.ReadFile(filepath.Join(root, f)) // a deleted file has none
		now := silent(f, b)
		more += len(now) - len(silent(f, []byte(before[fork+":"+f])))
		for _, at := range now {
			first := 1 + strings.Count(string(b[:at[0]]), "\n")
			last := first + strings.Count(string(b[at[0]:at[1]]), "\n")
			if slices.ContainsFunc(fresh[f], func(l [2]int) bool { return l[0] <= last && first <= l[1] }) {
				out = append(out, fmt.Sprintf("%s:%d  %s", f, first, strings.Join(strings.Fields(string(b[at[0]:at[1]])), " ")))
			}
		}
	}
	if more <= 0 {
		return nil, nil
	}
	return out, nil
}

// silent are the places of a file where an error ends with no one told.
func silent(file string, b []byte) [][]int {
	return slices.DeleteFunc(swallows(file).FindAllIndex(b, -1), func(at []int) bool { return harmless.Match(tried(b, at)) })
}

// tried is the code whose error is caught: back to its `try`, or the chain of a `.catch(`.
func tried(b []byte, at []int) []byte {
	if tries := try.FindAllIndex(b[:at[0]], -1); b[at[0]] != '.' && len(tries) > 0 {
		return b[tries[len(tries)-1][0]:at[0]]
	}
	from := at[0]
	for {
		line := bytes.LastIndexByte(b[:from], '\n') + 1
		if line == 0 || !bytes.HasPrefix(bytes.TrimLeft(b[line:], " \t"), []byte(".")) {
			return b[line:at[0]]
		}
		from = line - 1
	}
}
