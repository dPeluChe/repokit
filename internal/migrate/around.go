package migrate

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/detect"
	"github.com/dPeluChe/repokit/internal/gitx"
	"github.com/dPeluChe/repokit/internal/tree"
)

const maxCallers = 10

var call = regexp.MustCompile(`\bflowkit (changelog|check|ci|floor-guard|gate|harness|hooks|ios-compare|janitor|prune|screen-map|seo-live|unhook|upgrade|workspace|[a-z]+-(?:scan|health))\b`)

// callers names the files with a flowkit command: only a person knows if they run it. Agents also
// follow the ones git ignores.
func (p *plan) callers() (scripts []string) {
	files, _ := gitx.Files(p.root, "grep", "-l", "-z", "-w", "-F", "flowkit", "--", ":!lefthook*.yml")
	agents, _ := gitx.Files(p.root, "grep", "--untracked", "--no-exclude-standard", "-l", "-z", "-w", "-F", "flowkit", "--", ".claude", ".agents", ".codex", ":!.claude/worktrees")
	files = append(files, agents...)
	slices.Sort(files)
	var run, say []string
	gate := false
	for _, f := range slices.Compact(files) {
		if tree.Past(f) {
			continue
		}
		calls := call.FindAllString(detect.Read(p.root, f), -1)
		if slices.Sort(calls); len(calls) == 0 {
			continue
		}
		calls = slices.Compact(calls)
		gate = gate || slices.Contains(calls, "flowkit gate")
		line := f + " (" + strings.Join(calls, ", ") + ")"
		if tree.Prose(f) {
			say = append(say, line)
		} else {
			run, scripts = append(run, line), append(scripts, f)
		}
	}
	if len(run) > 0 {
		p.notes = append(p.notes, "these run flowkit: "+some(run)+". It is part of this job: change them in the same PR, because what needs its hooks fails once they are out")
	}
	if len(say) > 0 {
		p.notes = append(p.notes, "these docs still name a flowkit command: "+some(say))
	}
	if len(run)+len(say) == 0 {
		return nil
	}
	note := "https://github.com/dPeluChe/repokit/blob/main/docs/GUIDES/FROM_FLOWKIT.md says what to use in place of each command"
	if gate {
		note += ". Change `flowkit gate` first: without the commands of the preship config it passes and runs none of them"
	}
	p.notes = append(p.notes, note)
	return scripts
}

// leaning names the scripts that count on lefthook, when its config changes; known were already named.
func (p *plan) leaning(known []string) {
	files, _ := gitx.Files(p.root, "grep", "-l", "-z", "-w", "-F", "lefthook", "--", ":!lefthook*.yml", ":!.gitignore", ":!"+rootList, ":!*.lock", ":!*-lock.*", ":!go.sum")
	files = slices.DeleteFunc(files, func(f string) bool {
		return tree.Prose(f) || tree.Past(f) || tree.Borrowed(f) || slices.Contains(known, f)
	})
	if len(files) > 0 {
		p.notes = append(p.notes, "these name lefthook, and its config changes here: "+some(files)+". Check that they still work")
	}
}

func some(list []string) string {
	if more := len(list) - maxCallers; more > 0 {
		list = append(slices.Clone(list[:maxCallers]), fmt.Sprintf("%d more", more))
	}
	return strings.Join(list, ", ")
}

// Ignored is the rule that keeps the config out of git, as file:line:pattern, or empty.
func Ignored(root string) string {
	out, _ := gitx.Run(root, "check-ignore", "-v", "--", config.File) // an error is "not ignored"
	rule, _, _ := strings.Cut(out, "\t")
	if _, _, pattern := split(rule); strings.HasPrefix(pattern, "!") {
		return ""
	}
	return rule
}

func split(rule string) (file string, line int, pattern string) {
	f := strings.SplitN(rule, ":", 3)
	if len(f) < 3 {
		return "", 0, ""
	}
	line, _ = strconv.Atoi(f[1])
	return f[0], line, f[2]
}

// tracked lets git take the config: the root of a workspace often ignores all but a list.
func (p *plan) tracked() {
	rule := Ignored(p.root)
	if rule == "" {
		return
	}
	file, line, pattern := split(rule)
	if file != ".gitignore" || strings.Contains(pattern, "repokit") {
		p.notes = append(p.notes, "git ignores "+config.File+" ("+rule+"): nobody else gets it, and CI does not see it")
		return
	}
	p.add("edit .gitignore  `"+pattern+"` also ignores "+config.File+": add `!"+config.File+"` after it", func() error {
		path := filepath.Join(p.root, file)
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		lines := strings.Split(string(b), "\n")
		return os.WriteFile(path, []byte(strings.Join(slices.Insert(lines, min(line, len(lines)), "!"+config.File), "\n")), 0o644)
	})
}

const rootList = ".workspace-allowed"

// allowed takes out the list that `only` replaces, unless something else reads it; lefthook is what
// stays of its config.
func (p *plan) allowed(lefthook string) {
	if !detect.Exists(p.root, rootList) {
		return
	}
	users, _ := gitx.Files(p.root, "grep", "--cached", "-l", "-z", "-F", rootList, "--", ":!"+rootList, ":!lefthook*.yml", ":!.gitignore")
	users = slices.DeleteFunc(users, tree.Prose)
	if strings.Contains(lefthook, rootList) {
		users = append(users, "lefthook.yml")
	}
	if len(users) == 0 {
		p.remove(filepath.Join(p.root, rootList), "now `only` in "+config.File)
		return
	}
	p.notes = append(p.notes, "`only` in "+config.File+" does the same as "+rootList+", on commit, on push and in `repokit gate`, also in CI. With both, a new file goes in two lists: keep one. These still read the old one: "+some(users))
	if text := detect.Read(p.root, rootList); !strings.Contains(text, config.File) {
		p.add("edit "+rootList+"  add "+config.File+", or what reads it stops the commit", func() error {
			return os.WriteFile(filepath.Join(p.root, rootList), []byte(strings.TrimRight(text, "\n")+"\n"+config.File+"\n"), 0o644)
		})
	}
}

const wrapper = "Chain wrapper (flowkit)"

// advice is about what lefthook prints when it finds flowkit's global hooks.
func (p *plan) advice() {
	dir, _ := gitx.Run("", "config", "--global", "--type=path", "--get", "core.hooksPath")
	if dir != "" && strings.Contains(detect.Read(dir, "pre-commit"), wrapper) {
		p.notes = append(p.notes, "until this is merged, lefthook may say to run `git config --unset-all --global core.hooksPath`. Do not: it turns off the hooks of every repo that is still on flowkit. `repokit clean --machine` does it, when none is left")
	}
}
