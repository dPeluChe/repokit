package agent

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Place is what tells a normal recursive delete from one that takes somebody's work.
type Place struct {
	Home string
	Work []string // the folder the session started in and the repo it is in now
	Temp []string // anything inside may go
}

// PlaceOf is where the call comes from. top finds the repo of a folder.
func PlaceOf(c Call, top func(string) string) Place {
	p := Place{Temp: []string{os.TempDir(), "/tmp", "/var/tmp"}}
	p.Home, _ = os.UserHomeDir()
	for _, d := range []string{os.Getenv(claudeProject), c.Dir, top(c.Dir)} {
		if d != "" {
			p.Work = append(p.Work, d)
		}
	}
	return p
}

// cd follows the folder a command moves to; "" is a folder only the shell knows.
func (p Place) cd(dir string, c call) string {
	if len(c.args) < 2 {
		return p.Home
	}
	to := c.values(1)
	if len(to) != 1 || strings.Contains(to[0], unknown) || strings.HasPrefix(to[0], "-") {
		return ""
	}
	return from(dir, to[0])
}

func from(dir, file string) string {
	if filepath.IsAbs(file) {
		return filepath.Clean(file)
	}
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, file)
}

// remove judges `rm -r`. What it cannot read, such as a variable set in another command, passes.
func (p Place) remove(dir string, c call) verdict {
	recursive, options := false, true
	var targets []string
	for i, a := range c.args[1:] {
		switch {
		case options && a == "--":
			options = false
		case options && strings.HasPrefix(a, "--"):
			recursive = recursive || a == "--recursive"
		case options && len(a) > 1 && a[0] == '-':
			recursive = recursive || strings.ContainsAny(a, "rR")
		default:
			targets = append(targets, c.values(i+1)...)
		}
	}
	if !recursive {
		return verdict{}
	}
	for _, t := range targets {
		file := from(dir, t)
		if file == "" || strings.Contains(t, unknown) {
			continue
		}
		all := strings.Trim(filepath.Base(file), "*.[]!{},?") == "" // `x/*` empties x
		if all {
			file = filepath.Dir(file)
		}
		if info, err := os.Lstat(file); err == nil && info.Mode()&os.ModeSymlink != 0 {
			if !all && !strings.HasSuffix(t, "/") {
				continue // only the link goes
			}
			file, _ = filepath.EvalSymlinks(file)
		}
		found := []string{file}
		if strings.ContainsAny(file, "*?[") {
			found, _ = filepath.Glob(file)
		}
		for _, f := range found {
			if why := p.outOfPlace(f); why != "" {
				return verdict{What: "rm -r " + f + ": " + why, Instead: "Delete only what this task made, by its exact path.", Ask: true}
			}
		}
	}
	return verdict{}
}

func (p Place) outOfPlace(file string) string {
	if _, err := os.Lstat(file); err != nil {
		return "" // nothing to lose
	}
	file = actual(file)
	if home := folder(p.Home); inside(home, file) {
		return "your home folder is in it"
	}
	for _, t := range p.Temp {
		if t = folder(t); file == t {
			return "every program and session keeps temporary files there"
		} else if inside(file, t) {
			return ""
		}
	}
	if filepath.Base(file) == ".git" {
		return "it is the history of a repo"
	}
	if _, err := os.Lstat(filepath.Join(file, ".git")); err == nil {
		return "it is a whole repo"
	}
	if repos, _ := filepath.Glob(filepath.Join(literal.Replace(file), "*", ".git")); len(repos) > 0 {
		return "it has whole repos inside"
	}
	for _, w := range p.Work {
		if w = folder(w); inside(folder(p.Home), w) {
			continue // a session that started at home does not own everything in it
		} else if file == w {
			return "it is the whole folder you work in"
		} else if inside(file, w) {
			return ""
		}
	}
	for _, cache := range []string{".cache", "Library/Caches", "Library/Developer/Xcode/DerivedData"} {
		if c := folder(filepath.Join(p.Home, cache)); file != c && inside(file, c) {
			return ""
		}
	}
	return "it is outside the repo or workspace you work in"
}

var literal = strings.NewReplacer(`\`, `\\`, "*", `\*`, "?", `\?`, "[", `\[`)

func inside(file, dir string) bool {
	rel, err := filepath.Rel(dir, file)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}

// actual follows the links on the way to a file, not the file: `rm` on a link removes the link.
func actual(file string) string {
	return filepath.Join(folder(filepath.Dir(file)), filepath.Base(file))
}

// folder is where a folder really is, even when its last parts are gone: /tmp is /private/tmp.
func folder(dir string) string {
	if to, err := filepath.EvalSymlinks(dir); err == nil {
		return to
	}
	if up := filepath.Dir(dir); up != dir {
		return filepath.Join(folder(up), filepath.Base(dir))
	}
	return dir
}

// gh catches what goes around the rules for git: the same loss through the API.
func gh(args []string) verdict {
	has := func(names ...string) bool {
		return slices.ContainsFunc(args, func(a string) bool { return slices.Contains(names, a) })
	}
	args = subcommand(args, "-R", "--repo")
	switch {
	case len(args) < 2:
	case args[0] == "repo" && args[1] == "delete":
		return stop("gh repo delete", "A person deletes a repo, on purpose.")
	case args[0] == "pr" && args[1] == "merge" && has("--admin", "--admin=true"):
		return stop("gh pr merge --admin skips the checks and reviews of the branch", "Wait for them: `gh pr checks --watch`.")
	case args[0] == "api":
		deletes := has("-XDELETE", "--method=DELETE", "-X=DELETE")
		for i, a := range args[1:] {
			deletes = deletes || (args[i] == "-X" || args[i] == "--method") && strings.EqualFold(a, "delete")
		}
		if deletes && slices.ContainsFunc(args, func(a string) bool { return strings.Contains(a, "/git/refs/heads/") }) {
			return stop("gh api deletes a remote branch", "The owner decides that: ask, or let the PR merge do it.")
		}
		if deletes && slices.ContainsFunc(args, func(a string) bool {
			a = strings.Trim(a, "/")
			return strings.HasPrefix(a, "repos/") && strings.Count(a, "/") == 2
		}) {
			return stop("gh api deletes a whole repo", "A person deletes a repo, on purpose.")
		}
	}
	return verdict{}
}
