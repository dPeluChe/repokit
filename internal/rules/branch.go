package rules

import (
	"cmp"
	"fmt"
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

// Weaker finds what the diff since fork does to make a check pass without fixing the code. on is
// false when the project has the rule off, and had it off at the fork: no change turns off its own review.
func Weaker(root, version string, cfg *config.Config, fork, diff string) (found []Lowered, on bool) {
	var old *config.Config
	on = cfg.Enabled("lowered-bar")
	if strings.Contains(diff, config.File) {
		if before, err := gitx.Run(root, "show", fork+":"+config.File); err == nil {
			old, err = config.Parse([]byte(before), version)
			if err != nil {
				old = &config.Config{} // nobody can say what one that we cannot read had off
			}
			on = on || old.Enabled("lowered-bar")
		}
	}
	if !on {
		return nil, false
	}
	return append(Bar(diff), ConfigWeakened(old, cfg)...), true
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
	if had, has := before.Runners(), after.Runners(); len(had) > 0 && len(has) == 0 {
		add("the `ci.runners` list is gone, so a job can run anywhere")
	} else if len(had) > 0 {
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
