package agent

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dPeluChe/repokit/internal/gitx"
)

// Place is what tells a normal recursive delete from one that takes somebody's work.
type Place struct {
	Home string
	Work []string // the folder the session started in and the repo it is in now
	Temp []string // anything inside may go
}

// PlaceOf is where the call comes from.
func PlaceOf(c Call) Place {
	p := Place{Temp: []string{os.TempDir(), "/tmp", "/var/tmp"}}
	p.Home, _ = os.UserHomeDir()
	work := []string{os.Getenv(claudeProject), c.Dir}
	if strings.Contains(c.Command(), "rm") { // this runs before every call: look for the repo only then
		work = append(work, gitx.Top(c.Dir))
	}
	p.Work = slices.DeleteFunc(work, func(d string) bool { return d == "" })
	return p
}

// cd is where a command may move to; "" when only the shell knows. As in a shell, `cd link/..`
// comes back to the folder of the link.
func (p Place) cd(c call) (dirs []string) {
	words := c.full[1:]
	for len(words) > 1 && strings.HasPrefix(words[0][0], "-") {
		words = words[1:]
	}
	if len(words) == 0 {
		return []string{p.Home}
	}
	for _, to := range words[0] {
		for _, dir := range c.dirs {
			switch {
			case strings.Contains(to, unknown) || strings.HasPrefix(to, "-") || dir == "" && !filepath.IsAbs(to):
				dir = ""
			case filepath.IsAbs(to):
				dir = filepath.Clean(to)
			default:
				dir = filepath.Join(dir, to)
			}
			if !slices.Contains(dirs, dir) {
				dirs = append(dirs, dir)
			}
		}
	}
	return dirs
}

// remove judges `rm -r`. What it cannot read, such as a variable set in another command, passes.
func (p Place) remove(c call) verdict {
	long, short, targets := flags(slices.Concat(c.full[1:]...), "", "")
	if !slices.Contains(long, "--recursive") && !strings.ContainsAny(short, "rR") {
		return verdict{}
	}
	p = p.resolved()
	for _, dir := range c.dirs {
		for _, t := range targets {
			if t == "" || strings.Contains(t, unknown) || dir == "" && !filepath.IsAbs(t) {
				continue
			}
			if !filepath.IsAbs(t) {
				t = dir + "/" + t // not Join: it would drop `link/..` before following the link
			}
			for _, f := range matches(t) {
				if why := p.outOfPlace(f); why != "" {
					return verdict{What: "rm -r " + f + ": " + why, Instead: "Delete only what this task made, by its exact path.", Ask: true}
				}
			}
		}
	}
	return verdict{}
}

// matches are the real paths that a target takes away.
func matches(target string) []string {
	up, base := cut(target)
	all := base != "." && base != ".." && strings.Trim(base, "*.[]!?") == "" // `x/*` empties x
	if all {
		target = up
	}
	if info, err := os.Lstat(strings.TrimRight(target, "/")); err == nil && info.Mode()&os.ModeSymlink != 0 {
		if !all && !strings.HasSuffix(target, "/") {
			return nil // only the link goes
		}
		return []string{folder(target)}
	}
	found := []string{target}
	if strings.ContainsAny(target, "*?[") {
		found, _ = filepath.Glob(target)
	}
	for i, f := range found {
		found[i] = actual(f)
	}
	return found
}

// cut takes the last name off a path and leaves the rest as it was written.
func cut(file string) (dir, base string) {
	file = strings.TrimRight(file, "/")
	i := strings.LastIndexByte(file, '/')
	return file[:max(i, 0)] + "/", file[i+1:]
}

// resolved has the real folders, to compare with a real path.
func (p Place) resolved() Place {
	r := Place{Home: folder(p.Home)}
	for _, t := range p.Temp {
		r.Temp = append(r.Temp, folder(t))
	}
	for _, w := range p.Work {
		if w = folder(w); !inside(r.Home, w) { // a session that started at home does not own all of it
			r.Work = append(r.Work, w)
		}
	}
	return r
}

func (p Place) outOfPlace(file string) string {
	if _, err := os.Lstat(file); err != nil {
		return "" // nothing to lose
	}
	if inside(p.Home, file) {
		return "your home folder is in it"
	}
	for _, t := range p.Temp {
		if file == t {
			return "every program and session keeps temporary files there"
		} else if inside(file, t) {
			return ""
		}
	}
	if strings.Contains(file+"/", "/.git/") {
		return "it is the history of a repo"
	}
	if isRepo(file) {
		return "it is a whole repo"
	}
	if left := maxLook; holdsRepo(file, 3, &left) {
		return "it has whole repos inside"
	}
	for _, w := range p.Work {
		if file == w {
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

func isRepo(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, ".git"))
	return err == nil
}

func inside(file, dir string) bool {
	rel, err := filepath.Rel(dir, file)
	return err == nil && filepath.IsLocal(rel)
}

const maxLook = 5000 // files, before giving up on finding a repo inside a folder

// package managers clone in these, and build them again
var rebuilt = []string{"node_modules", ".build"}

func holdsRepo(dir string, depth int, left *int) bool {
	if depth == 0 || slices.Contains(rebuilt, filepath.Base(dir)) {
		return false
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if *left--; *left < 0 {
			return false
		}
		if sub := filepath.Join(dir, e.Name()); e.IsDir() && (isRepo(sub) || holdsRepo(sub, depth-1, left)) {
			return true
		}
	}
	return false
}

// actual follows the links on the way to a file, not the file: `rm` on a link removes the link.
func actual(file string) string {
	up, base := cut(file)
	if base == "" || base == "." || base == ".." {
		return folder(file)
	}
	return filepath.Join(folder(up), base)
}

// folder is where a folder really is, even when its last parts are gone: /tmp is /private/tmp.
func folder(dir string) string {
	if to, err := filepath.EvalSymlinks(dir); err == nil {
		return to
	}
	up, base := cut(dir)
	if base == "" {
		return "/"
	}
	return filepath.Join(folder(up), base) // Join takes `..` back from a folder that is real by now
}
