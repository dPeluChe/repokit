package rules

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"path"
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

var (
	testPath = regexp.MustCompile(`(^|/)(__tests__|tests?|spec|e2e)/|\.(test|spec)\.[a-z]+$|_test\.(go|py|rs)$|(^|/)test_[^/]*\.py$|(^|/)\w*Tests?/|Tests?\.(swift|kt|java|cs)$`)
	docPath  = regexp.MustCompile(`\.(md|mdx|markdown|rst|adoc|txt)$`)
	gatePath = regexp.MustCompile(`eslint|jest|vitest|vite|tsconfig|pyproject|setup\.cfg|nycrc|codecov|coveragerc|package\.json|Makefile|\.ya?ml$|\.toml$`)
	shPath   = regexp.MustCompile(`\.(sh|bash)$`)
	tsPath   = regexp.MustCompile(`\.tsx?$`)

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
	keyNoise   = regexp.MustCompile(`[\s"':=,{\[-]+`)
	lowerIsBar = regexp.MustCompile(`(?i)max|limit|budget|cap|complexity|depth|warnings|file_lines`)
	upperIsBar = regexp.MustCompile(`(?i)lines|branches|functions|statements|coverage|threshold|min[_ -]?cov|pass[_ -]?rate|score|fail[_ -]?under`)
	lintRule   = regexp.MustCompile(`["']?([@A-Za-z0-9/_-]+)["']?\s*:\s*\[?\s*["']?(error|warn|off|[012])["']?\s*([,\]].*)?$`)
	lintRules  = regexp.MustCompile(`["']?([@A-Za-z0-9/_-]+)["']?\s*:\s*\[?\s*["']?(error|warn|off)["']?\s*(?:[,\]}]|$)`) // several in one line
	hunk       = regexp.MustCompile(`^@@ -\S+ \+(\d+)(?:,(\d+))?`)
)

const lostAssertions = 3 // fewer is a refactor

// Bar reads a -U0 diff for the quiet ways a check gets weaker.
func Bar(diff string) []Lowered {
	b := bar{was: map[string]int{}, asserts: newTally()}
	b.endHunk()
	old := ""
	for l := range strings.SplitSeq(diff, "\n") {
		switch {
		case strings.HasPrefix(l, "--- "):
			old = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(l, "--- "), "a/"), "\t")
		case strings.HasPrefix(l, "+++ "):
			b.endHunk()
			b.open(strings.TrimSuffix(strings.TrimPrefix(l, "+++ "), "\t"), old)
		case strings.HasPrefix(l, "@@"):
			b.endHunk()
			if m := hunk.FindStringSubmatch(l); m != nil {
				b.line, _ = strconv.Atoi(m[1])
				b.top = b.line
			}
		case b.file == "":
		case strings.HasPrefix(l, "-"):
			b.removed(l[1:])
		case strings.HasPrefix(l, "+"):
			b.added(l[1:])
			b.line++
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
	numbers           map[string]float64
	levels            map[string][]int // of the removed lines, by rule
	warnGone, warnNew bool
	was               map[string]int // what the removed lines already did to get past a check
	asserts           tally
}

func (b *bar) open(file, old string) {
	gone := file == "/dev/null"
	b.file = strings.TrimPrefix(file, "b/")
	if gone {
		b.file = old
	}
	b.gate, b.test, b.doc = gatePath.MatchString(b.file), testPath.MatchString(b.file), docPath.MatchString(b.file)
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
	b.numbers, b.levels, b.warnGone, b.warnNew = map[string]float64{}, map[string][]int{}, false, false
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
		if k, v, _ := threshold(s); k != "" {
			b.numbers[k] = v
		}
		for _, l := range levels(s) {
			b.levels[l.rule] = append(b.levels[l.rule], l.level)
		}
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
}

func newTally() tally { return tally{map[string]map[string]int{}, map[string]bool{}} }

func (t tally) add(file, line string, fewer int) {
	line = strings.TrimSpace(line)
	if t.lines[line] == nil {
		t.lines[line] = map[string]int{}
	}
	t.lines[line][file] += fewer
}

// perFile leaves out the lines that only moved to another file: file-size asks for that split.
// With fewer copies than losses, the files that are gone take them first and the one that lost most
// takes them last: that is the one to name.
func (t tally) perFile() map[string]int {
	lost := t.sum()
	for f := range t.gone {
		lost[f] -= math.MaxInt32 // before every other file
	}
	order := func(x, y string) int { return cmp.Or(cmp.Compare(lost[x], lost[y]), cmp.Compare(x, y)) }
	for _, in := range t.lines {
		files := slices.SortedFunc(maps.Keys(in), order)
		for _, from := range files {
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
	found := lintRules.FindAllStringSubmatch(s, -1)
	if m := lintRule.FindStringSubmatch(s); m != nil && len(found) == 0 {
		found = append(found, m)
	}
	for _, m := range found {
		out = append(out, ruleLevel{m[1], levelOf[m[2]]})
	}
	return out
}

// weakened compares an added line with the removed ones. What stays the same goes first: two blocks of
// one config can set the same rule.
func (b *bar) weakened(s string) {
	now := levels(s)
	take := func(l ruleLevel, is func(was int) bool) bool {
		i := slices.IndexFunc(b.levels[l.rule], is)
		if i >= 0 {
			b.levels[l.rule] = slices.Delete(b.levels[l.rule], i, i+1)
		}
		return i >= 0
	}
	left := slices.DeleteFunc(slices.Clone(now), func(l ruleLevel) bool {
		return take(l, func(was int) bool { return was == l.level })
	})
	for _, l := range left {
		if !take(l, func(was int) bool { return was > l.level }) {
			continue
		}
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
	for l := range strings.SplitSeq(diff, "\n") {
		switch {
		case strings.HasPrefix(l, "--- "), strings.HasPrefix(l, "+++ "):
			if name := strings.TrimSuffix(l[4:], "\t"); name != "/dev/null" {
				file = name[min(2, len(name)):] // a/ or b/
				start = testStart(file)
			} else if l[0] == '+' {
				starts.gone[file] = true
			}
		case l == "" || start == nil || !start.MatchString(l[1:]):
		case l[0] == '-':
			starts.add(file, l[1:], 1)
		case l[0] == '+':
			starts.add(file, l[1:], -1)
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
