package report

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Real output of each linter over the same kind of mistakes.
func TestParseRealOutput(t *testing.T) {
	for name, want := range map[string]struct {
		findings, errors int
		first            string
	}{
		"biome":       {3, 0, "src/a.ts:1 lint/correctness/noUnusedVariables: This variable n is unused."},
		"clippy":      {3, 3, "src/main.rs:2 error: unused variable: `x`"},
		"eslint":      {4, 3, "ts/src/pago.js:1 'total' is assigned a value but never used  no-unused-vars"},
		"golangci":    {2, 2, "main.go:9 Error return value of `os.Open` is not checked (errcheck)"},
		"govet":       {1, 1, "main.go:10 fmt.Printf format %d has arg \"s\" of wrong type string"},
		"gotest":      {31, 31, "orders_test.go:6 connect to the test database: dial tcp 127.0.0.1:54710: connect: connection refused"},
		"mypy":        {2, 2, "a.py:5 error: Incompatible return value type (got \"int\", expected \"str\")  [return-value]"},
		"oxlint":      {3, 0, "src/pago.js:1 eslint(no-unused-vars): Variable 'total' is declared but never used. Unused variables should start with a '_'."},
		"pytest":      {3, 2, "tests/test_cart.py:16 test_total: AssertionError: assert 5 == 6"},
		"pytestcov":   {13, 13, "test_a.py:24 ERROR at setup of test_fix: fixture 'nofix' not found"},
		"pytestlong":  {25, 25, "tests/test_import.py:1 ERROR collecting tests/test_import.py: ModuleNotFoundError: No module named 'nope'"},
		"pytestshort": {25, 25, "tests/test_import.py:1 ERROR collecting tests/test_import.py: ModuleNotFoundError: No module named 'nope'"},
		"ruff":        {4, 4, "a.py:1 F401 [*] `os` imported but unused"},
		"ruffc":       {4, 4, "a.py:1 F401 [*] `os` imported but unused"},
		"sh":          {3, 0, "sh/a.sh:3 SC2086 (info): Double quote to prevent globbing and word splitting."},
		"shgcc":       {3, 0, "sh/a.sh:3 note: Double quote to prevent globbing and word splitting. [SC2086]"},
		"swiftc":      {2, 1, "sw/a.swift:2 error: cannot convert return expression of type 'String' to return type 'Int'"},
		"tsc":         {2, 2, "src/a.ts:1 error TS2322: Type 'string' is not assignable to type 'number'."},
		"tscp":        {2, 2, "src/a.ts:1 error TS2322: Type 'string' is not assignable to type 'number'."},
	} {
		b, err := os.ReadFile(filepath.Join("testdata", name+".out"))
		if err != nil {
			t.Fatal(err)
		}
		fs := parse("/repo", string(b))
		errs := 0
		for _, f := range fs {
			errs += 1 - rank(f)
		}
		first := ""
		if len(fs) > 0 {
			first = fs[0].File + ":" + fs[0].Line + " " + fs[0].Msg
		}
		if len(fs) != want.findings || errs != want.errors || first != want.first {
			t.Errorf("%q: {%d, %d, %q},", name, len(fs), errs, first)
		}
	}
}

// pytest lists at the end what failed: each one has to be there with its own reason.
func TestEveryPytestFailureHasItsName(t *testing.T) {
	summary := regexp.MustCompile(`(?m)^(?:FAILED|ERROR) ([^:\s]+)(?:::([^\s\[]+(?:\[.+?\])?))?(?: - (.{1,20}).*)?$`)
	for _, name := range []string{"pytest", "pytestlong", "pytestshort", "pytestnative"} {
		b, err := os.ReadFile(filepath.Join("testdata", name+".out"))
		if err != nil {
			t.Fatal(err)
		}
		fs := parse("/repo", string(b))
		all := summary.FindAllStringSubmatch(string(b), -1)
		if len(all) == 0 {
			t.Errorf("%s: no summary", name)
		}
		for _, m := range all {
			test, why := cmp.Or(strings.ReplaceAll(m[2], "::", "."), m[1])+": ", strings.TrimPrefix(strings.TrimSpace(m[3]), "Failed: ")
			if !slices.ContainsFunc(fs, func(f finding) bool {
				_, reason, ok := strings.Cut(strings.ReplaceAll(f.Msg, "::", "."), test)
				return ok && !f.Warning && (strings.Contains(reason, why) || strings.HasPrefix(why, "File "))
			}) {
				t.Errorf("%s: nothing says %s%s", name, test, why)
			}
		}
	}
}

