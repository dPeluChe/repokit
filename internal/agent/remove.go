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

// cd is the folder a command moves to; "" when only the shell knows.
func (p Place) cd(c call) string {
	if len(c.args) < 2 {
		return p.Home
	}
	to := c.full[1]
	if len(to) != 1 || strings.Contains(to[0], unknown) || strings.HasPrefix(to[0], "-") {
		return ""
	}
	return from(c.dir, to[0])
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
func (p Place) remove(c call) verdict {
	long, short, targets := flags(slices.Concat(c.full[1:]...), "", "")
	if !slices.Contains(long, "--recursive") && !strings.ContainsAny(short, "rR") {
		return verdict{}
	}
	p = p.resolved()
	for _, t := range targets {
		file := from(c.dir, t)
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
	file = actual(file)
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
	if filepath.Base(file) == ".git" {
		return "it is the history of a repo"
	}
	if isRepo(file) {
		return "it is a whole repo"
	}
	entries, _ := os.ReadDir(file)
	if slices.ContainsFunc(entries, func(e os.DirEntry) bool { return isRepo(filepath.Join(file, e.Name())) }) {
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
