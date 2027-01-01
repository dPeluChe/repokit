package tree

import (
	"net/url"
	"path"
	"slices"
	"strings"

	"github.com/dPeluChe/repokit/internal/config"
)

// decoded undoes %20 and the like; what is not an encoded URL stays as it is.
func decoded(ref string) string {
	if strings.Contains(ref, "%") {
		if plain, err := url.PathUnescape(ref); err == nil {
			return plain
		}
	}
	return ref
}

// name follows one reference: from the folder of the file first, then the longest tail of it
// that some file has. That covers aliases such as @/lib/x without reading any tsconfig.
func (s *scan) name(ref string) {
	ref, _, _ = strings.Cut(ref, "?")
	if at := strings.LastIndex(ref, "#"); at > 0 {
		ref = ref[:at]
	}
	ref = decoded(ref)
	alias := slices.ContainsFunc([]string{"./", "../", "@/", "~/", "/", "$lib/", "#"}, func(p string) bool { return strings.HasPrefix(ref, p) })
	plain := path.Join(".", strings.TrimLeft(strings.TrimPrefix(ref, "$lib/"), "@~#/"))
	for strings.HasPrefix(plain, "../") {
		plain = plain[3:]
	}
	try := [][2]string{{ref, plain}}
	if bare := jsExt.ReplaceAllString(ref, ""); bare != ref {
		try = append(try, [2]string{bare, jsExt.ReplaceAllString(plain, "")}) // TypeScript imports x.ts as ./x.js
	}
	for _, r := range try {
		here := path.Join(path.Dir(s.f), r[0])
		if to, ok := s.index[here]; ok {
			s.add([]int{to})
			return
		}
		if strings.Contains(r[0], "/") && s.add(s.whole(here)) {
			return
		}
	}
	for _, r := range try {
		many := strings.Contains(r[1], "/")
		for p, more := r[1], true; more; _, p, more = strings.Cut(p, "/") {
			// one word alone says too little: "next/link" is not our link.tsx
			if (strings.Contains(p, "/") || path.Ext(p) != "" && r[0] == ref || alias && many) && s.add(s.names[p]) {
				return
			}
		}
	}
	if !strings.Contains(plain, "/") && webCode.MatchString(s.f) {
		s.add(s.aliased(ref, plain))
	}
	if !strings.Contains(ref, "/") { // app.main:app
		s.add(s.only(s.names[strings.ReplaceAll(ref, ".", "/")], ".py"))
	}
}

// aliased follows "@/types" in the closest project that has it. Only its tsconfig knows if @ is the
// folder or its src: with both, both are in use.
func (s *scan) aliased(ref, name string) (out []int) {
	from := []string{"", "src"}
	switch {
	case strings.HasPrefix(ref, "$lib/"):
		from = []string{"lib", "src/lib"}
	case !strings.HasPrefix(ref, "@/") && !strings.HasPrefix(ref, "~/"):
		return nil
	}
	for d := path.Dir(s.f); ; d = path.Dir(d) {
		project := func(name string) bool { return s.Has(path.Join(d, name)) }
		if d == "." || project("package.json") || project("tsconfig.json") || project("jsconfig.json") {
			for _, src := range from {
				out = append(out, s.whole(path.Join(d, src, name))...)
			}
		}
		if d == "." || len(out) > 0 {
			return out
		}
	}
}

// whole are the files with exactly this path, the extension aside.
func (g *graph) whole(p string) (out []int) {
	for _, i := range g.names[p] {
		if bare := codeExt.ReplaceAllString(g.Files[i], ""); bare == p || path.Dir(bare) == p {
			out = append(out, i)
		}
	}
	return out
}

func (g *graph) only(files []int, ext string) (out []int) {
	for _, i := range files {
		if strings.HasSuffix(g.Files[i], ext) {
			out = append(out, i)
		}
	}
	return out
}

// folder remembers readdir("content/posts"): its files may be read without their names.
func (s *scan) folder(ref string) {
	var found []string
	plain := path.Join(".", strings.TrimLeft(ref, "@~#./"))
	if here := path.Join(path.Dir(s.f), ref); strings.Contains(ref, "/") && s.dirs[here] && here != "." {
		found = []string{here}
	} else {
		for _, d := range s.folders[plain] {
			if d == plain || strings.Contains(plain, "/") {
				found = append(found, d)
			}
		}
	}
	if len(found) > 0 && s.isReader() {
		s.opens = append(s.opens, found...)
	}
}

// glob adds the files a pattern or a name built from parts can reach; from is the file whose
// folder it starts at.
func (s *scan) glob(from, ref string) {
	for strings.HasPrefix(ref, "*/") { // $DIR/prompts/$STEP.json
		ref = ref[2:]
	}
	before, _, _ := strings.Cut(ref, "*")
	if strings.Contains(before, "://") || strings.HasPrefix(ref, "**") {
		return
	}
	here, tail := path.Join(path.Dir(from), ref), strings.TrimLeft(ref, "@~#./")
	if !strings.Contains(before, "/") { // `${step}.schema.json` is a file near this one
		if strings.Contains(ref, "/") || path.Ext(ref) == "" {
			return
		}
		near := path.Dir(from)
		if up := path.Dir(near); up != "." {
			near = up
		}
		here = path.Join(near, "**", ref)
	}
	if !strings.Contains(before, "/") || strings.HasPrefix(tail, "*") {
		tail = ""
	}
	key := here + "\n" + tail
	if hits, ok := s.globs.Load(key); ok {
		s.add(hits.([]int))
		return
	}
	var hits []int
	end := ref[strings.LastIndex(ref, "*")+1:]
	near := strings.Trim(path.Base(strings.TrimSuffix(before, "/")), ".") // a cheap test before the real match
	for to, file := range s.Files {
		if !strings.Contains(file, near) || path.Ext(end) != "" && !strings.HasSuffix(file, end) {
			continue
		}
		if config.Match(here, file) || tail != "" && (config.Match("**/"+tail, file) || config.Match("**/"+tail+".*", file)) {
			hits = append(hits, to)
		}
	}
	s.globs.Store(key, hits)
	s.add(hits)
}

// oddNames looks for the names no pattern above can read, such as "my photo (1).png".
func (g *graph) oddNames() {
	var read []int
	for to, f := range g.Files {
		base := path.Base(f)
		if len(g.from[to]) > 0 || !strings.ContainsAny(base, " ()[]{}&,;'!=") {
			continue
		}
		if read == nil {
			for i := range g.text {
				if !g.silent(g.Files[i]) {
					read = append(read, i)
				}
			}
		}
		spaces := strings.ReplaceAll(base, " ", "%20")
		spelled := slices.Compact([]string{base, spaces})
		for _, i := range read {
			if i != to && slices.ContainsFunc(spelled, func(s string) bool { return strings.Contains(g.text[i], s) }) {
				g.from[to][i] = true
			}
		}
	}
}
