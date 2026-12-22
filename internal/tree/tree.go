// Package tree looks at a repo as a whole: which files nobody uses, and which docs point at
// something that is not there.
package tree

import (
	"bytes"
	"os"
	"path"
	"path/filepath"
	"regexp"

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
}

func Read(root string) (*Tree, error) {
	tracked, err := gitx.Files(root, "ls-files", "-z")
	if err != nil {
		return nil, err
	}
	fresh, err := gitx.NewFiles(root)
	if err != nil {
		return nil, err
	}
	t := &Tree{root: root, index: map[string]int{}, dirs: map[string]bool{".": true}, text: map[int]string{}, links: map[int]bool{}}
	for _, f := range append(tracked, fresh...) {
		info, err := os.Lstat(filepath.Join(root, f))
		if _, twice := t.index[f]; twice || err != nil || info.IsDir() {
			continue
		}
		i := len(t.Files)
		t.Files, t.index[f] = append(t.Files, f), i
		for d := path.Dir(f); !t.dirs[d]; d = path.Dir(d) {
			t.dirs[d] = true
		}
		t.links[i] = !info.Mode().IsRegular()
		if !t.links[i] && info.Size() <= maxText && !binaryExt.MatchString(f) {
			b, err := os.ReadFile(filepath.Join(root, f))
			if err != nil {
				return nil, err
			}
			if !bytes.Contains(b[:min(len(b), 8000)], []byte{0}) {
				t.text[i] = string(b)
			}
		}
	}
	return t, nil
}

func (t *Tree) has(p string) bool {
	_, file := t.index[p]
	return file || t.dirs[p]
}

var (
	binaryExt = regexp.MustCompile(`(?i)\.(png|jpe?g|gif|webp|avif|heic|ico|icns|pdf|woff2?|ttf|otf|eot|mp[34]|mov|webm|wav|ogg|zip|gz|tgz|7z|jar|wasm|docx?|xlsx?|pptx?|sqlite|db|psd|ai|fig|sketch|glb|gltf|bin|exe|dylib|so|a)$`)
	// history says what was true once: it uses nothing and may point at what is gone
	history = regexp.MustCompile(`(?i)(^|/)(changelog|history|releases)[^/]*\.mdx?$|(^|/)(archived?|_archive_?|journal|task_completed|completed|changelog\.d)/`)
	doc     = regexp.MustCompile(`(?i)\.(mdx?|rst|adoc|txt)$`)
	vendor  = regexp.MustCompile(`(^|/)(node_modules|vendor|third_party|Pods)/`)
)
