package rules

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Lowered is one way a change makes a check weaker.
type Lowered struct {
	Kind, File, Text string
	Line             int
}

func (l Lowered) String() string {
	at := l.File
	if l.Line > 0 {
		at += ":" + strconv.Itoa(l.Line)
	}
	return fmt.Sprintf("%s  %s  %s", at, l.Kind, l.Text)
}

// Reasoned suppressions are listed for the reviewer and never block.
const Reasoned = "suppression-reasoned"

// checkFile is the config of a check, by its name.
const checkFile = `eslint|jest|vitest|vite|tsconfig|pyproject|setup\.cfg|nycrc|codecov|coveragerc|package\.json|Makefile`

var (
	testPath = regexp.MustCompile(`(^|/)(__tests__|tests?|spec|e2e)/|\.(test|spec)\.[a-z]+$|_test\.(go|py|rs)$|(^|/)test_[^/]*\.py$|(^|/)\w*Tests?/|Tests?\.(swift|kt|java|cs)$`)
	// where a vague name, as in max or limit, is about code: any other .yml has max_tokens or mem_limit
	limitPath = regexp.MustCompile(checkFile + `|pre-commit|gitlab-ci|circleci|buildkite|-pipelines|lefthook|coverage|golangci|swiftlint|clippy|ruff|rubocop|detekt|tarpaulin|repokit|(^|/)\.github/`)
	docPath   = regexp.MustCompile(`\.(md|mdx|markdown|rst|adoc|txt)$`)
	gatePath  = regexp.MustCompile(checkFile + `|\.ya?ml$|\.toml$`)
	shPath    = regexp.MustCompile(`\.(sh|bash)$`)
	tsPath    = regexp.MustCompile(`\.tsx?$`)

	suppress = regexp.MustCompile(`eslint-disable|@ts-ignore|@ts-nocheck|@ts-expect-error|# *noqa|# *type: *ignore|#!?\[allow\(|// *nolint|@SuppressWarnings|pylint: *disable|rubocop: *disable|swiftlint:disable|biome-ignore|istanbul ignore|c8 ignore|pragma: no cover|shellcheck disable=`)
	reason   = regexp.MustCompile(` -- \S|reason:\s*\S|biome-ignore [^:]+: \S|// *nolint:\S+ // *\S|disable=[A-Z0-9,]+\s+#\s*\S|noqa: *[A-Z]+[0-9]+[A-Z0-9, ]*(\s{2,}|\s+[#-]+\s*)\S|#!?\[allow\(.*\)\]\s*//\s*\S`)
	anyType  = regexp.MustCompile(`:\s*any\b|\bas any\b|<any>|any\[\]`)
	comment  = regexp.MustCompile(`(^|\s)//.*$|^\s*/?\*.*$`)
	jsPath   = regexp.MustCompile(`\.[cm]?[jt]sx?$`)
	skipJS   = regexp.MustCompile(`(^|[^\w.])(xit|xdescribe|xtest|fit|fdescribe)\(|\btest\.todo\(`)
	skipGo   = regexp.MustCompile(`\bt\.Skip\(`)
	// named, because .skip( alone is also a page of a query or of a stream
	skipAny   = regexp.MustCompile(`(^|[^\w.])(describe|it|test|context|suite)(\.(describe|concurrent|sequential|serial|parallel))*\.(skip|only)(\.each)?\(|@pytest\.mark\.(skip|xfail)|@unittest\.skip|#\[ignore\]|@Disabled`)
	assertion = regexp.MustCompile(`expect\(|assert|\.should|t\.(Error|Fatal)|require\.`)
	loosened  = regexp.MustCompile(`"(strict|noImplicitAny|strictNullChecks)"\s*:\s*false`)
	softGate  = regexp.MustCompile(`continue-on-error:\s*true|(lint|test|check|tsc|mypy|ruff|clippy|vet|audit|build)\b.*\|\| *true|--passWithNoTests|--max-warnings[= ]*-1`)
	skipHook  = regexp.MustCompile(`--no-verify|LEFTHOOK=0|HUSKY=0|hooksPath[= ]+/dev/null`)
	zeroWarn  = regexp.MustCompile(`--max-warnings[= ]*0`)

	number     = regexp.MustCompile(`[0-9]+(\.[0-9]+)?`)
	version    = regexp.MustCompile(`[0-9]+\.[0-9]+\.[0-9]|[<>~=!]= ?[0-9]|["'@][~^<>=v]+ ?[0-9]`) // of a dependency: express-rate-limit is no limit
	keyNoise   = regexp.MustCompile(`[\s"':=,{\[-]+`)
	codeLimit  = regexp.MustCompile(`(?i)coverage|min[_ -]?cov|fail[_ -]?under|max[_ -]?warnings|complexity|file_lines`)
	lowerIsBar = regexp.MustCompile(`(?i)max|limit|budget|cap|complexity|depth|warnings|file_lines`)
	upperIsBar = regexp.MustCompile(`(?i)lines|branches|functions|statements|coverage|threshold|min[_ -]?cov|pass[_ -]?rate|score|fail[_ -]?under`)
	lintRule   = regexp.MustCompile(`["']?([@A-Za-z0-9/_-]+)["']?\s*:\s*\[?\s*["']?(error|warn|off)["']?\s*(?:[,\]}]|$)`)
	lintNumber = regexp.MustCompile(`["']?([@A-Za-z0-9/_-]+)["']?\s*:\s*\[?\s*["']?([012])["']?\s*([,\]].*)?$`) // { workers: 2 } is no rule
)

