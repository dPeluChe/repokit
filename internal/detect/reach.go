package detect

import (
	"cmp"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/expand"
	"mvdan.cc/sh/v3/syntax"
)

// call is one command of a shell line, the folder it runs in, whether it comes after a `cd` that only the shell can
// read, and whether it already waits for its turn.
type call struct {
	dir          string
	words        []string
	lost, queued bool
}

var (
	runsNothing = []string{"echo", "printf", "for", "grep", "egrep", "rg", "cat", "ls", "test", "[", "command", "which", "type", "find", "sed", "awk", "head", "tail", "rm", "cp", "mv", "mkdir", "git", "open"}
	noWork      = []string{"echo", "printf", "true", ":", "exit", "cd", "for", "make", "gmake", "set", "export", "mkdir", "rm", "cp", "mv", "test", "[", "trap", "sleep", "command", "which"}
	takesFolder = []string{"--prefix", "-C", "--dir", "--cwd", "--directory", "--project", "--manifest-path", "--package-path"}
	shells      = []string{"sh", "bash", "zsh"}
	nodeRuns    = []string{"npm", "pnpm", "yarn", "bun"}
	dockerTakes = []string{"-H", "--host", "-c", "--context", "-l", "--log-level", "--config", "-f", "--file", "-p", "--project-name", "--profile", "--env-file", "--project-directory", "--ansi", "--progress", "--parallel"}
)

const maxSteps = 2000 // a link to its own folder gives a Makefile that never ends

// Heavy is true for a command that compiles with every core of the machine, also behind a target of make or a
// script of package.json. A linter is not one: it runs on push, and there nobody should wait for the build of another repo.
func Heavy(root, cmd string) bool {
	return slices.ContainsFunc(calls(root, cmd), func(c call) bool { return !c.queued && c.compiles() })
}

// Reaches is true when the command works in that folder or names it, as far as the files say.
func Reaches(root, cmd, dir string) bool {
	name := regexp.MustCompile(`(^|[^A-Za-z0-9])` + regexp.QuoteMeta(dir) + `($|[^A-Za-z0-9])`)
	return slices.ContainsFunc(calls(root, cmd), func(c call) bool {
		return c.words[0] != "echo" && c.words[0] != "printf" && (inside(c.dir, filepath.Join(root, dir)) || slices.ContainsFunc(c.words, name.MatchString))
	})
}

func inside(file, dir string) bool {
	in, err := filepath.Rel(dir, file)
	return err == nil && in != ".." && !strings.HasPrefix(in, "../")
}

// delegates is true for a command that does all its work inside these folders. With some of its own, as a linter that
// also reads another folder, leaving it out loses a check.
func delegates(root, cmd string, dirs []string) (yes bool) {
	// `for d in web api; do cd $d` goes to what the loop names
	named := slices.ContainsFunc(dirs, func(d string) bool { return Reaches(root, cmd, d) })
	for _, c := range calls(root, cmd) {
		if !c.works() || c.lost && named {
			yes = yes || c.lost && named
			continue
		}
		if !slices.ContainsFunc(dirs, func(d string) bool { return c.workedIn(filepath.Join(root, d)) }) {
			return false
		}
		yes = true
	}
	return yes
}

func (c call) works() bool { return !slices.Contains(noWork, filepath.Base(c.words[0])) }

// workedIn also knows the ways to say a folder without a `cd`, as in `npm --prefix web test`.
func (c call) workedIn(dir string) bool {
	if inside(c.dir, dir) {
		return true
	}
	for i, w := range c.words {
		flag, value, _ := strings.Cut(w, "=")
		if slices.Contains(takesFolder, flag) && inside(filepath.Join(c.dir, cmp.Or(value, strings.Join(c.words[i+1:min(i+2, len(c.words))], ""))), dir) {
			return true
		}
	}
	return false
}

