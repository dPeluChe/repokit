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

// agentFiles are the ones agents follow that name something, also when git ignores them.
func (p *plan) agentFiles(name string) []string {
	files, _ := gitx.Files(p.root, "grep", "--untracked", "--no-exclude-standard", "-l", "-z", "-F", name, "--", ".claude", ".agents", ".codex", ":!.claude/worktrees")
	return files
}

// commands is a file and the flowkit commands it names, or empty.
func commands(root, f string) string {
	calls := call.FindAllString(detect.Read(root, f), -1)
	if len(calls) == 0 || tree.Past(f) {
		return ""
	}
	slices.Sort(calls)
	return f + " (" + strings.Join(slices.Compact(calls), ", ") + ")"
}

// elsewhere are the agent files of the main clone that name flowkit and that this worktree does not have,
// because git ignores them.
func (p *plan) elsewhere() (lines []string) {
	main := plan{root: gitx.MainClone(p.root)}
	if main.root == p.root {
		return nil
	}
	for _, f := range main.agentFiles("flowkit") {
		if line := commands(main.root, f); line != "" && !detect.Exists(p.root, f) {
			lines = append(lines, filepath.Join(main.root, line))
		}
	}
	return lines
}

// users are the files that name another one and that some program can read.
func (p *plan) users(name string) []string {
	files := p.agentFiles(name)
	// in git though not on disk, as in a sparse checkout; on disk, edited or not; and not added yet
	for _, where := range [][]string{{"--cached"}, {}, {"--untracked"}} {
		found, _ := gitx.Files(p.root, slices.Concat([]string{"grep"}, where, []string{"-l", "-z", "-F", name})...)
		files = append(files, found...)
	}
	for _, h := range p.hooks {
		if strings.Contains(detect.Read(filepath.Dir(h), filepath.Base(h)), name) {
			files = append(files, p.short(h))
		}
	}
	slices.Sort(files)
	return slices.DeleteFunc(slices.Compact(files), func(f string) bool {
		return f == name || f == ".gitignore" || tree.Prose(f)
	})
}

// callers names the files with a flowkit command: only a person knows if they run it.
func (p *plan) callers() (scripts []string) {
	files, _ := gitx.Files(p.root, "grep", "-l", "-z", "-w", "-F", "flowkit", "--", ":!lefthook*.yml")
	files = append(files, p.agentFiles("flowkit")...)
	slices.Sort(files)
	var run, say []string
	for _, f := range slices.Compact(files) {
		switch line := commands(p.root, f); {
		case line == "":
		case tree.Prose(f):
			say = append(say, line)
		default:
			run, scripts = append(run, line), append(scripts, f)
		}
	}
	if len(run) > 0 {
		p.notes = append(p.notes, "these run flowkit: "+some(run)+". It is part of this job: change them in the same PR, because what needs its hooks fails once they are out")
	}
	if len(say) > 0 {
		p.notes = append(p.notes, "these docs still name a flowkit command: "+some(say))
	}
	away := p.elsewhere()
	if len(away) > 0 {
		p.notes = append(p.notes, "git ignores these, so they are only in the main clone, and they still name a flowkit command: "+some(away)+". The PR cannot change them: tell the person")
	}
	named := slices.Concat(run, say, away)
	if len(named) == 0 {
		return nil
	}
	note := "https://github.com/dPeluChe/repokit/blob/main/docs/GUIDES/FROM_FLOWKIT.md says what to use in place of each command"
	if slices.ContainsFunc(named, func(l string) bool { return strings.Contains(l, "flowkit gate") }) {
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

// Rule is a line of a .gitignore.
type Rule struct {
	File, Pattern string
	Line          int
}

func (r Rule) String() string { return fmt.Sprintf("%s:%d:%s", r.File, r.Line, r.Pattern) }

// Ignored is the rule that keeps the config out of git, if there is one.
func Ignored(root string) (r Rule, is bool) {
	f, _ := gitx.FilesWith(root, config.File, "check-ignore", "-v", "-z", "--stdin") // an error is "not ignored"
	if len(f) < 4 || strings.HasPrefix(f[2], "!") {
		return r, false
	}
	line, _ := strconv.Atoi(f[1])
	return Rule{File: f[0], Line: line, Pattern: f[2]}, true
}

// tracked lets git take the config: the root of a workspace often ignores all but a list.
func (p *plan) tracked() {
	r, is := Ignored(p.root)
	if !is {
		return
	}
	if r.File != ".gitignore" || strings.Contains(r.Pattern, "repokit") {
		p.notes = append(p.notes, fmt.Sprintf("git ignores %s (%s): nobody else gets it, and CI does not see it", config.File, r))
		return
	}
	p.add("edit .gitignore  `"+r.Pattern+"` also ignores "+config.File+": add `!"+config.File+"` after it", func() error {
		file := filepath.Join(p.root, r.File)
		b, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		lines := strings.Split(string(b), "\n")
		return os.WriteFile(file, []byte(strings.Join(slices.Insert(lines, min(r.Line, len(lines)), "!"+config.File), "\n")), 0o644)
	})
}

const rootList = ".workspace-allowed"

// allowed takes out the list that `only` replaces, unless something else reads it; lefthook is what
// stays of its config.
func (p *plan) allowed(lefthook string) {
	if !detect.Exists(p.root, rootList) {
		return
	}
	users := slices.DeleteFunc(p.users(rootList), func(f string) bool { return slices.Contains(lefthookFiles, f) })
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

// isWrapper goes by the comment that flowkit starts its hooks with: another one can name it further down.
func isWrapper(hook string) bool {
	lines := strings.SplitN(hook, "\n", 3)
	return len(lines) > 1 && strings.HasPrefix(lines[1], "# Chain wrapper (flowkit)")
}

// advice is about what lefthook prints when it finds flowkit's global hooks.
func (p *plan) advice() {
	if dir := globalHooks(); dir != "" && isWrapper(detect.Read(dir, "pre-commit")) {
		p.notes = append(p.notes, "until this is merged, lefthook may say to run `git config --unset-all --global core.hooksPath`. Do not: it turns off the hooks of every repo that is still on flowkit. `repokit clean --machine` does it, when none is left")
	}
}

func globalHooks() string {
	dir, _ := gitx.Run("", "config", "--global", "--type=path", "--get", "core.hooksPath")
	if !filepath.IsAbs(dir) { // git reads it from each repo, and flowkit never wrote one of those
		return ""
	}
	return dir
}