const lostAssertions = 3 // fewer is a refactor

// Bar reads a -U0 diff of root for the quiet ways a check gets weaker.
func Bar(root, diff string) []Lowered {
	b := bar{was: map[string]int{}, asserts: newTally()}
	known := map[string]bool{}
	b.asserts.shared = func(f string) bool {
		if _, ok := known[f]; !ok {
			known[f] = sharedByTests(root, f)
		}
		return known[f]
	}
	b.endHunk()
	old, from := "", ""
	for l := range diffLines(diff) {
		switch {
		case l.Sign == '@':
			b.endHunk()
			b.line, b.top = l.Line, l.Line
		case l.Sign != 0 && b.file == "": // a doc
		case l.Sign == '-':
			b.removed(l.Text)
		case l.Sign == '+':
			b.line = l.Line
			b.added(l.Text)
		case strings.HasPrefix(l.Text, "--- "):
			old = headName(l.Text)
		case strings.HasPrefix(l.Text, "+++ "):
			b.endHunk()
			b.open(headName(l.Text), old)
		case strings.HasPrefix(l.Text, "rename from "):
			from = strings.TrimPrefix(l.Text, "rename from ")
		case strings.HasPrefix(l.Text, "rename to "):
			if to := strings.TrimPrefix(l.Text, "rename to "); testPath.MatchString(from) && !testPath.MatchString(to) {
				b.found = append(b.found, Lowered{"test-deleted", from, "renamed to " + to + ", which does not look like a test", 0})
			}
		}
	}
	b.endHunk()
	b.found = slices.DeleteFunc(b.found, func(l Lowered) bool { // the same line in another place is not a new one
		b.was[l.Kind+l.Text]--
		return b.was[l.Kind+l.Text] >= 0
	})
	for f, n := range b.asserts.perFile() {
		if n >= lostAssertions && !b.asserts.gone[f] {
			b.found = append(b.found, Lowered{"assertions-lost", f, fmt.Sprintf("%d assertion lines fewer", n), 0})
		}
	}
	slices.SortFunc(b.found, func(x, y Lowered) int {
		return cmp.Or(cmp.Compare(x.File, y.File), cmp.Compare(x.Line, y.Line), cmp.Compare(x.Kind, y.Kind))
	})
	return b.found
}

