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
	nodeFolder  = map[string][]string{"npm": {"--prefix", "-C"}, "pnpm": {"--dir", "-C", "--prefix"}, "yarn": {"--cwd"}, "bun": {"--cwd"}}
	nodeOthers  = map[string][]string{"npm": {"-ws", "--workspaces"}, "pnpm": {"-r", "--recursive", "-F", "--filter", "-w", "--workspace-root"}, "bun": {"-F", "--filter"}}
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

// at is a path as a program that works in dir reads it.
func at(dir, name string) string {
	if filepath.IsAbs(name) {
		return filepath.Clean(name)
	}
	return filepath.Join(dir, name)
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
	if w, ok := c.after(nodeRuns...); ok {
		if in, script := c.nodeScript(w); script != "" { // the other flags are for the script
			return inside(in, dir)
		}
	}
	for i, w := range c.words {
		flag, value, _ := strings.Cut(w, "=")
		if slices.Contains(takesFolder, flag) && inside(at(c.dir, cmp.Or(value, strings.Join(c.words[i+1:min(i+2, len(c.words))], ""))), dir) {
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
				} else {
					dir = at(dir, w[1])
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
		dir, files, targets := makeWords(dir, w)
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
		if dir, script := c.nodeScript(w); script != "" {
			return dir, []string{script}
		}
		return dir, nil
	}
	if w, ok := c.after(shells...); ok {
		return dir, shellText(w)
	}
	return dir, nil
}

// nodeScript is the folder and the text of the script that `npm --prefix web run build` runs; w is what follows npm. npm
// reads its flags up to a `--`, and the other programs give the script all that comes after its name.
func (c call) nodeScript(w []string) (dir, text string) {
	program := filepath.Base(c.words[len(c.words)-len(w)-1])
	dir, script, member := c.dir, "", ""
	for i := 0; i < len(w) && w[i] != "--" && (script == "" || program == "npm"); i++ {
		flag, value, _ := strings.Cut(w[i], "=")
		folder := slices.Contains(nodeFolder[program], flag)
		one := program == "npm" && (flag == "-w" || flag == "--workspace")
		if (folder || one) && value == "" && i+1 < len(w) {
			i++
			value = w[i]
		}
		switch {
		case folder:
			dir = at(dir, value)
		case one && member == "":
			member = value
		case one || slices.Contains(nodeOthers[program], flag): // several packages
			return dir, ""
		case script == "" && flag != "" && flag[0] != '-' && w[i] != "run" && w[i] != "run-script":
			script = w[i]
		}
	}
	dir = at(dir, member) // a workspace by its name is not a folder, and leads nowhere
	if pkg := readPackage(dir); pkg != nil {
		text = pkg.Scripts[script]
	}
	return dir, text
}

// shellText is what a shell runs from its own words: `-l -o pipefail -c 'make app'`. A script in a file is not one.
func shellText(w []string) []string {
	said := false
	for i := 0; i < len(w); i++ {
		word := w[i]
		if word == "--" || word == "-" || word[0] != '-' && word[0] != '+' {
			if word[0] == '-' {
				i++
			}
			if said && i < len(w) {
				return w[i : i+1]
			}
			return nil
		}
		if strings.HasPrefix(word, "--") {
			if word == "--rcfile" || word == "--init-file" {
				i++
			}
			continue
		}
		said = said || word[0] == '-' && strings.Contains(word, "c")
		i += strings.Count(strings.ToLower(word), "o") // each one takes its name from the next words
	}
	return nil
}

// makeWords are the folder, the files and the targets of a make command that runs in dir.
func makeWords(dir string, w []string) (in string, files, targets []string) {
	in = dir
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
			in = at(in, value)
		case "-f", "--file", "--makefile":
			files = append(files, value)
		}
	}
	return in, files, targets
}
