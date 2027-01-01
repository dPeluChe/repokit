// Package leftovers finds what the work on a repo leaves on the machine outside git: Docker, build folders and the
// temporary folders of agents. It reads and never deletes: none of it has an undo.
package leftovers

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dPeluChe/repokit/internal/gitx"
)

// Thing is one of them. Command deletes it, for a person to run, and is empty when nothing should be deleted yet.
type Thing struct {
	Name, Why, Command string
	Size               int64
}

func (t Thing) String() string {
	s := fmt.Sprintf("%8s  %s  %s", Human(t.Size), t.Name, t.Why)
	if t.Command != "" {
		s += ": `" + t.Command + "`"
	}
	return s
}

// Total is the size of them all.
func Total(things ...[]Thing) (n int64) {
	for _, some := range things {
		for _, t := range some {
			n += t.Size
		}
	}
	return n
}

// Human is a size as Docker and the Finder write it.
func Human(n int64) string {
	switch {
	case n >= 1e9:
		return fmt.Sprintf("%.1f GB", float64(n)/1e9)
	case n >= 1e6:
		return fmt.Sprintf("%.0f MB", float64(n)/1e6)
	case n == 0:
		return "0"
	}
	return fmt.Sprintf("%.0f kB", math.Ceil(float64(n)/1e3))
}

func bySize(a, b Thing) int {
	if a.Size != b.Size {
		return int(min(max(b.Size-a.Size, -1), 1))
	}
	return strings.Compare(a.Name, b.Name)
}

func ago(t time.Time) string {
	switch days := int(time.Since(t).Hours() / 24); days {
	case 0:
		return "today"
	case 1:
		return "yesterday"
	default:
		return fmt.Sprintf("%d days ago", days)
	}
}

// Repo is a clone with its extra worktrees.
type Repo struct {
	Root     string
	folders  []string // the clone and its worktrees
	projects []string // the names that compose can give it
	remote   string
}

var (
	composeName = regexp.MustCompile(`(?m)^name:[ \t]*["']?([a-z0-9][a-z0-9_-]*)["']?[ \t]*(?:#.*)?$`)
	notInName   = regexp.MustCompile(`[^a-z0-9_-]`)
)

// Open reads what says that something belongs to the repo.
func Open(root string) (Repo, error) {
	r := Repo{Root: root, remote: origin(root)}
	lines, err := gitx.Files(root, "worktree", "list", "--porcelain", "-z")
	mine, err2 := gitx.CommonDir(root)
	if err = errors.Join(err, err2); err != nil {
		return r, err
	}
	for _, l := range lines {
		folder, ok := strings.CutPrefix(l, "worktree ")
		if !ok {
			continue
		}
		if r.projects == nil {
			r.projects = []string{project(folder)} // the first one is the clone
		}
		// git remembers a worktree that somebody deleted by hand, and the folder can be another repo by now
		if common, err := gitx.CommonDir(folder); err == nil && common == mine {
			r.folders = append(r.folders, folder)
		}
	}
	files, err := gitx.Files(root, "ls-files", "-z", "--", ":(glob)**/*compose*.yml", ":(glob)**/*compose*.yaml")
	for _, f := range files {
		b, _ := os.ReadFile(filepath.Join(root, f)) // one deleted and not committed has no name to give
		if m := composeName.FindSubmatch(b); m != nil {
			r.projects = append(r.projects, string(m[1]))
		}
	}
	return r, err
}

// project is the name that compose makes from a folder.
func project(folder string) string {
	return strings.TrimLeft(notInName.ReplaceAllString(strings.ToLower(filepath.Base(folder)), ""), "_-")
}

var origins sync.Map // every repo of a workspace asks about the same few folders

func origin(root string) string {
	if url, ok := origins.Load(root); ok {
		return url.(string)
	}
	url, _ := gitx.Run(root, "remote", "get-url", "origin")
	url = strings.TrimSuffix(url, ".git")
	origins.Store(root, url)
	return url
}

// claim is how sure it is that something belongs to a repo.
type claim int

const (
	none claim = iota
	clue
	proof
)

// claims says whose a folder is: proof when it is in the clone or in one of its worktrees, a clue when only the name
// fits. A copy of the repo somewhere else is a clue too: an agent starts compose from there.
func (r Repo) claims(folder, name string) claim {
	owner := checkout(folder)
	if owner != "" && slices.Contains(r.folders, owner) {
		return proof
	}
	same := slices.Contains(r.projects, name) || folder != "" && project(folder) == r.projects[0]
	switch {
	case owner != "" && (r.remote == "" || origin(owner) != r.remote):
		return none // it has an owner, and it is another repo
	case owner != "" || same:
		return clue
	}
	return none
}

// checkout is the closest folder with a .git, from one that may be gone.
func checkout(folder string) string {
	if !filepath.IsAbs(folder) {
		return ""
	}
	for dir := filepath.Clean(folder); ; dir = filepath.Dir(dir) {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			if real, err := filepath.EvalSymlinks(dir); err == nil {
				return real
			}
			return dir
		}
		if dir == filepath.Dir(dir) {
			return ""
		}
	}
}