// calls are the commands that cmd leads to, each step once.
func calls(root, cmd string) (out []call) {
	type step struct {
		dir, text    string
		lost, queued bool
	}
	seen := map[step]bool{}
	for next := []step{{dir: root, text: cmd}}; len(next) > 0 && len(seen) < maxSteps; next = next[1:] {
		s := next[0]
		if seen[s] {
			continue
		}
		seen[s] = true
		for _, c := range parse(s.dir, s.text) {
			c.lost = c.lost || s.lost
			c.queued = s.queued || filepath.Base(c.words[0]) == "repokit" && len(c.words) > 1 && c.words[1] == "turn"
			out = append(out, c)
			dir, texts := c.leads()
			for _, t := range texts {
				next = append(next, step{dir, t, c.lost, c.queued})
			}
		}
	}
	return out
}

// parse reads the commands of a text and follows its `cd`.
func parse(dir, text string) (out []call) {
	file, err := syntax.NewParser().Parse(strings.NewReader(text), "")
	if err != nil { // a recipe can have what only make reads
		for _, l := range strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune(";&|\n", r) }) {
			if w := strings.Fields(l); len(w) > 0 {
				out = append(out, call{dir: dir, words: w})
			}
		}
		return out
	}
	lost := false
	var walk func(syntax.Node)
	apart := func(list ...*syntax.Stmt) bool { // its `cd` ends with it
		was, wasLost := dir, lost
		for _, s := range list {
			walk(s)
		}
		dir, lost = was, wasLost
		return false
	}
	walk = func(n syntax.Node) {
		syntax.Walk(n, func(n syntax.Node) bool {
			switch n := n.(type) {
			case *syntax.Subshell:
				return apart(n.Stmts...)
			case *syntax.CmdSubst:
				return apart(n.Stmts...)
			case *syntax.ProcSubst:
				return apart(n.Stmts...)
			case *syntax.BinaryCmd:
				if n.Op == syntax.Pipe || n.Op == syntax.PipeAll {
					apart(n.X)
					return apart(n.Y)
				}
			case *syntax.Stmt:
				if n.Background {
					return apart(&syntax.Stmt{Cmd: n.Cmd})
				}
			case *syntax.WordIter:
				out = append(out, call{dir: dir, words: append([]string{"for"}, plain(n.Items)...), lost: lost})
			case *syntax.CallExpr:
				w := plain(n.Args)
				if len(w) == 0 {
					return true
				}
				out = append(out, call{dir: dir, words: w, lost: lost})
				if w[0] != "cd" {
					return true
				}
				if len(w) != 2 || len(n.Args) != 2 || w[1] == "-" || filled(n.Args[1]) {
					lost = true
				} else if dir = filepath.Join(dir, w[1]); filepath.IsAbs(w[1]) {
					dir = w[1]
				}
			}
			return true
		})
	}
	walk(file)
	return out
}

// filled is true for a word that the shell completes, as "$ROOT/web".
func filled(w *syntax.Word) (yes bool) {
	syntax.Walk(w, func(n syntax.Node) bool {
		switch n.(type) {
		case *syntax.ParamExp, *syntax.CmdSubst, *syntax.ArithmExp:
			yes = true
		}
		return !yes
	})
	return yes
}

// plain are the words without their quotes, and without the ones that only the shell knows.
func plain(words []*syntax.Word) (out []string) {
	for _, w := range words {
		if s, err := expand.Literal(nil, w); err == nil && s != "" {
			out = append(out, s)
		}
	}
	return out
}

// after are the words that follow the first of these programs, also behind `time` or a script that runs another one.
func (c call) after(programs ...string) ([]string, bool) {
	if slices.Contains(runsNothing, filepath.Base(c.words[0])) {
		return nil, false
	}
	i := slices.IndexFunc(c.words, func(w string) bool { return slices.Contains(programs, filepath.Base(w)) })
	return c.words[i+1:], i >= 0
}

