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

	links [][2]string // the links that this command makes, and where each one goes
}

// PlaceOf is where the call comes from.
func PlaceOf(c Call) Place {
	p := Place{Temp: []string{os.TempDir(), "/tmp", "/var/tmp"}}
	p.Home, _ = os.UserHomeDir()
	project, top := os.Getenv(claudeProject), ""
	if cmd := c.Command(); strings.Contains(cmd, "rm") || strings.Contains(cmd, "find") { // this runs before every call: look for the repo only then
		top = gitx.Top(c.Dir)
	}
	work := []string{project}
	if project == "" || top != "" || inside(folder(c.Dir), folder(project)) { // `cd ~/docs` in an earlier call does not make it ours
		work = append(work, c.Dir)
	}
	work = append(work, top) // after the folder of the call, which is not to go whole even inside a repo
	p.Work = slices.DeleteFunc(work, func(d string) bool { return d == "" })
	return p
}

// cd is where a command may move to, or unknown. As in a shell, `cd link/..`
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
			case strings.Contains(to, unknown) || strings.HasPrefix(to, "-") || dir == unknown && !filepath.IsAbs(to):
				dir = unknown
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
	return p.taken("rm -r ", c.dirs, targets, false)
}

// find judges `find <folders> -delete` and `-exec rm`, as an rm of what is in those folders.
func (p Place) find(c call) verdict {
	at := slices.IndexFunc(c.args[1:], func(a string) bool {
		return len(a) > 1 && a[0] == '-' && !slices.Contains([]string{"-H", "-L", "-P", "-E", "-X", "-d", "-s", "-x", "-f", "--"}, a) || a == "(" || a == "!"
	}) + 1
	if at == 0 {
		return verdict{}
	}
	tests := c.args[at:]
	run := slices.IndexFunc(tests, func(a string) bool { return a == "-exec" || a == "-execdir" })
	if !slices.Contains(tests, "-delete") && (run < 0 || run+1 == len(tests) || !deletes(unwrap(call{args: tests[run+1:]}))) {
		return verdict{}
	}
	var folders []string
	for _, f := range slices.Concat(c.full[1:at]...) {
		if !strings.HasPrefix(f, "-") {
			folders = append(folders, f)
		}
	}
	if len(folders) == 0 {
		folders = []string{"."}
	}
	some := slices.ContainsFunc(tests, func(a string) bool {
		return slices.Contains(picks, strings.TrimPrefix(a, "-i")) || slices.Contains(picks, strings.TrimPrefix(a, "-"))
	})
	return p.taken("find that deletes in ", c.dirs, folders, some)
}

// deletes is true for rm, and for a shell that has one in its text.
func deletes(k call) bool {
	text := ""
	if i := slices.IndexFunc(k.args, inline.MatchString); i > 0 && i+1 < len(k.args) && isShell(k.name()) {
		text = k.args[i+1]
	} else if k.name() == "eval" {
		text = strings.Join(k.args[1:], " ")
	}
	if text != "" {
		cmds, _ := split(text)
		return slices.ContainsFunc(cmds, func(words []string) bool {
			for len(words) > 1 && slices.Contains(opens, words[0]) {
				words = words[1:]
			}
			return deletes(fromFields(words))
		})
	}
	return k.name() == "rm"
}

// picks are the tests of find that leave most of a folder in place.
var picks = []string{"name", "path", "regex", "empty", "size", "newer", "mtime", "mmin", "atime", "amin", "ctime", "cmin", "user", "group", "perm", "inum"}

// taken judges the targets of a delete, or only some of what is in them.
func (p Place) taken(what string, dirs, targets []string, some bool) verdict {
	p = p.resolved()
	ask := func(file, why string) verdict {
		return verdict{What: what + file + ": " + why, Instead: "Delete only what this task made, by its exact path.", Ask: true}
	}
	for _, dir := range dirs {
		for _, t := range targets {
			if strings.HasPrefix(t, unread) {
				return ask("something", "its name is too much to read here")
			}
			if t == "" || strings.HasPrefix(t, unknown) || dir == unknown && !filepath.IsAbs(t) {
				continue
			}
			if !filepath.IsAbs(t) {
				t = dir + "/" + t // not Join: it would drop `link/..` before following the link
			}
			for _, t := range p.follow(t) {
				known, _, cut := strings.Cut(t, unknown)
				if cut {
					if why := p.begins(known); why != "" {
						return ask(known+"...", why)
					}
					continue
				}
				for _, f := range matches(t) {
					why := p.outOfPlace(f)
					if some {
						why = p.within(f)
					}
					if why != "" {
						return ask(f, why)
					}
				}
			}
		}
	}
	return verdict{}
}

// begins judges a target of which only the first part is known.
func (p Place) begins(known string) string {
	if i := strings.IndexAny(known, "*?["); i >= 0 {
		known = known[:i]
	}
	up, base := cut(known)
	if strings.HasSuffix(known, "/") {
		up = known
	} else if base != "" {
		if why := p.outOfPlace(actual(known)); why != "" { // the rest can be nothing at all
			return why
		}
	}
	return p.within(folder(up))
}

// within is why what a folder has inside may not go.
func (p Place) within(dir string) string {
	if _, err := os.Lstat(dir); err != nil {
		return ""
	}
	if strings.Contains(dir+"/", "/.git/") {
		return history
	}
	for _, d := range slices.Concat(p.Temp, p.Work, p.caches()) {
		if inside(dir, d) {
			return ""
		}
	}
	return outside
}

const (
	history = "it is the history of a repo"
	outside = "it is outside the repo or workspace you work in"
)

// linked are the links that `ln -s` makes, each with where it goes.
func linked(c call) (all [][2]string) {
	most := 0
	for _, values := range c.full {
		most = max(most, len(values))
	}
	for i := range min(most, maxLinks) { // a word with several values: each of them at least once
		args := make([]string, len(c.full))
		for j, values := range c.full {
			args[j] = values[min(i, len(values)-1)]
		}
		all = append(all, link(args, c.dirs)...)
	}
	return all
}

// link is one `ln -s`, with each of its words known.
func link(args, dirs []string) (all [][2]string) {
	long, short, rest := flags(args[1:], "S", "")
	if len(rest) == 0 || !slices.Contains(long, "--symbolic") && !strings.Contains(short, "s") {
		return nil
	}
	name, targets := ".", rest
	if len(rest) > 1 {
		name, targets = rest[len(rest)-1], rest[:len(rest)-1]
	}
	for _, dir := range dirs {
		at := name
		if !filepath.IsAbs(at) {
			at = filepath.Join(dir, at)
		}
		info, err := os.Stat(at)
		for _, to := range targets {
			in := filepath.Join(at, filepath.Base(to))
			names := []string{in, at} // not there yet: this command may make the folder first
			if strings.ContainsAny(short, "nh") || err == nil && !info.IsDir() {
				names = names[1:]
			} else if err == nil {
				names = names[:1]
			}
			for _, link := range names {
				goes := to
				if !filepath.IsAbs(to) {
					goes = filepath.Join(filepath.Dir(link), to)
				}
				all = append(all, [2]string{link, goes})
			}
		}
	}
	return all
}

const maxLinks = 64

// follow goes through the links that this command makes, which are not on the disk yet, to every
// place where the path can end.
func (p Place) follow(file string) (ends []string) {
	files := []string{strings.ReplaceAll(file, "/./", "/")}
	for i := 0; i < len(files); i++ {
		moved := false
		for _, l := range p.links {
			rest, ok := strings.CutPrefix(files[i], l[0]+"/")
			if next := l[1] + "/" + rest; ok && len(files) < maxLinks {
				moved = true
				if !slices.Contains(files, next) {
					files = append(files, next)
				}
			}
		}
		if !moved {
			ends = append(ends, files[i])
		}
	}
	return ends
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
	r := Place{Home: folder(p.Home), links: p.links}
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
		return history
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
	for _, c := range p.caches() {
		if file != c && inside(file, c) {
			return ""
		}
	}
	return outside
}

func (p Place) caches() (all []string) {
	for _, c := range []string{".cache", "Library/Caches", "Library/Developer/Xcode/DerivedData"} {
		all = append(all, folder(filepath.Join(p.Home, c)))
	}
	return all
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
