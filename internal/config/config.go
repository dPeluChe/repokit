// Package config reads .repokit.yml, the one file a project commits.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/bmatcuk/doublestar/v4"
	"gopkg.in/yaml.v3"
)

const (
	File             = ".repokit.yml"
	DefaultFileLines = 500
)

// optional are the rules a project may turn off. Secrets is not one of them: a false
// positive goes in .gitleaksignore, one finding at a time.
var optional = append([]string{"env-files", "agent-signature", "lowered-bar", "default-branch", "lockfile", "docs", "done-tasks", "agent-notes"}, notes...)

// notes are the rules of the gate that only say something, and that `block` turns into a failure.
var notes = []string{"file-size", "doc-links", "orphans", "swallowed-errors", "stop-by-name", "ci-timeout", "ci-hardening", "data-files"}

type Check struct {
	Name string `yaml:"-"`
	Cmd  string `yaml:"run"`
	When string `yaml:"when,omitempty"`
	// Heavy checks of this machine run one at a time
	Heavy bool `yaml:"heavy,omitempty"`
}

// Allow is an exception to lowered-bar. It always ends.
type Allow struct {
	Rule  string `yaml:"rule"`
	Files string `yaml:"files"`
	Until string `yaml:"until"`
	Why   string `yaml:"why"`
}

// UnmarshalYAML says what is wrong in the words of the file: the decoder names types of Go.
func (a *Allow) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: an allow entry has rule, files, until and why", n.Line)
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		key, value := n.Content[i], n.Content[i+1]
		if !slices.Contains([]string{"rule", "files", "until", "why"}, key.Value) {
			return fmt.Errorf("line %d: %q is not part of an allow entry: it has rule, files, until and why", key.Line, key.Value)
		}
		if value.Kind == yaml.SequenceNode || value.Kind == yaml.MappingNode {
			return fmt.Errorf("line %d: %s of an allow entry is one text, not a list: for several files, \"src/{a,b}.ts\" or one entry each", key.Line, key.Value)
		}
	}
	type plain Allow
	return n.Decode((*plain)(a))
}

type Limits struct {
	FileLines int `yaml:"file_lines,omitempty"`
	// Enforce makes the gate fail for a file over the limit that the branch made longer
	Enforce bool `yaml:"enforce,omitempty"`
}

type CI struct {
	// Runners are the labels that a new job may run on
	Runners []string `yaml:"runners,omitempty,flow"`
}

type Config struct {
	MinVersion string   `yaml:"min_version,omitempty"`
	Checks     Checks   `yaml:"checks,omitempty"`
	Commit     []string `yaml:"commit,omitempty,flow"`
	Push       []string `yaml:"push,flow"`
	Parallel   []string `yaml:"parallel,omitempty,flow"`
	Limits     Limits   `yaml:"limits,omitempty"`
	Off        []string `yaml:"off,omitempty,flow"`
	Block      []string `yaml:"block,omitempty,flow"`
	CI         CI       `yaml:"ci,omitempty"`
	Allow      []Allow  `yaml:"allow,omitempty"`
	Only       []string `yaml:"only,omitempty"`
	Keep       []string `yaml:"keep,omitempty"`
	Elsewhere  []string `yaml:"elsewhere,omitempty"`
}

// Checks keeps the order of the file.
type Checks []Check

func (c *Checks) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.MappingNode {
		return errors.New("checks must be `name: command` lines")
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		ch, v := Check{Name: n.Content[i].Value}, n.Content[i+1]
		switch {
		case v.Kind == yaml.MappingNode:
			for j := 0; j < len(v.Content); j += 2 {
				if k := v.Content[j].Value; !slices.Contains([]string{"run", "when", "heavy"}, k) {
					return fmt.Errorf("check %q takes run, when and heavy, not %q", ch.Name, k)
				}
			}
			if err := v.Decode(&ch); err != nil {
				return err
			}
		case v.Kind == yaml.ScalarNode && v.Tag != "!!null":
			ch.Cmd = v.Value
		}
		if strings.TrimSpace(ch.Cmd) == "" {
			return fmt.Errorf("check %q needs a command", ch.Name)
		}
		if !doublestar.ValidatePattern(ch.When) {
			return fmt.Errorf("check %q: bad pattern %q", ch.Name, ch.When)
		}
		*c = append(*c, ch)
	}
	return nil
}