// order takes the flags out of the front.
func order(words []string, takeValue ...string) []string {
	for len(words) > 0 && strings.HasPrefix(words[0], "-") {
		n := 1
		if slices.Contains(takeValue, words[0]) {
			n = 2
		}
		words = words[min(n, len(words)):]
	}
	return words
}

func first(words []string, any ...string) bool {
	return len(words) > 0 && slices.Contains(any, words[0])
}

func (c call) compiles() bool {
	if w, ok := c.after("cargo"); ok {
		if len(w) > 0 && strings.HasPrefix(w[0], "+") {
			w = w[1:]
		}
		return first(order(w), "build", "b", "test", "t", "nextest")
	}
	if w, ok := c.after("swift"); ok {
		return first(w, "build", "test")
	}
	if w, ok := c.after("xcodebuild"); ok {
		return !first(w, "-version", "-list", "-showsdks")
	}
	if _, ok := c.after("gradle", "gradlew"); ok {
		return true
	}
	w, ok := c.after("docker", "podman")
	if w = order(w, dockerTakes...); first(w, "compose") {
		w = w[1:]
	} else if ok {
		return first(w, "build") || len(w) > 1 && slices.Contains([]string{"buildx", "image", "builder"}, w[0]) && first(w[1:], "build", "bake")
	} else if w, ok = c.after("docker-compose"); !ok {
		return false
	}
	w = order(w, dockerTakes...)
	return first(w, "build") || slices.Contains(w, "--build")
}

// leads are the commands of the targets of make, the script of package.json or the text that this one runs.
func (c call) leads() (dir string, texts []string) {
	dir = c.dir
	if w, ok := c.after("make", "gmake"); ok {
		in, files, targets := makeWords(w)
		dir = filepath.Join(dir, in)
		m := readMakefile(dir, files...)
		if len(targets) == 0 {
			targets = []string{m.first}
		}
		for _, t := range targets {
			texts = append(texts, m.all(t)...)
		}
		return dir, texts
	}
	if w, ok := c.after(nodeRuns...); ok {
		if len(w) > 2 && slices.Contains([]string{"--prefix", "-C", "--dir", "--cwd"}, w[0]) {
			dir, w = filepath.Join(dir, w[1]), w[2:]
		}
		if first(w, "run", "run-script") {
			w = w[1:]
		}
		if pkg := readPackage(dir); pkg != nil && len(w) > 0 && pkg.Scripts[w[0]] != "" {
			texts = []string{pkg.Scripts[w[0]]}
		}
		return dir, texts
	}
	if w, ok := c.after(shells...); ok && len(w) > 1 && w[0][0] == '-' && strings.HasSuffix(w[0], "c") {
		return dir, w[1:2]
	}
	return dir, nil
}

// makeWords are the folder, the files and the targets of a make command.
func makeWords(w []string) (dir string, files, targets []string) {
	for i := 0; i < len(w); i++ {
		flag, value, _ := strings.Cut(w[i], "=")
		if flag[:min(1, len(flag))] != "-" {
			if flag == w[i] && strings.Trim(flag, "0123456789.") != "" { // no `V=1`, no number of `-j 4`
				targets = append(targets, flag)
			}
			continue
		}
		if at := strings.IndexAny(w[i], "CfIoW"); !strings.HasPrefix(flag, "--") && at > 0 { // as in `-sC dir` and `-fbuild.mk`
			flag, value = "-"+w[i][at:at+1], w[i][at+1:]
		}
		takes := slices.Contains([]string{"-C", "--directory", "-f", "--file", "--makefile", "-I", "--include-dir", "-o", "-W"}, flag)
		if takes && value == "" && i+1 < len(w) {
			i++
			value = w[i]
		}
		switch flag {
		case "-C", "--directory":
			dir = filepath.Join(dir, value)
		case "-f", "--file", "--makefile":
			files = append(files, value)
		}
	}
	return dir, files, targets
}
