// Package secrets scans staged changes or a range of commits with gitleaks.
package secrets

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/rs/zerolog"
	"github.com/spf13/viper"
	"github.com/zricethezav/gitleaks/v8/config"
	"github.com/zricethezav/gitleaks/v8/detect"
	"github.com/zricethezav/gitleaks/v8/logging"
	"github.com/zricethezav/gitleaks/v8/sources"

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

// Scan looks at the staged changes, or at the commits of logArgs. It fails closed: an
// error means the scan did not finish.
func Scan(root string, logArgs []string) ([]Finding, error) {
	if len(logArgs) > 0 {
		if _, err := gitx.Run(root, append([]string{"rev-list", "--count"}, logArgs...)...); err != nil {
			return nil, err
		}
	}
	found, err := pass(rules, root, logArgs)
	if err != nil {
		return nil, err
	}
	for _, cfg := range extraConfigs(root) {
		more, err := subpass(cfg, root, logArgs)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", cfg, err)
		}
		found = append(found, more...)
	}
	seen := map[string]bool{}
	var out []Finding
	for _, f := range found {
		if key := fmt.Sprint(f.File, f.Line, f.Commit); !seen[key] {
			seen[key] = true
			out = append(out, f)
		}
	}
	return out, nil
}

// The repo's config and the machine's add findings; neither can mute the built-in rules.
func extraConfigs(root string) []string {
	paths := []string{filepath.Join(root, ".gitleaks.toml")}
	if home, err := os.UserHomeDir(); err == nil {
		paths = append(paths, filepath.Join(home, ".config", "repokit", "gitleaks.toml"))
	}
	var out []string
	for _, p := range paths {
		if _, err := os.Stat(p); err == nil {
			out = append(out, p)
		}
	}
	return out
}

// gitleaks counts config extensions in a global: a second config in the same process
// silently loses the default rules, so each one runs in its own.
func subpass(cfg, root string, logArgs []string) ([]Finding, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	var out, errb bytes.Buffer
	cmd := exec.Command(self, append([]string{PassCommand, cfg}, logArgs...)...)
	cmd.Dir, cmd.Stdout, cmd.Stderr = root, &out, &errb
	if err := cmd.Run(); err != nil {
		return nil, errors.New(strings.TrimSpace(errb.String()))
	}
	var found []Finding
	return found, json.Unmarshal(out.Bytes(), &found)
}

// RunPass is the other side of subpass.
func RunPass(args []string) error {
	if len(args) == 0 {
		return errors.New("missing config")
	}
	b, err := os.ReadFile(args[0])
	if err != nil {
		return err
	}
	found, err := pass(b, ".", args[1:])
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(found)
}

// Text scans what an agent is about to write to path.
func Text(path, content string) (rule string, err error) {
	d, err := detector(rules)
	if err != nil {
		return "", err
	}
	fragment := detect.Fragment{Raw: content, FilePath: path} //nolint:staticcheck // Detect takes no other type until gitleaks v9
	for _, f := range d.Detect(fragment) {
		return f.RuleID, nil
	}
	return "", nil
}

func detector(toml []byte) (*detect.Detector, error) {
	logging.Logger = zerolog.New(zerolog.ConsoleWriter{Out: os.Stderr, NoColor: true}).Level(zerolog.ErrorLevel)
	v := viper.New()
	v.SetConfigType("toml")
	if err := v.ReadConfig(bytes.NewReader(toml)); err != nil {
		return nil, err
	}
	var vc config.ViperConfig
	if err := v.Unmarshal(&vc); err != nil {
		return nil, err
	}
	cfg, err := vc.Translate()
	if err != nil {
		return nil, err
	}
	d := detect.NewDetectorContext(context.Background(), cfg)
	d.MaxDecodeDepth = 5 // the gitleaks CLI default
	return d, nil
}

func pass(toml []byte, root string, logArgs []string) ([]Finding, error) {
	d, err := detector(toml)
	if err != nil {
		return nil, err
	}
	if p := filepath.Join(root, ".gitleaksignore"); exists(p) {
		if err := d.AddGitleaksIgnore(p); err != nil {
			return nil, err
		}
	}
	if p := filepath.Join(root, ".gitleaks-baseline.json"); exists(p) {
		if err := d.AddBaseline(p, root); err != nil {
			return nil, err
		}
	}
	ctx := context.Background()
	var cmd *sources.GitCmd
	if len(logArgs) == 0 {
		cmd, err = sources.NewGitDiffCmdContext(ctx, root, true)
	} else {
		cmd, err = sources.NewGitLogCmdContext(ctx, root, strings.Join(logArgs, " "))
	}
	if err != nil {
		return nil, err
	}
	hits, err := d.DetectSource(ctx, &sources.Git{
		Cmd: cmd, Config: &d.Config, Remote: &sources.RemoteInfo{}, Sema: d.Sema,
	})
	if err != nil {
		return nil, err
	}
	found := []Finding{}
	for _, h := range hits {
		found = append(found, Finding{h.File, h.RuleID, h.Commit, h.Fingerprint, h.StartLine})
	}
	return found, nil
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }
