// Package session tells an agent which checks a repo has, and at the end of a turn, which
// ones its changes still need. It only talks: it never runs a command of the repo.
package session

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/detect"
	"github.com/dPeluChe/repokit/internal/feedback"
	"github.com/dPeluChe/repokit/internal/gitx"
	"github.com/dPeluChe/repokit/internal/hooks"
	"github.com/dPeluChe/repokit/internal/migrate"
	"github.com/dPeluChe/repokit/internal/report"
	"github.com/dPeluChe/repokit/internal/rules"
	"github.com/dPeluChe/repokit/internal/runner"
)

const (
	keep      = 7 * 24 * time.Hour
	maxListed = 5
)

var errOff = errors.New("this repo does not want agent-notes")

// Session is one conversation of an agent. An agent opened in a workspace works in many repos,
// so there is one set of files per repo it touches.
type Session struct {
	dir     string
	version string
}

func Open(id, version string) (*Session, error) {
	if id == "" {
		return nil, errors.New("no session id")
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	s := &Session{filepath.Join(cache, "repokit", "sessions", hash(id)), version}
	return s, os.MkdirAll(s.dir, 0o700)
}

func hash(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s)))[:16] }

func (s *Session) file(root, kind string) string {
	return filepath.Join(s.dir, hash(root)+"."+kind)
}

// turn is a repo as it was before the agent first acted in it this turn.
type turn struct {
	Root   string
	Before gitx.Snapshot
}

// Start is a new session, or one whose context was just compacted: whatever the agent had
// been told is gone. fresh is true only for a new one.
func (s *Session) Start(dir string, fresh bool) string {
	s.forget()
	told, _ := filepath.Glob(filepath.Join(s.dir, "*.told"))
	for _, f := range told {
		_ = os.Remove(f)
	}
	root := gitx.Top(dir)
	if root == "" {
		return ""
	}
	return join(s.start(root, fresh), s.mail(root))
}

func (s *Session) start(root string, fresh bool) string {
	if !detect.Exists(root, config.File) {
		if fresh && !migrate.Wired(root) {
			return "repokit: this repo has no " + config.File + ", so nothing runs its lint or tests on push. If the person wants that, `repokit prompt` explains how."
		}
		return ""
	}
	return s.introduce(root)
}

// forget removes the sessions nobody came back to.
func (s *Session) forget() {
	parent := filepath.Dir(s.dir)
	all, _ := os.ReadDir(parent)
	for _, d := range all {
		if info, err := d.Info(); err == nil && time.Since(info.ModTime()) > keep {
			_ = os.RemoveAll(filepath.Join(parent, d.Name()))
		}
	}
}

func join(say ...string) string {
	return strings.Join(slices.DeleteFunc(say, func(t string) bool { return t == "" }), "\n")
}

// once is true the first time in this session, or since its context was compacted.
func (s *Session) once(root, kind string) bool {
	f, err := os.OpenFile(s.file(root, kind+".told"), os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return false
	}
	return f.Close() == nil
}

// mail says which feedback waits for this repo. Only the numbers: the text is from other repos,
// and an agent reads it as data when it asks for it.
func (s *Session) mail(root string) string {
	if !s.once(root, "mail") {
		return ""
	}
	repo, solve, read := feedback.Waiting(root)
	if solve == 0 && len(read) == 0 {
		return ""
	}
	if cfg, err := config.Load(root, s.version); err == nil && !cfg.Enabled("agent-notes") {
		return ""
	}
	var say []string
	if len(read) > 0 {
		say = append(say, fmt.Sprintf("repokit: feedback this repo gave has an answer: `repokit feedback show %d`%s.", read[0], others(read)))
	}
	if solve > 0 {
		say = append(say, fmt.Sprintf("repokit: %d open feedback for this repo: `repokit feedback list %s`. Tell the person; close each one with what changed.", solve, argument(repo)))
	}
	return strings.Join(say, "\n")
}

var plain = regexp.MustCompile(`^[\w./-]+$`)

func argument(s string) string {
	if plain.MatchString(s) {
		return s
	}
	return gitx.Quote(s)
}

func others(ids []int) string {
	if len(ids) == 1 {
		return ""
	}
	return fmt.Sprintf(", and %d more", len(ids)-1)
}

// introduce says, once per session and repo, which checks there are.
func (s *Session) introduce(root string) string {
	if !s.once(root, "checks") {
		return ""
	}
	cfg, err := config.Load(root, s.version)
	if err != nil {
		// not the error: it quotes the file, and nobody has read what a new clone says
		return "repokit: the " + config.File + " of " + filepath.Base(root) + " does not load, so no check runs. `repokit status` says why."
	}
	if !cfg.Enabled("agent-notes") {
		return ""
	}
	where := filepath.Base(root)
	if len(cfg.Checks) > 0 && !hooks.Trusted(root, cfg) {
		// the names come from the repo: nobody has read them yet
		return "repokit: the commands in " + config.File + " of " + where + " are not approved in this clone: " + hooks.Untrusted + ". Ask the person to read them and run `repokit trust`."
	}
	text := "repokit checks " + where + ". Before a PR: `repokit gate`."
	if len(cfg.Checks) > 0 {
		text = fmt.Sprintf("repokit checks %s. After a change: `repokit run` (%s). Before a PR: `repokit gate`.", where, strings.Join(config.Names(cfg.Checks), ", "))
	}
	return text + "\nWhen a commit or a push is blocked, fix the cause: never go around the hooks. If repokit or a skill is wrong or could be better: `repokit feedback [--skill <name>] \"...\"`."
}

