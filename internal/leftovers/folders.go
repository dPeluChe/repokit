package leftovers

import (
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
			if name, ok := strings.CutSuffix(d, "/"); ok && !inForgotten(name) && rebuilt.MatchString(filepath.Base(name)) {
				all = append(all, filepath.Join(folder, name))
			}
		}
	}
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

// Where Claude Code makes its worktrees.
const agentTrees = ".claude/worktrees"

// inForgotten: git only lists what is inside one of those folders when it does not know that folder.
func inForgotten(name string) bool {
	rest, ok := strings.CutPrefix(name, agentTrees+"/")
	return ok && strings.Contains(rest, "/")
}

// Forgotten are the folders of agents' worktrees that are in no list of git: nothing else would ever name them.
func (r Repo) Forgotten() (out []Thing) {
	var all []string
	for _, folder := range r.folders {
		in := filepath.Join(folder, agentTrees)
		entries, _ := os.ReadDir(in)
		for _, e := range entries {
			dir := filepath.Join(in, e.Name())
			known := slices.ContainsFunc(r.folders, func(f string) bool { return f == dir || strings.HasPrefix(f, dir+"/") })
			if e.IsDir() && !known && !rebuilt.MatchString(e.Name()) {
				all = append(all, dir)
			}
		}
	}
	for i, m := range measure(all) {
		t := Thing{Name: r.name(all[i]), Size: m.size, Why: "written " + ago(m.last)}
		switch _, err := gitx.CommonDir(all[i]); {
		case m.files == 0:
			t.Why, t.Command = "no file in it", "rm -rf "+quote(t.Name)
		case err == nil && checkout(all[i]) == all[i]:
			t.Why += ", a clone of its own: look for work that was not pushed"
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
