// Package migrate writes a repo's first config and removes flowkit, the tool repokit replaces.
package migrate

import (
	"bufio"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/detect"
	"github.com/dPeluChe/repokit/internal/gitx"
)

// Propose builds the config a repo would have: what it already declared, else the
// commands its files suggest. source is empty when there was nothing to go on.
func Propose(root string) (cfg *config.Config, source string) {
	cfg = &config.Config{}
	cfg.Only = lockedRoot(root)
	var from []string
	if cfg.Only != nil {
		from = append(from, "the files this workspace root tracks")
	}
	if doc := declared(root, cfg); doc != "" {
		from = append(from, "the preship config in "+doc)
	}
	if source = strings.Join(from, " and "); source == "" {
		cfg.Checks, source = detect.Checks(root)
	}
	cfg.Push = []string{}
	for i, c := range cfg.Checks {
		if detect.Heavy(root, c.Cmd) { // a push must not wait for the build of another repo: the gate runs it
			cfg.Checks[i].Heavy, cfg.MinVersion = true, "0.2.6"
			continue
		}
		if strings.HasPrefix(c.Name, "lint") || strings.HasPrefix(c.Name, "typecheck") {
			cfg.Push = append(cfg.Push, c.Name)
		}
	}
	cfg.Allow = floorAllow(detect.Read(root, ".floor-guard-allow"))
	return cfg, source
}

// declared takes the commands of a preship config, and says which doc has it.
func declared(root string, cfg *config.Config) string {
	for _, f := range []string{"CLAUDE.md", "AGENTS.md"} {
		if fromPreship(cfg, detect.Read(root, f)) {
			return f
		}
	}
	return ""
}

const header = "# What repokit runs here: https://github.com/dPeluChe/repokit\n" +
	"# Agents: if `repokit` is not installed, none of this runs on commit or push. Ask the person to install it.\n"

// Render is the file for a config, after proving that it loads.
func Render(version string, cfg *config.Config) (string, error) {
	var b strings.Builder
	b.WriteString(header)
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(cfg); err != nil {
		return "", err
	}
	if _, err := config.Parse([]byte(b.String()), version); err != nil {
		return "", err
	}
	return b.String(), nil
}

// Write makes the config. A link with its name could send it out of the repo.
func Write(root, text string) error {
	file := filepath.Join(root, config.File)
	if info, err := os.Lstat(file); err == nil && !info.Mode().IsRegular() {
		return fmt.Errorf("%s is a link or a folder: take it out first", config.File)
	}
	return os.WriteFile(file, []byte(text), 0o644)
}

var (
	preship     = regexp.MustCompile("(?ms)^#+ *(?:pre)?ship config[^\\n]*\\n.*?^```ya?ml\\n(.*?)^```")
	topKey      = regexp.MustCompile(`^(\w+):\s*(.*)$`)
	notACommand = regexp.MustCompile(`(?i)^(omit|none|off|skip|n/?a|no|-+)?$`)
	unnamed     = regexp.MustCompile(`[^a-z0-9]+`)
)

func fromPreship(cfg *config.Config, doc string) bool {
	m := preship.FindStringSubmatch(doc)
	if m == nil {
		return false
	}
	var p struct {
		Lint, Typecheck, Build, Test string
		Checks                       []string
		Limit                        int                          `yaml:"loc_limit"`
		Proofs                       []struct{ When, Run string } `yaml:"required_proofs"`
	}
	if yaml.Unmarshal([]byte(m[1]), &p) != nil {
		// one line that is not YAML must not lose the rest
		for l := range strings.SplitSeq(m[1], "\n") {
			kv := topKey.FindStringSubmatch(l)
			if kv == nil {
				continue
			}
			value, _, _ := strings.Cut(" "+kv[2], " #")
			switch value = strings.TrimSpace(value); kv[1] {
			case "lint":
				p.Lint = value
			case "typecheck":
				p.Typecheck = value
			case "build":
				p.Build = value
			case "test":
				p.Test = value
			case "loc_limit":
				p.Limit, _ = strconv.Atoi(value)
			}
		}
	}
	add := func(name, cmd, when string) {
		if notACommand.MatchString(cmd) || slices.ContainsFunc(cfg.Checks, func(c config.Check) bool { return c.Cmd == cmd && c.When == when }) {
			return
		}
		for base, i := name, 2; slices.ContainsFunc(cfg.Checks, func(c config.Check) bool { return c.Name == name }); i++ {
			name = fmt.Sprintf("%s-%d", base, i)
		}
		cfg.Checks = append(cfg.Checks, config.Check{Name: name, Cmd: cmd, When: when})
	}
	add("lint", p.Lint, "")
	add("typecheck", p.Typecheck, "")
	add("build", p.Build, "")
	add("test", p.Test, "")
	for _, c := range p.Checks {
		add(strings.Trim(unnamed.ReplaceAllString(strings.ToLower(path.Base(c)), "-"), "-"), c, "")
	}
	for _, pr := range p.Proofs {
		add("proof", pr.Run, glob(pr.When))
	}
	if p.Limit > 0 {
		cfg.Limits.FileLines = p.Limit
	}
	return len(cfg.Checks) > 0
}

// glob reads the a|b and (a|b) people wrote in required_proofs, where a final * also
// reached the folders below.
func glob(when string) string {
	if strings.Contains(when, "|") {
		if !strings.Contains(when, "(") {
			when = "(" + when + ")"
		}
		when = strings.NewReplacer("(", "{", ")", "}", "|", ",").Replace(when)
	}
	if strings.HasSuffix(when, "*") || strings.HasSuffix(when, "*}") {
		return "{" + when + "," + when + "/**}"
	}
	return when
}

func locked(root string) bool {
	return strings.Contains(detect.Read(root, "lefthook.yml"), "lock-root")
}

// lockedRoot turns a workspace root that refuses commits into the list of what it tracks.
func lockedRoot(root string) []string {
	if !locked(root) {
		return nil
	}
	allowed := detect.Read(root, rootList)
	var only []string
	add := func(p string) {
		if p != "" && !slices.Contains(only, p) && p != config.File {
			only = append(only, p)
		}
	}
	for s := bufio.NewScanner(strings.NewReader(allowed)); s.Scan(); {
		l, _, _ := strings.Cut(s.Text(), "#")
		l = strings.TrimSpace(l)
		if isDir(filepath.Join(root, l)) && l != "" && !strings.HasSuffix(l, "/") {
			l += "/" // a plain name also covered the folder
		}
		add(l)
	}
	if detect.Exists(root, rootList) {
		add(rootList)
	}
	if allowed == "" {
		files, _ := gitx.Files(root, "ls-files", "-z")
		for _, f := range files {
			if dir, _, nested := strings.Cut(f, "/"); nested {
				f = dir + "/"
			}
			add(f)
		}
	}
	return only
}

func floorAllow(text string) (out []config.Allow) {
	for l := range strings.SplitSeq(text, "\n") {
		f := strings.Fields(l)
		if len(f) < 4 || strings.HasPrefix(f[0], "#") {
			continue
		}
		kind := f[1]
		if kind == "*" {
			kind = "lowered-bar"
		}
		out = append(out, config.Allow{Rule: kind, Files: f[0], Until: f[2], Why: strings.Join(f[3:], " ")})
	}
	return out
}
