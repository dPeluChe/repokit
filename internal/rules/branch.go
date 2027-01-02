package rules

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/gitx"
)

// StagedDiff is what the next commit changes.
func StagedDiff(root string) (string, error) { return changes(root, "--cached", nil) }

// BranchDiff is everything since base; env is the one of gitx.WithNewFiles.
func BranchDiff(root, base string, env []string) (string, error) { return changes(root, base, env) }

func changes(root, since string, env []string) (string, error) {
	plain, err := gitx.NoAttributes(root)
	if err != nil {
		return "", err
	}
	return gitx.RunWith(root, env, "", plain, "diff", "-U0", "--no-ext-diff", since)
}

// configAt is the config before a branch that changes it, or nil. One that we cannot read is empty: nobody can say
// what it had off.
func configAt(root, version, fork, diff string) *config.Config {
	if !strings.Contains(diff, config.File) {
		return nil
	}
	before, err := gitx.Run(root, "show", fork+":"+config.File)
	if err != nil {
		return nil
	}
	old, err := config.Parse([]byte(before), version)
	if err != nil {
		return &config.Config{}
	}
	return old
}

// Weaker finds what the diff since fork does to make a check pass without fixing the code. on is
// false when the project has the rule off, and had it off at the fork: no change turns off its own review.
func Weaker(root, version string, cfg *config.Config, fork, diff string) (found []Lowered, on bool) {
	old := configAt(root, version, fork, diff)
	on = cfg.Enabled("lowered-bar") || old != nil && old.Enabled("lowered-bar")
	if !on {
		return nil, false
	}
	return append(notTypes(root, Bar(root, diff)), ConfigWeakened(old, cfg)...), true
}

var (
	// a file that has something of its own called any: a schema, or any() of a library
	ownAny  = regexp.MustCompile(`\b(?:const|let|var|function)\s+any\b|\bimport\s*\{[^}]*\bany\b[^}]*\}`)
	anyUsed = regexp.MustCompile(`:\s*any\s*(?:[,}(]|$)`) // as the value of a key
)

// notTypes takes out the lines where `any` is that value and not the type.
func notTypes(root string, found []Lowered) []Lowered {
	own := map[string]bool{}
	return slices.DeleteFunc(found, func(l Lowered) bool {
		if l.Kind != "any" || anyType.MatchString(anyUsed.ReplaceAllString(l.Text, "")) {
			return false
		}
		if _, seen := own[l.File]; !seen {
			b, _ := os.ReadFile(filepath.Join(root, l.File))
			own[l.File] = ownAny.Match(b)
		}
		return own[l.File]
	})
}

// maxAllow is how long a new exception can last.
const maxAllow = 366 * 24 * time.Hour

// NewAllows are the exceptions that the branch brings. blanket are the ones for every file or for longer than a
// year: a branch must not go past its own review with one.
func NewAllows(root, version string, cfg *config.Config, fork, diff string) (fresh, blanket []string) {
	if cfg == nil || !strings.Contains(diff, config.File) {
		return nil, nil
	}
	var had []config.Allow
	if old := configAt(root, version, fork, diff); old != nil {
		had = old.Allow
	}
	latest := time.Now().Add(maxAllow).Format(time.DateOnly)
	for _, a := range cfg.Allow {
		if slices.Contains(had, a) {
			continue
		}
		text := fmt.Sprintf("%s in %s until %s: %s", a.Rule, a.Files, a.Until, a.Why)
		switch {
		case config.Match(a.Files, "any.file") && config.Match(a.Files, "any/folder/any.file"):
			blanket = append(blanket, text+"  (every file: name the ones it is for)")
		case a.Until > latest:
			blanket = append(blanket, text+"  (more than a year)")
		default:
			fresh = append(fresh, text)
		}
	}
	return fresh, blanket
}

// allowKinds are the names that an allow can use; lowered-bar is all of them.
var allowKinds = strings.Fields("lowered-bar suppression any test-skipped test-deleted assertions-lost threshold rule-weakened loosened gate-softened config")