func (c Checks) MarshalYAML() (any, error) {
	m := &yaml.Node{Kind: yaml.MappingNode}
	for _, ch := range c {
		v := &yaml.Node{Kind: yaml.ScalarNode, Value: ch.Cmd}
		if ch.When != "" || ch.Heavy {
			if err := v.Encode(ch); err != nil {
				return nil, err
			}
		}
		m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: ch.Name}, v)
	}
	return m, nil
}

// Load returns nil without error when the repo has no config.
func Load(root, version string) (*Config, error) {
	b, err := os.ReadFile(filepath.Join(root, File))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return Parse(b, version)
}

func Parse(b []byte, version string) (*Config, error) {
	// min_version first: an old repokit must say it is old, not "unknown key"
	var min struct {
		MinVersion string `yaml:"min_version"`
	}
	if err := yaml.Unmarshal(b, &min); err != nil {
		return nil, fmt.Errorf("%s: %w", File, err)
	}
	if Older(version, min.MinVersion) {
		return nil, fmt.Errorf("this repo needs repokit %s or newer and this is %s: run `repokit update`", min.MinVersion, version)
	}
	c := &Config{}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(c); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s: %w", File, err)
	}
	if c.Push == nil {
		for _, name := range []string{"lint", "typecheck"} {
			if _, ok := c.Find(name); ok {
				c.Push = append(c.Push, name)
			}
		}
	}
	if err := c.validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", File, err)
	}
	return c, nil
}

func (c *Config) validate() error {
	seen := map[string]bool{}
	for _, ch := range c.Checks {
		if seen[ch.Name] {
			return fmt.Errorf("check %q appears twice", ch.Name)
		}
		if strings.HasPrefix(ch.Name, "-") || strings.ContainsFunc(ch.Name, unicode.IsControl) { // repokit puts it in commands for a person to copy
			return fmt.Errorf("check %q: a name is one line, with no control characters, and does not begin with -", ch.Name)
		}
		seen[ch.Name] = true
	}
	for _, name := range slices.Concat(c.Commit, c.Push, c.Parallel) {
		if !seen[name] {
			return fmt.Errorf("%q is not in checks", name)
		}
	}
	for _, rule := range c.Off {
		if !slices.Contains(optional, rule) {
			return fmt.Errorf("%q cannot be turned off; off accepts: %s", rule, strings.Join(optional, ", "))
		}
	}
	for _, rule := range c.Block {
		if !slices.Contains(notes, rule) {
			return fmt.Errorf("%q is not a note of the gate; block accepts: %s", rule, strings.Join(notes, ", "))
		}
		if slices.Contains(c.Off, rule) {
			return fmt.Errorf("%q is in off and in block", rule)
		}
	}
	for _, a := range c.Allow {
		if _, err := time.Parse(time.DateOnly, a.Until); err != nil || a.Why == "" || a.Rule == "" || a.Files == "" {
			return errors.New("each allow entry needs rule, files, why and until (YYYY-MM-DD)")
		}
	}
	for _, p := range slices.Concat(c.Only, c.Keep, c.Elsewhere) {
		if !doublestar.ValidatePattern(p) {
			return fmt.Errorf("bad pattern %q in only, keep or elsewhere", p)
		}
	}
	return nil
}

func (c *Config) Find(name string) (Check, bool) {
	if c != nil {
		for _, ch := range c.Checks {
			if ch.Name == name {
				return ch, true
			}
		}
	}
	return Check{}, false
}

// Names lists the checks by name.
func Names(checks []Check) (out []string) {
	for _, c := range checks {
		out = append(out, c.Name)
	}
	return out
}

// Quick are the checks of the hooks, the ones the project keeps short.
func (c *Config) Quick() (out []Check) {
	for _, ch := range c.Checks {
		if slices.Contains(c.Commit, ch.Name) || slices.Contains(c.Push, ch.Name) {
			out = append(out, ch)
		}
	}
	return out
}

// Named are the checks with these names.
func (c *Config) Named(names []string) (out []Check) {
	for _, n := range names {
		ch, _ := c.Find(n)
		out = append(out, ch)
	}
	return out
}

