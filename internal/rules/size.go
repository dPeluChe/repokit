// Package rules holds the checks that need no project command.
package rules

import (
	"bytes"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/dPeluChe/repokit/internal/gitx"
)

// Not code to split: lockfiles, generated files, data, docs and binaries.
var notCode = regexp.MustCompile(`(?i)(^|/)(package-lock\.json|yarn\.lock|pnpm-lock\.yaml|composer\.lock|go\.sum)$|\.min\.|\.map$|\.snap$|_generated|/generated/|\.d\.ts$|\.(md|mdx|markdown|rst|adoc|txt|json|jsonl|csv|tsv|ipynb|xcstrings|po)$|\.(svg|png|jpe?g|gif|webp|ico|pdf|woff2?|ttf|eot|mp4|mov|zip|gz|tgz|lock)$`)

type syntax struct {
	line   []string
	blocks [][2]string
}

// Dockerfile.prod and Makefile.local are named by how they start, and .gitignore is all name
var hashNamed = regexp.MustCompile(`(^|[._-])(Docker|Container|Make)file($|[._-])|^\.?[^.]+$`)

func syntaxOf(file, content string) syntax {
	c := [2]string{"/*", "*/"}
	base, ext := path.Base(file), strings.ToLower(path.Ext(file))
	// a script with no extension says in its first line what runs it
	if first, _, _ := strings.Cut(content, "\n"); strings.HasPrefix(first, "#!") && hashNamed.MatchString(base) {
		switch {
		case strings.Contains(first, "python"):
			ext = ".py"
		case strings.Contains(first, "node"), strings.Contains(first, "deno"), strings.Contains(first, "bun"):
			ext = ".js"
		default:
			ext = ".sh"
		}
	}
	switch ext {
	case ".js":
		return syntax{[]string{"//", "#!"}, [][2]string{c}}
	case ".tf", ".hcl":
		return syntax{[]string{"#", "//"}, [][2]string{c}}
	case ".py":
		return syntax{[]string{"#"}, [][2]string{{`"""`, `"""`}, {"'''", "'''"}}}
	case ".sql", ".lua", ".hs":
		return syntax{[]string{"--"}, [][2]string{c}}
	case ".sh", ".bash", ".zsh", ".fish", ".bats", ".ps1", ".rb", ".yml", ".yaml", ".toml", ".pl", ".r", ".ex", ".exs", ".nix", ".mk", ".conf", ".cfg", ".ini":
		return syntax{[]string{"#"}, nil}
	case ".html", ".vue", ".svelte", ".astro", ".xml":
		return syntax{[]string{"//"}, [][2]string{c, {"<!--", "-->"}}}
	}
	if hashNamed.MatchString(base) && base != "Jenkinsfile" {
		return syntax{[]string{"#"}, nil}
	}
	return syntax{[]string{"//"}, [][2]string{c}}
}

// codeLines counts lines of code: comments and blank lines are free, so nobody deletes a
// useful comment to fit the limit.
func codeLines(file, content string) (code int) {
	syn, end := syntaxOf(file, content), ""
lines:
	for l := range strings.SplitSeq(content, "\n") {
		l = strings.TrimSpace(l)
		if end != "" {
			if strings.Contains(l, end) {
				end = ""
			}
			continue
		}
		if l == "" {
			continue
		}
		for _, b := range syn.blocks {
			if rest, ok := strings.CutPrefix(l, b[0]); ok {
				if !strings.Contains(rest, b[1]) {
					end = b[1]
				}
				continue lines
			}
		}
		if slices.ContainsFunc(syn.line, func(p string) bool { return strings.HasPrefix(l, p) }) {
			continue
		}
		code++
	}
	return code
}

// Long lists the files on disk with more lines of code than this, the longest first.
func Long(root string, files []string, over int) (out []string) {
	type long struct {
		file  string
		lines int
	}
	var all []long
	for _, f := range files {
		if notCode.MatchString(f) {
			continue
		}
		b, _ := os.ReadFile(filepath.Join(root, f)) // a deleted file has no lines
		if bytes.IndexByte(b[:min(len(b), 8000)], 0) >= 0 {
			continue
		}
		if n := codeLines(f, string(b)); n > over {
			all = append(all, long{f, n})
		}
	}
	slices.SortStableFunc(all, func(a, b long) int { return b.lines - a.lines })
	for _, l := range all {
		out = append(out, fmt.Sprintf("%5d  %s", l.lines, l.file))
	}
	return out
}

// WorkTree, as the after of Grown, is the files on disk.
const WorkTree = "worktree"

// Grown lists the files that pass the limit and that this change made longer: a legacy
// file somebody only touched is not today's problem.
func Grown(root, before, after string, files []string, limit int) ([]string, error) {
	var specs []string
	files = slices.DeleteFunc(slices.Clone(files), func(f string) bool {
		return notCode.MatchString(f) || strings.Contains(f, "\n")
	})
	for _, f := range files {
		specs = append(specs, before+":"+f)
		if after != WorkTree {
			specs = append(specs, after+":"+f)
		}
	}
	if len(specs) == 0 {
		return nil, nil
	}
	blobs, err := gitx.Blobs(root, specs)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, f := range files {
		text := blobs[after+":"+f]
		if after == WorkTree {
			b, _ := os.ReadFile(filepath.Join(root, f)) // a deleted file has no lines
			text = string(b)
		}
		now := codeLines(f, text)
		if was := codeLines(f, blobs[before+":"+f]); now > limit && now > was {
			out = append(out, fmt.Sprintf("%s  %d lines of code, limit %d (+%d here)", f, now, limit, now-was))
		}
	}
	return out, nil
}