func TestOnlyWhatFailedIsAFailure(t *testing.T) {
	line := strings.Repeat("=", 35)
	failures := line + " FAILURES " + line + "\n" + strings.Repeat("_", 38) + " a " + strings.Repeat("_", 39) + "\nE   assert 0\na_test.py:2: AssertionError\n"
	captured := "---- Captured stdout call ----\nb.go:3:1: printed\n___ part ___\n=== mine ===\nE   printed\n3 failed in 5s\nb.go:3:1: printed\n"
	for name, c := range map[string]struct{ out, want string }{
		"what it prints":           {failures + captured + "1 failed in 0.10s\nc.go:4:1: after\n", "a: assert 0|after"},
		"a part of a plugin":       {failures + line + " coverage " + line + "\nc.go:4:1: after\n", "a: assert 0|after"},
		"what passing tests print": {line + "= PASSES =" + line + "\n" + captured + "2 passed, 1 error in 61.10s (0:01:01)\nc.go:4:1: after\n", "after"},
		"an exception group": {line + " FAILURES " + line + "\n" + strings.Repeat("_", 38) + " g " + strings.Repeat("_", 39) + "\n  | ExceptionGroup: 1 sub-exception\n  +-+------- 1 -------\n" +
			"    |   File \"/repo/g.py\", line 3, in f\n    | ValueError: inner\n    +-------------\n", "g: ValueError: inner"},
		"totals with subtests": {failures + "1 failed, 1 passed, 2 subtests passed in 0.01s\nc.go:4:1: after\n", "a: assert 0|after"},
		"a conftest that python cannot read": {"ImportError while loading conftest '/repo/conftest.py'.\n  File \"/repo/conftest.py\", line 1\n    def f(:\n          ^\nSyntaxError: invalid syntax\nc.go:4:1: after\n",
			"ImportError while loading conftest: SyntaxError: invalid syntax|after"},
		"a conftest with a group": {"ImportError while loading conftest '/repo/conftest.py'.\n+ Exception Group Traceback (most recent call last):\n  |   File \"/repo/conftest.py\", line 1, in <module>\n" +
			"  | ExceptionGroup: g\n  +-+---- 1 ----\n    | ValueError: one\n    +----\nc.go:4:1: after\n", "ImportError while loading conftest: ExceptionGroup: g|after"},
		"a conftest": {"ImportError while loading conftest '/repo/conftest.py'.\nconftest.py:1: in <module>\n    import x\nE   ModuleNotFoundError: x\nc.go:4:1: after\n", "ImportError while loading conftest: ModuleNotFoundError: x|after"},
	} {
		var got []string
		for _, f := range parse("/repo", c.out) {
			got = append(got, f.Msg)
		}
		if strings.Join(got, "|") != c.want {
			t.Errorf("%s: got %q", name, got)
		}
	}
}

func TestFailureShowsTheTailWhenNothingIsRecognized(t *testing.T) {
	got := Failure("test", "make test", "3s", "/repo", "one\n\x1b[31mpanic: it broke\x1b[0m\n", "repokit run test", "/repo/.git/repokit/test.log")
	want := "FAIL test  3s  (make test)\n  | one\n  | panic: it broke\nRun again: repokit run test\nFull output: /repo/.git/repokit/test.log\n"
	if got != want {
		t.Errorf("got:\n%s", got)
	}
}

func TestFailureSaysARepeatedMessageOnce(t *testing.T) {
	b, err := os.ReadFile("testdata/gotest.out")
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(Failure("test", "go test ./...", "1s", "/repo", string(b), "r", ""), "\n")
	if len(got) != 6 || got[1] != "  30 times  connect to the test database: dial tcp 127.0.0.1:54710: connect: connection refused" ||
		!strings.HasPrefix(got[2], "    orders_test.go:6, orders_test.go:10, ") || !strings.HasSuffix(got[2], " and 10 more") || got[3] != "  orders_test.go:127  total = 4, want 5" {
		t.Errorf("got:\n%s", strings.Join(got, "\n"))
	}
}

func TestAGroupWithNoPlaceComesOnce(t *testing.T) {
	f := finding{Msg: "a: [XPASS(strict)]"}
	if got := repeated([]finding{f, f, f, f}); len(got) != 1 || len(got[0]) != 4 {
		t.Errorf("got %v", got)
	}
}

func TestAFewEqualMessagesHaveAllTheirPlaces(t *testing.T) {
	out := "a.go:1:2: other\n"
	for i := range maxEqual + 1 {
		out += fmt.Sprintf("b.go:%d:1: no server\n", i+1)
	}
	got := Failure("lint", "x", "1s", "/repo", out, "r", "")
	if want := "  4 times  no server\n    b.go:1:1, b.go:2:1, b.go:3:1, b.go:4:1\n  a.go:1:2  other\n"; !strings.Contains(got, want) {
		t.Errorf("got:\n%s", got)
	}
}

func TestFailureIsShort(t *testing.T) {
	var out strings.Builder
	for i := range 500 {
		out.WriteString("src/a.go:" + strings.Repeat("1", i%3+1) + ":" + strings.Repeat("2", i%50+1) + ": undefined: x\n")
	}
	if n := strings.Count(Failure("lint", "x", "1s", "/repo", out.String(), "r", "l"), "\n"); n > maxFindings+4 {
		t.Errorf("%d lines", n)
	}
}

func TestAFailedLinkShowsItsError(t *testing.T) {
	out := "   Compiling a v0.1.0\nerror: linking with `cc` failed: exit status: 1\n  |\n"
	for range 20 {
		out += "  = note:  \"cc\" \"-m64\" \"/tmp/a.o\" \"/tmp/b.o\"\n"
	}
	out += "  = note: cc: unknown option -m64\n" + strings.Repeat("some line\n", 20)
	got := Failure("lint", "cargo clippy", "1s", "/r", out, "x", "")
	if !strings.Contains(got, "| error: linking with") || strings.Contains(got, `"-m64"`) {
		t.Errorf("%s", got)
	}
}
