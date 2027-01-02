// Package secrets scans a git diff or a range of commits with the rules of gitleaks.
package secrets

import (
	"bytes"
	"cmp"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/rs/zerolog"
	"github.com/spf13/viper"
	"github.com/zricethezav/gitleaks/v8/config"
	"github.com/zricethezav/gitleaks/v8/detect"
	"github.com/zricethezav/gitleaks/v8/logging"
	"github.com/zricethezav/gitleaks/v8/regexp"
	"github.com/zricethezav/gitleaks/v8/report"

	"github.com/dPeluChe/repokit/internal/gitx"
)

//go:embed rules.toml
var rules []byte

// PassCommand is the hidden command that scans with one extra config.
const PassCommand = "scan-pass"

type Finding struct {
	File, Rule, Commit, Fingerprint string
	Line                            int
}

func (f Finding) String() string {
	s := fmt.Sprintf("%s:%d  %s", f.File, f.Line, f.Rule)
	if len(f.Commit) >= 8 {
		s += "  (commit " + f.Commit[:8] + ")"
	}
	return s
}

// Place is where a finding is; one line can match several rules.
func (f Finding) Place() string { return fmt.Sprint(f.File, ":", f.Line, ":", f.Commit) }

// Scan fails closed: an error means it did not finish.
func Scan(root string, diff Diff) ([]Finding, error) {
	base, err := builtin()
	if err != nil {
		return nil, err
	}
	found, err := pass(base, root, diff)
	if err != nil {
		return nil, err
	}
	for _, cfg := range extraConfigs(root) {
		more, err := subpass(cfg, root, diff)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", cfg, err)
		}
		found = append(found, more...)
	}
	// gitleaks finds in no order: the same scan has to answer the same
	slices.SortFunc(found, func(a, b Finding) int {
		return cmp.Or(strings.Compare(a.File, b.File), cmp.Compare(a.Line, b.Line), strings.Compare(a.Commit, b.Commit), strings.Compare(a.Rule, b.Rule))
	})
	seen := map[string]bool{}
	var out []Finding
	for _, f := range found {
		if key := f.Place(); !seen[key] {
			seen[key] = true
			out = append(out, f)
		}
	}
	return out, nil
}

// The repo's config and the machine's add findings; neither can mute the built-in rules.
func extraConfigs(root string) []string {
	var paths []string
	if root != "" {
		paths = append(paths, filepath.Join(root, ".gitleaks.toml"))
	}
	if home, err := os.UserHomeDir(); err == nil {
		paths = append(paths, filepath.Join(home, ".config", "repokit", "gitleaks.toml"))
	}
	var out []string
	for _, p := range paths {
		if exists(p) {
			out = append(out, p)
		}
	}
	return out
}

// subpass scans with one more config in a process of its own: see builtin.
func subpass(cfg, root string, diff Diff) ([]Finding, error) {
	return another(root, diff, append([]string{PassCommand, cfg}, diff.Args...))
}

func another(root string, diff Diff, args []string) ([]Finding, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	var out, errb bytes.Buffer
	cmd := exec.Command(self, args...)
	cmd.Stdin = strings.NewReader(diff.Stdin)
	cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr = root, append(os.Environ(), diff.Env...), &out, &errb
	if err := cmd.Run(); err != nil {
		return nil, errors.New(strings.TrimSpace(errb.String()))
	}
	var found []Finding
	return found, json.Unmarshal(out.Bytes(), &found)
}

// RunPass is the other side of subpass.
func RunPass(args []string) error {
	if len(args) < 2 {
		return errors.New("missing config or git command")
	}
	b, err := os.ReadFile(args[0])
	if err != nil {
		return err
	}
	cfg, err := load(b)
	if err != nil {
		return err
	}
	in, err := io.ReadAll(os.Stdin)
	if err != nil {
		return err
	}
	var found []Finding
	if args[1] == asText && len(args) == 3 {
		if rule := inText(cfg, args[2], string(in)); rule != "" {
			found = []Finding{{Rule: rule}}
		}
	} else if found, err = pass(cfg, ".", Diff{Args: args[1:], Stdin: string(in)}); err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(found)
}

const asText = "text" // in place of the git command: stdin is the file

// Text scans what is about to be written to path, with the configs of its repo and of the machine too.
func Text(path, content string) (rule string, err error) {
	cfg, err := builtin()
	if err != nil {
		return "", err
	}
	top, path := inRepo(path)
	if rule = inText(cfg, path, content); rule != "" || content == "" {
		return rule, nil
	}
	for _, extra := range extraConfigs(top) {
		found, err := another(top, Diff{Stdin: content}, []string{PassCommand, extra, asText, path})
		if err == nil && len(found) > 0 { // a config that does not load stops the commit, not the edit that repairs it
			return found[0].Rule, nil
		}
	}
	return "", nil
}