// Needed splits the checks by whether these files call for them.
func Needed(checks []Check, files []string) (run, skip []Check) {
	for _, c := range checks {
		if c.When == "" || slices.ContainsFunc(files, func(f string) bool { return Match(c.When, f) }) {
			run = append(run, c)
		} else {
			skip = append(skip, c)
		}
	}
	return run, skip
}

// docWhen is a `when` that asks for docs on purpose. `web/**` is about the code in it, also when its README changes.
var docWhen = regexp.MustCompile(`^\*\*(/\*)?$|[.{,]md\b|(^|[/{,])docs([/,}]|$)`)

// IsLint goes by the name: nothing else says what a command is for.
func (c Check) IsLint() bool { return c.Name == "lint" || strings.HasPrefix(c.Name, "lint-") }

// IsTypes is the same for a check of types.
func (c Check) IsTypes() bool { return strings.HasPrefix(c.Name, "typecheck") }

// ReadsDocs is true for a check that also has to run when only docs changed.
func (c Check) ReadsDocs() bool { return docWhen.MatchString(c.When) }

// Due are the checks that a change asks for. One of only docs asks for the ones that read them.
func Due(checks []Check, files []string) []Check {
	if OnlyDocs(files) {
		checks = slices.DeleteFunc(slices.Clone(checks), func(c Check) bool { return !c.ReadsDocs() })
	}
	run, _ := Needed(checks, files)
	return run
}

// OnlyDocs is a change that no check needs to look at, unless it asks for docs.
func OnlyDocs(files []string) bool {
	return !slices.ContainsFunc(files, func(f string) bool { return filepath.Ext(f) != ".md" })
}

// Enabled is true for every rule in a repo without config.
func (c *Config) Enabled(rule string) bool { return c == nil || !slices.Contains(c.Off, rule) }

// Blocking are the notes that fail the gate in this repo.
func (c *Config) Blocking() []string {
	if c == nil {
		return nil
	}
	if c.Limits.Enforce && !slices.Contains(c.Block, "file-size") {
		return append(slices.Clone(c.Block), "file-size")
	}
	return c.Block
}

// Runners are the labels that a new CI job may run on. With none, any.
func (c *Config) Runners() []string {
	if c == nil {
		return nil
	}
	return c.CI.Runners
}

func (c *Config) FileLines() int {
	if c == nil || c.Limits.FileLines <= 0 {
		return DefaultFileLines
	}
	return c.Limits.FileLines
}

// Allowed says whether an exception that has not expired covers the finding.
func (c *Config) Allowed(kind, file, today string) bool {
	if c == nil {
		return false
	}
	return slices.ContainsFunc(c.Allow, func(a Allow) bool {
		return a.Until >= today && (a.Rule == kind || a.Rule == "lowered-bar") && Match(a.Files, file)
	})
}

// Takes is false for a file outside the `only` list.
func (c *Config) Takes(file string) bool {
	return c == nil || len(c.Only) == 0 || file == File ||
		slices.ContainsFunc(c.Only, func(p string) bool { return Match(p, file) })
}

// Kept are the files `orphans` must take as used.
func (c *Config) Kept() []string {
	if c == nil {
		return nil
	}
	return c.Keep
}

// Away are the paths that the docs name and that are not in this repo on purpose.
func (c *Config) Away() []string {
	if c == nil {
		return nil
	}
	return c.Elsewhere
}

// Match is a glob where ** crosses folders; "docs/" is everything under docs.
func Match(pattern, file string) bool {
	ok, _ := doublestar.Match(Glob(pattern), file)
	return ok
}

// Valid is false for a pattern that matches nothing because of how it is written.
func Valid(pattern string) bool { return doublestar.ValidatePattern(Glob(pattern)) }

// Glob is the pattern as it is matched.
func Glob(pattern string) string {
	if strings.HasSuffix(pattern, "/") {
		pattern += "**"
	}
	return strings.TrimPrefix(pattern, "./")
}

// Older compares versions; a dev build is never old.
func Older(have, need string) bool {
	h, okH := parts(have)
	n, okN := parts(need)
	return okH && okN && slices.Compare(h, n) < 0
}

func parts(v string) ([]int, bool) {
	core, _, _ := strings.Cut(strings.TrimPrefix(v, "v"), "-")
	var out []int
	for _, p := range strings.Split(core, ".") {
		i, err := strconv.Atoi(p)
		if err != nil {
			return nil, false
		}
		out = append(out, i)
	}
	return out, true
}
