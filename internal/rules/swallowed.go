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
)

// A comment inside, on the line or on the one before says why. In Python, naming the error is saying
// which one can be ignored.
var (
	emptyCatch  = regexp.MustCompile(`\bcatch\s*(\([^)]*\)\s*)?\{\s*\}|\.catch\(\s*(async\s*)?(\([^)]*\)|\w+)\s*=>\s*\{\s*\}\s*\)`)
	emptyExcept = regexp.MustCompile(`(?m)^[ \t]*except\b[ \t]*(\(?[^:#\n]*\b(Base)?Exception\b[^:#\n]*)?:[ \t]*(\n[ \t]*)?(pass|\.\.\.)[ \t]*$`)
	suppressed  = regexp.MustCompile(`(?m)^[ \t]*with[ \t]+(contextlib\.)?suppress\([^)\n]*\b(Base)?Exception\b[^)\n]*\):[ \t]*$`)
	// they do something, and it tells nobody
	quiet    = regexp.MustCompile(`\bcatch\s*(\([^)]*\)\s*)?\{\s*(return(\s+(undefined|void 0))?|void\s+\w+)\s*;?\s*\}`)
	dropsIt  = regexp.MustCompile(`\.catch\(\s*(async\s*)?(\([^)]*\)|\w+)\s*=>\s*(undefined|null|void 0|void\s+\w+)\s*\)`)
	noop     = regexp.MustCompile(`\b(?:const|let|var)\s+(\w+)(?:\s*:[^=\n]+)?\s*=\s*(?:async\s*)?(?:\([^)]*\)|\w+)\s*=>\s*\{\s*\}|\bfunction\s+(\w+)\s*\([^)]*\)[^{\n]*\{\s*\}`)
	named    = regexp.MustCompile(`\.catch\(\s*(\w+)\s*\)`)
	returns  = regexp.MustCompile(`\breturn\s+[^;\s}]`)
	onItsOwn = regexp.MustCompile(`(?s)^\s*((await|void)\s+)?[\w$][\w$.]*(\s*[(\[!?].*|\s+\..*)?\s*$`)
	body     = regexp.MustCompile(`\{[^{}]*\}`)
	compiled = regexp.MustCompile(`(^|/)(public|static|dist|build|vendor|assets)/.*\.js$`)
	// what may fail with nothing to do about it: browser storage, and cleaning up
	harmless = regexp.MustCompile(`(?i)\b(local|session)Storage\b|removeItem|\bos\.remove\(|\brmtree\(|\b(unlink|rm|rmdir|close|kill|abort|dispose|destroy|disconnect|terminate|cancel|stop)(Sync|All|Recursive)?\(`)
	try      = regexp.MustCompile(`\btry\b`)
	catches  = regexp.MustCompile(`(?i)\.([cm]?[jt]sx?|vue|svelte|astro|java|kt|kts|cs|swift|dart|php|scala|groovy)$`)
)

// swallows is what finds them in a file, or nil.
func swallows(file string) func([]byte) [][]int {
	switch {
	case testPath.MatchString(file) || notCode.MatchString(file) || compiled.MatchString(file):
		return nil
	case path.Ext(file) == ".py":
		return silentPython
	case path.Ext(file) == ".rs":
		return silentRust
	case catches.MatchString(file):
		return silentCatch
	}
	return nil
}

// Swallowed lists the errors that the change since fork catches and says nothing about. Moving
// one to another file is not adding it.
func Swallowed(root, fork, diff string, files []string) ([]string, error) {
	files, before, err := atFork(root, fork, files, func(f string) bool { return swallows(f) != nil })
	if err != nil || len(files) == 0 {
		return nil, err
	}
	fresh := map[string][]int{}
	for l := range newLines(diff) {
		fresh[l.File] = append(fresh[l.File], l.Line)
	}
	more := 0
	var out []string
	for _, f := range files {
		b, _ := os.ReadFile(filepath.Join(root, f)) // a deleted file has none
		now := swallows(f)(b)
		more += len(now) - len(swallows(f)([]byte(before[f])))
		for _, at := range now {
			first := 1 + strings.Count(string(b[:at[0]]), "\n")
			last := first + strings.Count(string(b[at[0]:at[1]]), "\n")
			if slices.ContainsFunc(fresh[f], func(l int) bool { return first <= l && l <= last }) {
				out = append(out, fmt.Sprintf("%s:%d  %s", f, first, short(strings.Join(strings.Fields(string(b[at[0]:at[1]])), " "))))
			}
		}
	}
	if more <= 0 {
		return nil, nil
	}
	return out, nil
}

