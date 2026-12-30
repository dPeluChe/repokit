package migrate

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// lefthook takes flowkit's part out of one file and returns what the project still uses of it.
func (p *plan) lefthook(file string) (left string, err error) {
	b, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return "", fmt.Errorf("%s: %w", p.short(file), err)
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return "", nil
	}
	top := doc.Content[0]
	e := &edit{lines: strings.SplitAfter(strings.TrimRight(string(b), "\n")+"\n", "\n")}
	said := comments(&doc)
	e.lines = e.lines[:len(e.lines)-1]
	own := false
	for i := 0; i+1 < len(top.Content); {
		key, value := top.Content[i], top.Content[i+1]
		end := next(top.Content, i+2, len(e.lines)+1)
		before := len(value.Content)
		switch key.Value {
		case "remotes":
			e.items(value, end, func(n *yaml.Node) bool { return strings.Contains(field(n, "git_url"), remote) })
		case "extends":
			e.items(value, end, func(n *yaml.Node) bool { return strings.Contains(n.Value, "lefthook-base.yml") })
		default:
			e.unlock(value, end)
		}
		if before > 0 && len(value.Content) == 0 {
			e.cut(key.Line, end)
			top.Content = slices.Delete(top.Content, i, i+2)
			continue
		}
		empty := value.Kind != yaml.ScalarNode && len(value.Content) == 0
		own = own || !empty && !slices.Contains([]string{"output", "min_version", "colors", "no_tty", "skip_output"}, key.Value)
		i += 2
	}
	switch {
	case !e.found && own:
		return string(b), nil
	case !e.found:
		return "", nil
	case !own:
		p.remove(file, "it only wired flowkit")
		return "", nil
	}
	if left, err = e.text(&doc); err != nil {
		return "", fmt.Errorf("%s: %w", p.short(file), err)
	}
	what := "edit " + p.short(file) + "  drop flowkit, keep the project's own jobs"
	if e.again {
		what += ". A list on one line changes, so the whole file is written again, without its blank lines"
	}
	if gone := missing(said, left); len(gone) > 0 {
		what += ". These comments go too:\n        " + strings.Join(gone, "\n        ")
	}
	p.add(what, func() error { return os.WriteFile(file, []byte(left), 0o644) })
	return left, nil
}

// edit takes whole lines out of a YAML file: writing it again would lose its blank lines.
type edit struct {
	lines []string // an empty one was taken out
	found bool
	again bool // written by the encoder
}

func next(nodes []*yaml.Node, i, end int) int {
	if i < len(nodes) {
		return nodes[i].Line
	}
	return end
}

// items drops the ones of a list that match; end is the line after the list.
func (e *edit) items(list *yaml.Node, end int, is func(*yaml.Node) bool) {
	var keep []*yaml.Node
	for i, n := range list.Content {
		if is(n) {
			e.found = true
			e.cut(n.Line, next(list.Content, i+1, end))
		} else {
			keep = append(keep, n)
		}
	}
	list.Content = keep
}

// unlock drops the job lock-root of a hook, and all of the hook when nothing else runs in it.
func (e *edit) unlock(hook *yaml.Node, end int) {
	i := at(hook, "jobs")
	if i < 0 {
		return
	}
	jobs, to := hook.Content[i+1], next(hook.Content, i+2, end)
	before := len(jobs.Content)
	e.items(jobs, to, func(n *yaml.Node) bool { return field(n, "name") == "lock-root" })
	if before > 0 && len(jobs.Content) == 0 {
		e.cut(hook.Content[i].Line, to)
		hook.Content = slices.Delete(hook.Content, i, i+2)
		if !runs(hook) {
			hook.Content = nil
		}
	}
}

func isComment(l string) bool { return strings.HasPrefix(strings.TrimSpace(l), "#") }

func indent(l string) int { return len(l) - len(strings.TrimLeft(l, " ")) }

// cut takes out the lines from one key or item up to the next, whose comments stay with it.
func (e *edit) cut(from, to int) {
	if from >= to {
		return
	}
	ofNext := func(l string) bool {
		return l != "" && strings.TrimSpace(l) == "" || isComment(l) && indent(l) <= indent(e.lines[from-1])
	}
	for to-1 > from && ofNext(e.lines[to-2]) {
		to--
	}
	clear(e.lines[from-1 : to-1])
}

// aboutFlowkit is a comment that explains what goes away.
var aboutFlowkit = regexp.MustCompile(`flowkit|` + remote + `|lock-root|WORKSPACE_INDEX`)

// text is the file without what went. It has to mean the same as doc: a list on one line cannot lose
// a line, and then doc is written again.
func (e *edit) text(doc *yaml.Node) (string, error) {
	var want any
	if err := doc.Decode(&want); err != nil {
		return "", err
	}
	same := func(text string) bool {
		var got any
		return yaml.Unmarshal([]byte(text), &got) == nil && reflect.DeepEqual(got, want)
	}
	if text := e.join(); same(text) {
		return e.explained(text, same), nil
	}
	var b strings.Builder
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return "", err
	}
	if !same(b.String()) {
		return "", errors.New("take flowkit out of it by hand: it cannot be edited without changing the rest")
	}
	e.again = true
	return b.String(), nil
}

// comments are the lines of every comment of a file. A script inside it has its own, and those are not.
func comments(n *yaml.Node) (out []string) {
	for _, text := range []string{n.HeadComment, n.LineComment, n.FootComment} {
		if text != "" {
			out = append(out, strings.Split(text, "\n")...)
		}
	}
	for _, c := range n.Content {
		out = append(out, comments(c)...)
	}
	return out
}

func missing(comments []string, text string) (gone []string) {
	for _, c := range comments {
		if c = strings.TrimSpace(c); strings.Trim(c, "# ") != "" && !strings.Contains(text, c) {
			gone = append(gone, c)
		}
	}
	return gone
}

// explained takes out the comments about flowkit. A line of a script can look like one: then the file
// would not mean the same.
func (e *edit) explained(text string, same func(string) bool) string {
	for from := 0; from < len(e.lines); from++ {
		to := from
		for to < len(e.lines) && isComment(e.lines[to]) {
			to++
		}
		if block := slices.Clone(e.lines[from:to]); aboutFlowkit.MatchString(strings.Join(block, "")) {
			clear(e.lines[from:to])
			if without := e.join(); same(without) {
				text = without
			} else {
				copy(e.lines[from:to], block)
			}
		}
		from = max(from, to-1)
	}
	return text
}

// join leaves one blank line where something went, not two.
func (e *edit) join() string {
	var out strings.Builder
	last, joint := "", false
	for _, l := range e.lines {
		blank := strings.TrimSpace(l) == ""
		if l == "" {
			joint = true
		} else if !joint || !blank || last != "" && strings.TrimSpace(last) != "" {
			out.WriteString(l)
			last, joint = l, false
		}
	}
	return strings.TrimRight(out.String(), "\r\n") + "\n"
}

// runs says whether a hook still has something to run besides its settings. A merge can bring anything.
func runs(hook *yaml.Node) bool {
	return slices.ContainsFunc([]string{"jobs", "commands", "scripts", "<<"}, func(key string) bool { return at(hook, key) >= 0 })
}

// at is where a mapping has a key, or -1.
func at(n *yaml.Node, key string) int {
	for i := 0; i+1 < len(n.Content) && n.Kind == yaml.MappingNode; i += 2 {
		if n.Content[i].Value == key {
			return i
		}
	}
	return -1
}

func field(n *yaml.Node, key string) string {
	if i := at(n, key); i >= 0 {
		return n.Content[i+1].Value
	}
	return ""
}