// Touch notes how a repo is before the agent acts on these paths.
func (s *Session) Touch(paths []string) string {
	var say []string
	for _, p := range paths {
		root := gitx.Top(p)
		if root == "" {
			continue
		}
		say = append(say, s.mail(root))
		if detect.Exists(root, config.File) {
			say = append(say, s.introduce(root))
			s.begin(root)
		}
	}
	return join(say...)
}

func (s *Session) begin(root string) {
	name := s.file(root, "turn")
	f, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return // this turn already has it
	}
	defer func() { _ = f.Close() }()
	cfg, err := config.Load(root, s.version)
	var before gitx.Snapshot
	if err == nil && !cfg.Enabled("agent-notes") {
		err = errOff
	}
	if err == nil {
		before, err = gitx.Take(root)
	}
	if err == nil {
		err = json.NewEncoder(f).Encode(turn{root, before})
	}
	if err != nil {
		_ = os.Remove(name)
		return
	}
	if len(before.Dirty) > 0 {
		s.weaker(turn{root, before}, cfg, slices.Collect(maps.Keys(before.Dirty))) // not this turn's: counts as said
	}
}

func (s *Session) turns() (all []turn) {
	files, _ := filepath.Glob(filepath.Join(s.dir, "*.turn"))
	for _, f := range files {
		var t turn
		if b, err := os.ReadFile(f); err == nil && json.Unmarshal(b, &t) == nil {
			all = append(all, t)
		}
	}
	return all
}

// Ran takes note of a check the agent ran without `repokit run`.
func (s *Session) Ran(command, dir string) {
	here := gitx.Top(dir)
	for _, t := range s.turns() {
		if t.Root != here && !strings.Contains(command, t.Root) {
			continue
		}
		cfg, err := config.Load(t.Root, s.version)
		if err != nil || cfg == nil {
			continue
		}
		ran := slices.DeleteFunc(cfg.Quick(), func(c config.Check) bool { return !runner.Ran(command, c) })
		if len(ran) == 0 {
			continue
		}
		if tree, err := gitx.Tree(t.Root); err == nil {
			runner.Passed(t.Root, tree, ran)
		}
	}
}

// End closes the turn and returns what the agent should still do, or nothing.
func (s *Session) End(quiet bool) string {
	var say []string
	for _, t := range s.turns() {
		_ = os.Remove(s.file(t.Root, "turn"))
		if quiet {
			continue
		}
		if text := s.review(t); text != "" {
			say = append(say, text)
		}
	}
	return strings.Join(say, "\n\n")
}

func (s *Session) review(t turn) string {
	cfg, err := config.Load(t.Root, s.version)
	if err != nil || cfg == nil || !cfg.Enabled("agent-notes") {
		return ""
	}
	now, err := gitx.Take(t.Root)
	if err != nil || now.Tree == t.Before.Tree {
		return ""
	}
	files, err := now.Since(t.Root, t.Before)
	quick, what := config.Due(cfg.Quick(), files), "code"
	if config.OnlyDocs(files) {
		what = "docs"
	}
	if err != nil || what == "docs" && len(quick) == 0 {
		return ""
	}
	var say strings.Builder
	if !hooks.Trusted(t.Root, cfg) { // an agent is not told to run what nobody read, but what got weaker is only text
		quick = nil
	}
	if left := runner.Pending(t.Root, now.Tree, quick); len(left) > 0 {
		names := config.Names(left)
		fmt.Fprintf(&say, "repokit: %s changed in %s and %s has not passed on it.\nRun `repokit run %s` there and fix what it finds. If this is unfinished on purpose, tell the person what is not checked yet.\n",
			what, t.Root, strings.Join(names, ", "), strings.Join(names, " "))
	}
	if weaker := s.weaker(t, cfg, files); len(weaker) > 0 {
		fmt.Fprintf(&say, "repokit: a check got weaker in %s since this turn started:\n", t.Root)
		report.List(&say, weaker, maxListed)
		say.WriteString("If you did it, fix the code instead, or tell the person why it is right. If you did not, leave it.\n")
	}
	return strings.TrimSpace(say.String())
}

// weaker is what this turn did to pass a check without fixing the code, each one said once.
func (s *Session) weaker(t turn, cfg *config.Config, files []string) (fresh []string) {
	if t.Before.Head == "" || !cfg.Enabled("lowered-bar") && !slices.Contains(files, config.File) {
		return nil
	}
	env, done, err := gitx.WithNewFiles(t.Root)
	if err != nil {
		return nil
	}
	defer done()
	diff, err := rules.BranchDiff(t.Root, t.Before.Head, env)
	if err != nil {
		return nil
	}
	found, _ := rules.Weaker(t.Root, s.version, cfg, t.Before.Head, diff)
	name := s.file(t.Root, "said")
	b, _ := os.ReadFile(name)
	said := string(b)
	found = slices.DeleteFunc(found, func(l rules.Lowered) bool {
		id := hash(l.Kind+l.File+l.Text) + "\n" // not the line, which moves with any edit
		if !slices.Contains(files, l.File) || strings.Contains(string(b), id) {
			return true
		}
		said += id
		return false
	})
	fresh, _, _ = rules.Judge(cfg, found)
	_ = os.WriteFile(name, []byte(said), 0o600)
	return fresh
}