func silentCatch(b []byte) (out [][]int) {
	out = emptyCatch.FindAllIndex(b, -1)
	for _, at := range quiet.FindAllIndex(b, -1) {
		if !returns.Match(tried(b, at)) && !returns.Match(rest(b, at[1])) { // then undefined is an answer, and the caller sees it
			out = append(out, at)
		}
	}
	for _, at := range dropsIt.FindAllIndex(b, -1) {
		if alone(b, at) {
			out = append(out, at)
		}
	}
	empty := map[string]bool{}
	for _, m := range noop.FindAllSubmatch(b, -1) {
		empty[string(m[1])+string(m[2])] = true
	}
	for _, at := range named.FindAllSubmatchIndex(b, -1) {
		if empty[string(b[at[2]:at[3]])] {
			out = append(out, at[:2])
		}
	}
	slices.SortFunc(out, func(a, b []int) int { return a[0] - b[0] })
	return slices.DeleteFunc(out, func(at []int) bool {
		code, from := tried(b, at), at[0]
		between := b[bytes.LastIndexByte(b[:from], '\n')+1 : at[1]]
		if b[from] == '.' {
			from -= len(code)      // a chain is one statement: its reason can be before the first line
			for body.Match(code) { // what a callback does, or says, is about something else
				code = body.ReplaceAll(code, nil)
			}
			between = code
		}
		return harmless.Match(code) || said(b, bytes.LastIndexByte(b[:from], '\n')+1, at[1], between, "//")
	})
}

func silentPython(b []byte) [][]int {
	out := slices.DeleteFunc(emptyExcept.FindAllIndex(b, -1), func(at []int) bool {
		return harmless.Match(tried(b, at)) || explained(b, at[0], at[1], "#")
	})
	for _, at := range suppressed.FindAllIndex(b, -1) {
		inside, _, _ := bytes.Cut(bytes.TrimLeft(b[at[1]:], "\r\n"), []byte("\n"))
		if !harmless.Match(inside) && !bytes.HasPrefix(bytes.TrimSpace(inside), []byte("#")) && !explained(b, at[0], at[1], "#") {
			out = append(out, at)
		}
	}
	return out
}

// rest is what comes after i in the same block.
func rest(b []byte, i int) []byte {
	depth := 0
	for end := i; end < len(b); end++ {
		switch b[end] {
		case '{':
			depth++
		case '}':
			if depth--; depth < 0 {
				return b[i:end]
			}
		}
	}
	return b[i:]
}

// alone is a call whose result nobody takes. As a value, `.catch(() => null)` is an answer that the code can look at.
func alone(b []byte, at []int) bool {
	call := tried(b, at)
	if !onItsOwn.Match(call) {
		return false
	}
	before := bytes.TrimRight(b[:at[0]-len(call)], " \t\r\n")
	after := bytes.TrimLeft(b[at[1]:], " \t\r\n")
	return (len(before) == 0 || !bytes.ContainsRune([]byte("=(,[?:&|+>"), rune(before[len(before)-1]))) &&
		(len(after) == 0 || !bytes.ContainsRune([]byte(".,)]?:&|+="), rune(after[0])))
}

// tried is the code whose error is caught: back to its `try`, or the chain of a `.catch(`.
func tried(b []byte, at []int) []byte {
	if b[at[0]] != '.' {
		if tries := try.FindAllIndex(b[:at[0]], -1); len(tries) > 0 {
			return b[tries[len(tries)-1][0]:at[0]]
		}
	}
	// up to the line where the chain starts: over the ones that start with a dot, and over what opened a bracket that
	// is closed below. 200 lines without finding it is a bracket in a text, and then the last line has to do.
	depth, end := 0, at[0]
	for range 200 {
		line := bytes.LastIndexByte(b[:end], '\n') + 1
		for _, c := range b[line:end] {
			switch c {
			case ')', '}', ']':
				depth++
			case '(', '{', '[':
				depth--
			}
		}
		if line == 0 || depth <= 0 && !bytes.HasPrefix(bytes.TrimLeft(b[line:], " \t"), []byte(".")) {
			return b[line:at[0]]
		}
		end = line - 1
	}
	return b[bytes.LastIndexByte(b[:at[0]], '\n')+1 : at[0]]
}