type bar struct {
	found             []Lowered
	file              string
	line, top         int
	gate, test, doc   bool
	limits            bool // its numbers are the limits of a check
	numbers           map[string]float64
	levels            []ruleLevel // of the removed lines
	warnGone, warnNew bool
	was               map[string]int // what the removed lines already did to get past a check
	asserts           tally
}

func (b *bar) open(file, old string) {
	gone := file == ""
	b.file = file
	if gone {
		b.file = old
	}
	b.gate, b.test, b.doc = gatePath.MatchString(b.file), testPath.MatchString(b.file), docPath.MatchString(b.file)
	b.limits = limitPath.MatchString(b.file)
	if gone && b.test { // also when its tests moved: no list of ways to declare a test is complete
		b.asserts.gone[old] = true
		b.found = append(b.found, Lowered{"test-deleted", old, "the whole test file is gone", 0})
	}
	if b.doc && !b.gate {
		b.file = ""
	}
	b.gate = b.gate && !gone
}

// Pairs live inside one hunk: the same key in another block is another setting.
func (b *bar) endHunk() {
	if b.warnGone && !b.warnNew {
		b.found = append(b.found, Lowered{"gate-softened", b.file, "--max-warnings 0 removed", b.top})
	}
	b.numbers, b.levels, b.warnGone, b.warnNew = map[string]float64{}, nil, false, false
}

func (b *bar) emit(kind, text string) {
	b.found = append(b.found, Lowered{kind, b.file, short(text), b.line})
}

func short(text string) string {
	text = strings.TrimSpace(text)
	if r := []rune(text); len(r) > 120 {
		text = string(r[:120]) + "..."
	}
	return text
}

func (b *bar) removed(s string) {
	if b.gate {
		if k, v, _ := threshold(s); k != "" && (b.limits || codeLimit.MatchString(k)) {
			b.numbers[k] = v
		}
		b.levels = append(b.levels, levels(s)...)
		b.warnGone = b.warnGone || zeroWarn.MatchString(s)
	}
	for _, kind := range b.hushes(s) {
		b.was[kind+short(s)]++
	}
	if b.test && assertion.MatchString(s) {
		b.asserts.add(b.file, s, 1)
	}
}

// hushes is what a line does to get past a check.
func (b *bar) hushes(s string) (kinds []string) {
	if suppress.MatchString(s) {
		if reason.MatchString(s) {
			kinds = append(kinds, Reasoned)
		} else {
			kinds = append(kinds, "suppression")
		}
	}
	live := comment.ReplaceAllString(s, "")
	if tsPath.MatchString(b.file) && !strings.HasSuffix(b.file, ".d.ts") && anyType.MatchString(live) {
		kinds = append(kinds, "any")
	}
	if path.Ext(b.file) == ".py" && strings.HasPrefix(strings.TrimSpace(s), "#") {
		live = ""
	}
	if b.test && (jsPath.MatchString(b.file) && skipJS.MatchString(live) || skipGo.MatchString(live)) || skipAny.MatchString(live) {
		kinds = append(kinds, "test-skipped")
	}
	return kinds
}

func (b *bar) added(s string) {
	for _, kind := range b.hushes(s) {
		b.emit(kind, s)
	}
	if b.test && assertion.MatchString(s) {
		b.asserts.add(b.file, s, -1)
	}
	if b.gate {
		if k, v, higher := threshold(s); k != "" {
			if was, ok := b.numbers[k]; ok && (higher && v < was || !higher && v > was) {
				b.emit("threshold", fmt.Sprintf("%s (was %v)", strings.TrimSpace(s), was))
			}
		}
		b.weakened(s)
		if loosened.MatchString(s) {
			b.emit("loosened", s)
		}
		b.warnNew = b.warnNew || zeroWarn.MatchString(s)
	}
	// `|| true` is normal inside a script; it softens a check only in CI and task configs
	if b.gate && softGate.MatchString(s) || (b.gate || shPath.MatchString(b.file)) && skipHook.MatchString(s) {
		b.emit("gate-softened", s)
	}
}

