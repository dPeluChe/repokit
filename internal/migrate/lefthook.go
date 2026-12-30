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
	e := &edit{lines: strings.SplitAfter(string(b), "\n"), gone: map[int]bool{}}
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
		return "", err
	}
	p.add("edit "+p.short(file)+"  drop flowkit and the comments about it, keep the project's own jobs", func() error {
		return os.WriteFile(file, []byte(left), 0o644)
	})
	return left, nil
}

// edit takes whole lines out of a YAML file: writing it again would lose its blank lines.
type edit struct {
	lines []string
	gone  map[int]bool // from 1, as yaml counts them
	found bool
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
	for i := 0; i+1 < len(hook.Content) && hook.Kind == yaml.MappingNode; i += 2 {
		if hook.Content[i].Value != "jobs" {
			continue
		}
		jobs, to := hook.Content[i+1], next(hook.Content, i+2, end)
		before := len(jobs.Content)
		e.items(jobs, to, func(n *yaml.Node) bool { return field(n, "name") == "lock-root" })
		if before == len(jobs.Content) {
			return
		}
		if len(jobs.Content) == 0 {
			e.cut(hook.Content[i].Line, to)
			hook.Content = slices.Delete(hook.Content, i, i+2)
		}
		if !runs(hook) {
			hook.Content = nil
		}
		return
	}
}

// aboutFlowkit is a comment that explains what goes away.
var aboutFlowkit = regexp.MustCompile(`flowkit|` + remote + `|lock-root|WORKSPACE_INDEX`)

// cut marks the lines from one key or item up to the next, whose comments stay with it.
func (e *edit) cut(from, to int) {
	indent := func(l string) int { return len(l) - len(strings.TrimLeft(l, " ")) }
	comment := func(n int) bool { return strings.HasPrefix(strings.TrimSpace(e.lines[n-1]), "#") }
	ofNext := func(n int) bool {
		l := e.lines[n-1]
		return strings.TrimSpace(l) == "" || comment(n) && indent(l) <= indent(e.lines[from-1])
	}
	for to-1 > from && ofNext(to-1) {
		to--
	}
	for n := from; n < to; n++ {
		e.gone[n] = true
	}
	first := from
	for first > 1 && comment(first-1) {
		first--
	}
	e.explains(first, from)
}

func (e *edit) explains(from, to int) {
	if aboutFlowkit.MatchString(strings.Join(e.lines[from-1:to-1], "")) {
		for n := from; n < to; n++ {
			e.gone[n] = true
		}
	}
}

// text is the file without the lines that went, or doc written again when that is not the same YAML.
func (e *edit) text(doc *yaml.Node) (string, error) {
	for from := 1; from <= len(e.lines); from++ {
		to := from
		for to <= len(e.lines) && strings.HasPrefix(e.lines[to-1], "#") {
			to++
		}
		if to > from {
			e.explains(from, to)
			from = to
		}
	}
	var out []string
	blank := func(l string) bool { return strings.TrimSpace(l) == "" }
	joint := false
	for i, l := range e.lines {
		if e.gone[i+1] {
			joint = true
		} else if !joint || !blank(l) || len(out) > 0 && !blank(out[len(out)-1]) {
			out = append(out, l)
			joint = false
		}
	}
	text := strings.TrimRight(strings.Join(out, ""), "\n") + "\n"
	var b strings.Builder
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return "", err
	}
	var want, got any
	if err := yaml.Unmarshal([]byte(b.String()), &want); err != nil {
		return "", err
	}
	if yaml.Unmarshal([]byte(text), &got) != nil || !reflect.DeepEqual(got, want) {
		return b.String(), nil
	}
	return text, nil
}

// runs says whether a hook still has something to run besides its settings.
func runs(hook *yaml.Node) bool {
	for i := 0; i < len(hook.Content); i += 2 {
		if slices.Contains([]string{"jobs", "commands", "scripts"}, hook.Content[i].Value) {
			return true
		}
	}
	return false
}

func field(n *yaml.Node, key string) string {
	for i := 0; i+1 < len(n.Content) && n.Kind == yaml.MappingNode; i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1].Value
		}
	}
	return ""
}