// inRepo is the top of the repo of a file, and its name from there: the one a commit scans, and the one
// that the paths of a config mean.
func inRepo(path string) (top, name string) {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	name = path
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) { // up to a folder that is there already
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			rest, _ := filepath.Rel(dir, path)
			name = filepath.Join(real, rest)
			break
		}
		if dir == filepath.Dir(dir) {
			break
		}
	}
	if top = gitx.Top(filepath.Dir(name)); top != "" {
		if rel, err := filepath.Rel(top, name); err == nil {
			return top, filepath.ToSlash(rel)
		}
	}
	return "", name
}

func inText(cfg config.Config, path, content string) string {
	fragment := detect.Fragment{Raw: content, FilePath: path} //nolint:staticcheck // Detect takes no other type until gitleaks v9
	for _, f := range likely(cfg, detector(cfg).Detect(fragment)) {
		return f.RuleID
	}
	return ""
}

// builtin is read once: gitleaks counts config extensions in a global, and a second read in
// the same process silently loses the default rules.
var builtin = sync.OnceValues(func() (config.Config, error) {
	cfg, err := load(rules)
	for i, a := range cfg.Allowlists {
		hashes = append(hashes, a.Paths...)
		// a new one: the old one keeps its paths in a field of its own too
		cfg.Allowlists[i] = &config.Allowlist{Description: a.Description, MatchCondition: a.MatchCondition, Commits: a.Commits,
			RegexTarget: a.RegexTarget, Regexes: a.Regexes, StopWords: a.StopWords}
		err = errors.Join(err, cfg.Allowlists[i].Validate())
	}
	return cfg, err
})

// hashes are the files that gitleaks does not read, such as lockfiles and node_modules. They are full of text that
// looks like a secret, and a real one can be there too: see likely.
var hashes []*regexp.Regexp

// guess is how the rules of gitleaks begin that go by a word next to a text, and value is where that text is.
const (
	guess = `[\w.-]{0,50}?`
	value = `[\x60'"\s=]{0,5}(`
)

// shape is a value with something of its own in it, where the others are any letters, as in a hash: it begins with a
// text (`tfp_`), or has one after some letters (Dropbox), or a `:` or a `-` where no hash has it (Telegram, Mailchimp).
var (
	shape  = regexp.MustCompile(`^(\(?\w|\[[^\]]+\]\{(\d+\}\(?\w{4}|\d+,\d+\}[:-]|32\}-))`)
	marked = regexp.MustCompile(`^sq[upa]_`) // the mark of Sonar, which its rule does not ask for
)

// guessed is true for what a rule found only by the word next to it.
func guessed(rule string, f report.Finding) bool {
	_, after, _ := strings.Cut(rule, value)
	return strings.Contains(rule, guess) && !shape.MatchString(after) && !marked.MatchString(f.Secret) &&
		!strings.HasPrefix(f.Match, f.Secret) // some rules have another way in, with no word
}

// likely drops what a rule only guesses in a file full of hashes. A key with a shape of its own counts anywhere.
func likely(cfg config.Config, found []report.Finding) []report.Finding {
	return slices.DeleteFunc(found, func(f report.Finding) bool {
		if strings.HasSuffix(f.File, "gitleaks.toml") { // it lists examples of what to let through
			return true
		}
		r := cfg.Rules[f.RuleID].Regex
		return r != nil && guessed(r.String(), f) &&
			slices.ContainsFunc(hashes, func(p *regexp.Regexp) bool { return p.MatchString(f.File) })
	})
}

func load(toml []byte) (config.Config, error) {
	logging.Logger = zerolog.New(zerolog.ConsoleWriter{Out: os.Stderr, NoColor: true}).Level(zerolog.ErrorLevel)
	v := viper.New()
	v.SetConfigType("toml")
	if err := v.ReadConfig(bytes.NewReader(toml)); err != nil {
		return config.Config{}, err
	}
	var vc config.ViperConfig
	if err := v.Unmarshal(&vc); err != nil {
		return config.Config{}, err
	}
	return vc.Translate()
}

func detector(cfg config.Config) *detect.Detector {
	d := detect.NewDetectorContext(context.Background(), cfg)
	d.MaxDecodeDepth = 5         // the gitleaks CLI default
	d.IgnoreGitleaksAllow = true // a comment beside the secret would let it through and tell nobody
	return d
}

func pass(cfg config.Config, root string, diff Diff) ([]Finding, error) {
	d := detector(cfg)
	if p := filepath.Join(root, ".gitleaksignore"); exists(p) {
		if err := d.AddGitleaksIgnore(p); err != nil {
			return nil, err
		}
	}
	src := &source{root: root, diff: diff}
	hits, err := d.DetectSource(context.Background(), src)
	if err := errors.Join(err, src.err); err != nil {
		return nil, err
	}
	found := []Finding{}
	for _, h := range likely(cfg, hits) {
		found = append(found, Finding{h.File, h.RuleID, h.Commit, h.Fingerprint, h.StartLine})
	}
	return found, nil
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }
