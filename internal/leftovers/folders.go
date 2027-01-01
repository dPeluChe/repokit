package leftovers

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/dPeluChe/repokit/internal/gitx"
)

// What a build or an install makes again. Git ignores other things too: .env files, local databases.
var rebuilt = regexp.MustCompile(`^(target|node_modules|dist|DerivedData|\.build|\.next(-[\w-]+)?|\.nuxt|\.turbo|\.svelte-kit|\.parcel-cache)$`)

// Builds are the folders of the clone and its worktrees that git ignores and a build makes again.
func (r Repo) Builds() (out []Thing, err error) {
	var all []string
	for _, folder := range r.folders {
		dirs, err := gitx.Files(folder, "ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--directory")
		if err != nil {
			return nil, err
		}
		for _, d := range dirs {
			if name, ok := strings.CutSuffix(d, "/"); ok && rebuilt.MatchString(filepath.Base(name)) {
				all = append(all, filepath.Join(folder, name))
			}
		}
	}
	lost := r.forgotten() // their size has a list of its own
	all = slices.DeleteFunc(all, func(dir string) bool {
		return holdsWork(dir) || slices.ContainsFunc(lost, func(l string) bool { return strings.HasPrefix(dir, l+"/") })
	})
	for i, m := range measure(all) {
		if name := r.name(all[i]); m.size > 0 {
			out = append(out, Thing{Name: name, Size: m.size, Why: "written " + ago(m.last), Command: "rm -rf " + quote(name)})
		}
	}
	slices.SortStableFunc(out, bySize)
	return out, nil
}

// name is short for what is inside the clone.
func (r Repo) name(path string) string {
	if rel, err := filepath.Rel(r.Root, path); err == nil && filepath.IsLocal(rel) {
		return rel
	}
	return path
}

// holdsWork is true when a worktree, of any clone, is in a folder with the name of a build. A clone further in is a
// dependency that Swift downloads, except where agents work.
func holdsWork(dir string) bool {
	return slices.ContainsFunc(checkouts(dir), func(c string) bool {
		info, err := os.Lstat(filepath.Join(c, ".git"))
		return c == dir || err != nil || !info.IsDir() || strings.Contains(dir, "/"+agentTrees+"/")
	})
}

const agentTrees = ".claude/worktrees" // where Claude Code makes them

// forgotten are the folders of agents' worktrees that no clone knows: their .git points nowhere, or there is none.
func (r Repo) forgotten() (all []string) {
	for _, folder := range r.folders {
		in := filepath.Join(folder, agentTrees)
		entries, _ := os.ReadDir(in)
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			dir := filepath.Join(in, e.Name())
			inside := checkouts(dir)
			if len(inside) == 0 && !rebuilt.MatchString(e.Name()) {
				all = append(all, dir)
			}
			all = append(all, slices.DeleteFunc(inside, func(d string) bool { return !lost(d) })...)
		}
	}
	return all
}

// checkouts are the folders with a .git, at any depth: a name with slashes puts the worktree further in.
func checkouts(folder string) (all []string) {
	_ = filepath.WalkDir(folder, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil //nolint:nilerr // what cannot be read is in no list
		}
		if _, err := os.Lstat(filepath.Join(p, ".git")); err == nil {
			all = append(all, p)
			return fs.SkipDir
		}
		return nil
	})
	return all
}

// lost is a worktree whose clone deleted what it knew of it. One of another clone is not.
func lost(worktree string) bool {
	b, err := os.ReadFile(filepath.Join(worktree, ".git"))
	if err != nil {
		return false // a clone has a folder there
	}
	to, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir: ")
	if !filepath.IsAbs(to) {
		to = filepath.Join(worktree, to)
	}
	_, err = os.Stat(to)
	return ok && errors.Is(err, fs.ErrNotExist)
}

// Forgotten are in no list of git, so nothing else would ever name them.
func (r Repo) Forgotten() (out []Thing) {
	all := r.forgotten()
	for i, m := range measure(all) {
		t := Thing{Name: r.name(all[i]), Size: m.size, Why: "written " + ago(m.last)}
		if m.files == 0 {
			t.Why, t.Command = "no file in it", "rm -rf "+quote(t.Name)
		}
		out = append(out, t)
	}
	slices.SortStableFunc(out, bySize)
	return out
}

var plain = regexp.MustCompile(`^[\w./@+-]+$`)

func quote(s string) string {
	if strings.HasPrefix(s, "-") {
		s = "./" + s // rm reads it as options, quoted or not
	}
	if plain.MatchString(s) {
		return s
	}
	return gitx.Quote(s)
}

type weight struct {
	size  int64
	files int // what the Finder writes on its own is not one
	last  time.Time
}

// measure weighs several folders at once, as du does: blocks on the disk, and a file with two names once.
func measure(folders []string) []weight {
	out := make([]weight, len(folders))
	var wg sync.WaitGroup
	turns := make(chan struct{}, 8)
	for i, f := range folders {
		wg.Go(func() {
			turns <- struct{}{}
			defer func() { <-turns }()
			out[i] = weigh(f)
		})
	}
	wg.Wait()
	return out
}

func weigh(folder string) (w weight) {
	seen := map[uint64]bool{}
	_ = filepath.WalkDir(folder, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil //nolint:nilerr // what cannot be read has no size
		}
		info, err := d.Info()
		if err != nil {
			return nil //nolint:nilerr // it went away in the middle
		}
		if !d.IsDir() && d.Name() != ".DS_Store" {
			w.files++
		}
		if info.ModTime().After(w.last) {
			w.last = info.ModTime()
		}
		if s, ok := info.Sys().(*syscall.Stat_t); ok && (d.IsDir() || s.Nlink < 2 || !seen[s.Ino]) {
			seen[s.Ino] = s.Nlink > 1
			w.size += s.Blocks * 512
		}
		return nil
	})
	return w
}

// inUse is how many days a session that comes back still finds its folder.
const inUse = 4

// Sessions are the temporary folders of agents. own hold a checkout of this repo, the only proof there is of whose they
// are; for the others nobody can tell. Only Claude Code's are known.
type Sessions struct {
	own    map[string][]Thing // by clone
	Nobody []Thing
}

// ReadSessions looks for the repos whose checkouts are in the folders, among these.
func ReadSessions(repos []Repo) (s Sessions) {
	s.own = map[string][]Thing{}
	tmp := os.Getenv("CLAUDE_CODE_TMPDIR")
	if tmp == "" {
		tmp = "/tmp"
	}
	folders, _ := filepath.Glob(filepath.Join(tmp, fmt.Sprintf("claude-%d", os.Getuid()), "s", "*")) // the pattern is fixed
	for i, w := range measure(folders) {
		if int(time.Since(w.last).Hours()/24) < inUse {
			continue
		}
		t := Thing{Name: folders[i], Size: w.size, Why: "last written " + ago(w.last) + heaviest(folders[i])}
		found := false
		inside := gitx.Below(folders[i], 4)
		for _, r := range repos {
			if slices.ContainsFunc(inside, func(dir string) bool { return r.claims(dir, "") != none }) {
				found = true
				mine := t
				mine.Why += ", with a checkout of this repo in it: look for work that was not pushed"
				s.own[r.Root] = append(s.own[r.Root], mine)
			}
		}
		if !found {
			s.Nobody = append(s.Nobody, t)
		}
	}
	slices.SortStableFunc(s.Nobody, bySize)
	return s
}

// Of are the ones of a repo.
func (s Sessions) Of(r Repo) []Thing { return s.own[r.Root] }

// heaviest names the largest item of a session, one level into its scratchpad.
func heaviest(folder string) string {
	items, _ := filepath.Glob(filepath.Join(folder, "*", "*")) // the pattern is fixed
	top, size := "", int64(0)
	for i, w := range measure(items) {
		if w.size > size {
			top, size = items[i], w.size
		}
	}
	if top == "" {
		return ""
	}
	return fmt.Sprintf(", most of it in %s (%s)", filepath.Base(top), Human(size))
}