// tally is how many fewer there are of each line in each file.
type tally struct {
	lines map[string]map[string]int
	gone  map[string]bool // the deleted files
	// shared is true for a file with what several tests use and no test of its own
	shared func(file string) bool
}

func newTally() tally {
	return tally{map[string]map[string]int{}, map[string]bool{}, func(string) bool { return false }}
}

// A file that may have a test is not one that the others share: neither by the names that the runners look for, nor by
// what it holds.
var (
	anyTest   = regexp.MustCompile("(?m)(?:^|[^.\\w])(?:it|test|describe|suite|context|specify|[A-Z]\\w*\\.(?:test|module))(?:\\.\\w+)*(?:\\(|\\.each`)|#\\[[\\w:]*test|\\brstest\\b|\\bproptest!|\\bdef test|\\bclass \\w*Test|\\bfunc (?:\\(\\w+ \\*?\\w+\\) )?(?:[Tt]est|Fuzz|Example)|@(?:\\w*Test\\b|test )|\\[(?:Fact|Theory|Test)")
	namedTest = regexp.MustCompile(`(^|/)__tests__/|[._-](test|spec)\.\w+$|(^|/)test_[^/]*\.py$|Tests?\.(swift|kt|java|cs)$|(^|/)tests/[^/]+\.rs$|\.bats$`)
)

func sharedByTests(root, file string) bool {
	if !testPath.MatchString(file) || namedTest.MatchString(file) || testCase[path.Ext(file)] == nil && !jsPath.MatchString(file) {
		return false
	}
	b, err := os.ReadFile(filepath.Join(root, file))
	return err == nil && !anyTest.Match(b)
}

func (t tally) add(file, line string, fewer int) {
	line = strings.TrimSpace(line)
	if t.lines[line] == nil {
		t.lines[line] = map[string]int{}
	}
	t.lines[line][file] += fewer
}

// perFile leaves out the lines that only moved to another file: file-size asks for that split.
// With fewer copies than losses, the files that are gone take them first and the one that lost most
// takes them last: that is the one to name. A copy that goes to what the tests share stands for one in each of them.
func (t tally) perFile() map[string]int {
	lost := t.sum()
	for f := range t.gone {
		lost[f] -= math.MaxInt32 // before every other file
	}
	order := func(x, y string) int { return cmp.Or(cmp.Compare(lost[x], lost[y]), cmp.Compare(x, y)) }
	for _, in := range t.lines {
		files := slices.SortedFunc(maps.Keys(in), order)
		shared := 0 // copies in what the tests share
		for f, n := range in {
			if n < 0 && len(in) > 1 && t.shared(f) {
				shared -= n
				in[f] = 0
			}
		}
		for _, from := range files {
			in[from] -= max(0, min(in[from], shared))
			for _, to := range files {
				if n := min(in[from], -in[to]); n > 0 {
					in[from] -= n
					in[to] += n
				}
			}
		}
	}
	return t.sum()
}

func (t tally) sum() map[string]int {
	all := map[string]int{}
	for _, in := range t.lines {
		for f, n := range in {
			all[f] += n
		}
	}
	return all
}

// Only named thresholds compare: a port or a timeout going down is not a lower bar.
func threshold(s string) (key string, value float64, higherIsStricter bool) {
	at := number.FindStringIndex(s)
	if at == nil {
		return "", 0, false
	}
	if v := version.FindStringIndex(s); v != nil && v[0] <= at[0] { // one later in the line is of something else
		return "", 0, false
	}
	key = strings.TrimSpace(keyNoise.ReplaceAllString(s[:at[0]], " "))
	value, _ = strconv.ParseFloat(s[at[0]:at[1]], 64)
	switch {
	case lowerIsBar.MatchString(key):
		return key, value, false
	case upperIsBar.MatchString(key):
		return key, value, true
	}
	return "", 0, false
}