// Useless are the allow entries that can never cover a finding.
func Useless(cfg *config.Config) (out []string) {
	if cfg == nil {
		return nil
	}
	for _, a := range cfg.Allow {
		if !slices.Contains(allowKinds, a.Rule) {
			out = append(out, fmt.Sprintf("rule: %s  there is no such kind: %s", a.Rule, strings.Join(allowKinds, ", ")))
		} else if !config.Valid(a.Files) {
			out = append(out, fmt.Sprintf("files: %s  is not a pattern", a.Files))
		}
	}
	return out
}

// Judge splits findings into the ones that block, the reasoned ones a reviewer should
// read, and the ones that a dated exception covers.
func Judge(cfg *config.Config, found []Lowered) (strict, reasoned, allowed []string) {
	today := time.Now().Format(time.DateOnly)
	for _, f := range found {
		switch {
		case f.Kind == Reasoned:
			reasoned = append(reasoned, f.String())
		case cfg.Allowed(f.Kind, f.File, today):
			allowed = append(allowed, f.String())
		default:
			strict = append(strict, f.String())
		}
	}
	return strict, reasoned, allowed
}

// ConfigWeakened compares the repo's own rules: a change may add checks, but dropping or
// editing one needs a person to agree.
func ConfigWeakened(before, after *config.Config) (out []Lowered) {
	add := func(text string) { out = append(out, Lowered{"config", config.File, text, 0}) }
	if before == nil {
		return nil
	}
	if after == nil {
		add("the file is gone")
		return out
	}
	for _, c := range before.Checks {
		now, ok := after.Find(c.Name)
		now.Heavy = c.Heavy // waiting for a turn checks the same
		if wider(now, c) {
			now.When = c.When
		}
		switch {
		case !ok:
			add("check " + c.Name + " removed")
		case now.Cmd == c.Cmd && now != c:
			add("check " + c.Name + " may run for fewer files, its `when` was: " + cmp.Or(c.When, "every file"))
		case now != c:
			add("check " + c.Name + " changed, it was: " + c.Cmd)
		}
	}
	for _, list := range []struct {
		name          string
		before, after []string
	}{{"commit", before.Commit, after.Commit}, {"push", before.Push, after.Push}} {
		for _, n := range missing(list.before, list.after) {
			add(n + " no longer runs on " + list.name)
		}
	}
	for _, r := range missing(after.Off, before.Off) {
		add("rule " + r + " turned off")
	}
	if len(before.Only) > 0 && len(after.Only) == 0 {
		add("the `only` list is gone, so any file can go in")
	}
	for _, r := range missing(before.Blocking(), after.Blocking()) {
		if after.Enabled(r) { // turned off is said above
			add(r + " no longer fails the gate")
		}
	}
	if had, has := before.Runners(), after.Runners(); len(had) > 0 {
		if len(has) == 0 {
			add("the `ci.runners` list is gone, so a job can run anywhere")
		}
		for _, r := range has {
			if !anyCase(had, r) {
				add("`ci.runners` now lets a job run on " + r)
			}
		}
	}
	return out // a raised limit is already a threshold finding
}

// wider is true when it is plain that now runs for every file that before did. Two globs that need more thought
// are for a person.
func wider(now, before config.Check) bool {
	if before.ReadsDocs() && !now.ReadsDocs() {
		return false
	}
	return !slices.ContainsFunc(either(before.When), func(b string) bool {
		return !slices.ContainsFunc(either(now.When), func(n string) bool {
			folder, all := strings.CutSuffix(n, "**")
			return n == b || n == "**" || all && strings.HasSuffix(folder, "/") && strings.HasPrefix(b, folder) && !strings.ContainsAny(folder, `{}[]\`)
		})
	})
}

// either splits `{a,b}`. One with another inside, a class or an escape stays whole: its commas may not split.
func either(when string) []string {
	if when == "" {
		return []string{"**"}
	}
	when = config.Glob(when)
	inside, opens := strings.CutPrefix(when, "{")
	inside, closes := strings.CutSuffix(inside, "}")
	if !opens || !closes || strings.ContainsAny(inside, `{}[]\`) {
		return []string{when}
	}
	return strings.Split(inside, ",")
}

func anyCase(list []string, s string) bool {
	return slices.ContainsFunc(list, func(l string) bool { return strings.EqualFold(l, s) })
}

func missing(from, in []string) (out []string) {
	has := map[string]bool{}
	for _, s := range in {
		has[s] = true
	}
	for _, s := range from {
		if !has[s] {
			out = append(out, s)
		}
	}
	return out
}
