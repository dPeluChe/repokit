// Package rules holds the checks that need no project command.
package rules

import (
	"fmt"
	"path"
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

func syntaxOf(file string) syntax {
	c := [2]string{"/*", "*/"}
	base := path.Base(file)
	switch strings.ToLower(path.Ext(file)) {
	case ".py":
		return syntax{[]string{"#"}, [][2]string{{`"""`, `"""`}, {"'''", "'''"}}}
	case ".sql", ".lua", ".hs":
		return syntax{[]string{"--"}, [][2]string{c}}
	case ".sh", ".bash", ".zsh", ".rb", ".yml", ".yaml", ".toml", ".pl", ".r", ".ex", ".exs", ".nix", ".mk", ".conf", ".cfg", ".ini":
		return syntax{[]string{"#"}, nil}
	case ".html", ".vue", ".svelte", ".astro", ".xml":
		return syntax{[]string{"//"}, [][2]string{c, {"<!--", "-->"}}}
	}
	if strings.HasSuffix(base, "Makefile") || strings.HasSuffix(base, "Dockerfile") {
		return syntax{[]string{"#"}, nil}
	}
	return syntax{[]string{"//"}, [][2]string{c}}
}

// CodeLines counts lines of code: comments and blank lines are free, so nobody deletes a
// useful comment to fit the limit.
func CodeLines(file, content string) (code int) {
	syn, end := syntaxOf(file), ""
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

// Grown lists the files that pass the limit and that this change made longer: a legacy
// file somebody only touched is not today's problem.
func Grown(root, before, after string, files []string, limit int) ([]string, error) {
	var specs []string
	files = slices.DeleteFunc(slices.Clone(files), func(f string) bool {
		return notCode.MatchString(f) || strings.Contains(f, "\n")
	})
	for _, f := range files {
		specs = append(specs, after+":"+f, before+":"+f)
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
		now := CodeLines(f, blobs[after+":"+f])
		if was := CodeLines(f, blobs[before+":"+f]); now > limit && now > was {
			out = append(out, fmt.Sprintf("%s  %d lines of code, limit %d (+%d here)", f, now, limit, now-was))
		}
	}
	return out, nil
}