type ruleLevel struct {
	rule  string
	level int
}

var levelOf = map[string]int{"error": 2, "2": 2, "warn": 1, "1": 1}

// levels are the lint rules that a line sets.
func levels(s string) (out []ruleLevel) {
	for _, m := range append(lintRule.FindAllStringSubmatch(s, -1), lintNumber.FindAllStringSubmatch(s, 1)...) {
		out = append(out, ruleLevel{m[1], levelOf[m[2]]})
	}
	return out
}

// weakened compares an added line with the removed ones. What stays the same goes first: two blocks of
// one config can set the same rule.
func (b *bar) weakened(s string) {
	if len(b.levels) == 0 {
		return
	}
	now := levels(s)
	var left []ruleLevel
	for _, l := range now {
		if i := slices.Index(b.levels, l); i >= 0 {
			b.levels = slices.Delete(b.levels, i, i+1)
		} else {
			left = append(left, l)
		}
	}
	for _, l := range left {
		i := slices.IndexFunc(b.levels, func(was ruleLevel) bool { return was.rule == l.rule && was.level > l.level })
		if i < 0 {
			continue
		}
		b.levels = slices.Delete(b.levels, i, i+1)
		if len(now) > 1 {
			s = l.rule + " turned down in " + s
		}
		b.emit("rule-weakened", s)
		return
	}
}

// testCase is the line that starts a test in each language.
var testCase = map[string]*regexp.Regexp{
	"js":     regexp.MustCompile("^\\s*(it|test)(\\.(only|skip|todo|fixme|fail|fails|failing|concurrent|sequential|serial))*\\(\\s*['\"`]"),
	".go":    regexp.MustCompile(`^func (\(\w+ \*?\w+\) )?Test([^a-z]\w*)?\(`),
	".py":    regexp.MustCompile(`^\s*(async )?def test_`),
	".rs":    regexp.MustCompile(`^\s*#\[(\w+::)?test\b`),
	".swift": regexp.MustCompile(`\bfunc test\w*\(\s*\)|^\s*@Test\b`),
	".java":  junit,
	".kt":    junit,
	".cs":    regexp.MustCompile(`^\s*\[(Fact|Theory|Test|TestCase|TestMethod)\b`),
	".bats":  regexp.MustCompile(`^@test `),
}

var junit = regexp.MustCompile(`^\s*@(Test|ParameterizedTest|RepeatedTest)\b`)

// testStart is nil for a file with no tests, or in a language we do not know.
func testStart(file string) *regexp.Regexp {
	if !testPath.MatchString(file) {
		return nil
	}
	kind := path.Ext(file)
	if jsPath.MatchString(file) {
		kind = "js"
	}
	return testCase[kind]
}

// FewerTests says when a branch leaves fewer tests than it found, and where they were.
func FewerTests(diff string) (gone int, where []string) {
	starts, file := newTally(), ""
	var start *regexp.Regexp
	for l := range diffLines(diff) {
		switch {
		case l.Sign == 0 && (strings.HasPrefix(l.Text, "--- ") || strings.HasPrefix(l.Text, "+++ ")):
			if name := headName(l.Text); name != "" {
				file, start = name, testStart(name)
			} else if l.Text[0] == '+' {
				starts.gone[file] = true
			}
		case start == nil || !start.MatchString(l.Text):
		case l.Sign == '-':
			starts.add(file, l.Text, 1)
		case l.Sign == '+':
			starts.add(file, l.Text, -1)
		}
	}
	for f, n := range starts.perFile() {
		gone += n
		if n > 0 {
			where = append(where, fmt.Sprintf("%s  %d fewer", f, n))
		}
	}
	slices.Sort(where)
	return gone, where
}
