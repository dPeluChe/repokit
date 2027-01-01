// Package tree looks at a repo as a whole: which files nobody uses, and which docs point at
// something that is not there.
package tree

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/dPeluChe/repokit/internal/gitx"
)

const maxText = 1 << 20

// Tree is what git tracks or would track.
type Tree struct {
	root  string
	Files []string
	index map[string]int
	dirs  map[string]bool
	text  map[int]string // small text files only
	links map[int]bool   // symlinks: they are the reference, not the file

	asked            bool // the first call to commands fills these
	scripts, targets []string

	made map[string]bool // git attributes call these generated

	looked bool // the first call to Elsewhere fills others
	others []string
}

func empty(root string) *Tree {
	return &Tree{root: root, index: map[string]int{}, dirs: map[string]bool{".": true}, text: map[int]string{}, links: map[int]bool{}}
}

func Read(root string) (*Tree, error) {
	files, err := gitx.AllFiles(root)
	if err != nil {
		return nil, err
	}
	slices.Sort(files)
	t := empty(root)
	for _, f := range files {
		info, err := os.Lstat(filepath.Join(root, f))
		if err != nil || info.IsDir() {
			continue
		}
		var b []byte
		link := !info.Mode().IsRegular()
		if !link && info.Size() <= maxText && !binaryExt.MatchString(f) {
			if b, err = os.ReadFile(filepath.Join(root, f)); err != nil {
				return nil, err
			}
		}
		t.add(f, string(b), link)
	}
	t.made, err = gitx.Generated(root, "", t.Files)
	return t, err
}

func (t *Tree) add(f, text string, link bool) {
	if _, twice := t.index[f]; twice {
		return
	}
	i := len(t.Files)
	t.Files, t.index[f] = append(t.Files, f), i
	for d := path.Dir(f); !t.dirs[d]; d = path.Dir(d) {
		t.dirs[d] = true
	}
	if link {
		t.links[i] = true
	} else if len(text) <= maxText && !binaryExt.MatchString(f) && !strings.Contains(text[:min(len(text), 8000)], "\x00") {
		t.text[i] = text
	}
}

// Before is the same tree as it was at a commit, given the files that changed since.
func (t *Tree) Before(commit string, changed []string) (*Tree, error) {
	specs := make([]string, len(changed))
	for i, f := range changed {
		specs[i] = commit + ":" + f
	}
	blobs, err := gitx.Blobs(t.root, specs)
	if err != nil {
		return nil, err
	}
	modes, err := gitx.Files(t.root, "ls-tree", "-r", "-z", "--full-tree", commit)
	if err != nil {
		return nil, err
	}
	links := map[string]bool{}
	for _, l := range modes {
		if mode, f, _ := strings.Cut(l, "\t"); strings.HasPrefix(mode, "120000 ") {
			links[f] = true
		}
	}
	old := empty(t.root)
	for i, f := range changed {
		if text, was := blobs[specs[i]]; was {
			old.add(f, text, links[f])
		}
	}
	for i, f := range t.Files {
		if !slices.Contains(changed, f) {
			old.add(f, t.text[i], t.links[i])
		}
	}
	old.made, err = gitx.Generated(t.root, commit, old.Files)
	return old, err
}

// Borrowed is true for a path whose content is not this project's own work.
func Borrowed(f string) bool { return vendor.MatchString(f) || fixture.MatchString(f) }

// Own are the files of the repo that are its own work, committed or not.
func Own(root string) ([]string, error) {
	files, err := gitx.AllFiles(root)
	return slices.DeleteFunc(files, Borrowed), err
}

// IsTest is true for a test and for what it reads.
func IsTest(f string) bool { return tests.MatchString(f) }

// Prose is true for a text that people and agents read, and no machine runs.
func Prose(f string) bool { return doc.MatchString(f) }

// Past is true for what tells the history of the project, or its list of tasks.
func Past(f string) bool { return history.MatchString(f) || taskFile.MatchString(f) }

// Has is true for a file or a folder.
func (t *Tree) Has(p string) bool {
	_, file := t.index[p]
	return file || t.dirs[p]
}

var (
	binaryExt = regexp.MustCompile(`(?i)\.(png|jpe?g|gif|webp|avif|heic|ico|icns|pdf|woff2?|ttf|otf|eot|mp[34]|mov|webm|wav|ogg|zip|gz|tgz|7z|jar|wasm|docx?|xlsx?|pptx?|sqlite|db|psd|ai|fig|sketch|glb|gltf|bin|exe|dylib|so|a)$`)
	// history says what was true once: it uses nothing and may point at what is gone
	history   = regexp.MustCompile(`(?i)(^|/)(changelog|history|releases)[^/]*\.mdx?$|(^|/)(archived?|_archive_?|journal|task_completed|completed|changelog\.d)/`)
	doc       = regexp.MustCompile(`(?i)\.(mdx?|rst|adoc|txt)$`)
	vendor    = regexp.MustCompile(`(^|/)(node_modules|vendor|third_party|Pods)/`)
	generated = regexp.MustCompile(`(^|/)_?generated/|\.gen\.[^/]+$`)
	// what a project keeps to copy or to test with: its content is about somebody else
	fixture  = regexp.MustCompile(`(^|/)(_?templates?|fixtures?|__fixtures__|__mocks__|testdata|snapshots?|__snapshots__|evals?)/`)
	taskFile = regexp.MustCompile(`(^|/)TASK_[^/]*\.md$`)
)
