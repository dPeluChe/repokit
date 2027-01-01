// Package feedback keeps what people and agents say about repokit and the skills, on this
// machine only. Each one is a short thread: who reported it reads how it ended.
package feedback

import (
	"bufio"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/dPeluChe/repokit/internal/gitx"
	"github.com/dPeluChe/repokit/internal/secrets"
)

const repokit = "dPeluChe/repokit"

// Entry is a line of the file. One with To, Done or Seen belongs to the thread of that number.
type Entry struct {
	When    string `json:"when,omitempty"`
	Version string `json:"version,omitempty"`
	Skill   string `json:"skill,omitempty"`  // what it is about; empty is repokit itself
	Keeper  string `json:"keeper,omitempty"` // the repo that can change that skill, as owner/name
	Repo    string `json:"repo,omitempty"`
	Clone   string `json:"clone,omitempty"` // the name of the clone it was written in
	Text    string `json:"text,omitempty"`
	Blocked string `json:"blocked,omitempty"` // what repokit had just stopped
	To      int    `json:"to,omitempty"`      // an answer
	Done    int    `json:"done,omitempty"`    // closes it
	Seen    int    `json:"seen,omitempty"`    // who reported it read the last answer
}

type Thread struct {
	Entry
	ID      int
	Answers []Entry
	Closed  string // when
	Unread  bool   // who reported it has something to read
}

func (t *Thread) add(e Entry) {
	switch {
	case e.Seen > 0:
		t.Unread = false
		return
	case e.Done > 0:
		t.Closed = e.When
	default:
		t.Closed = "" // an answer to a closed one opens it again
	}
	if e.Text != "" {
		t.Answers = append(t.Answers, e)
		t.Unread = t.Unread || t.Clone != "" && t.Clone != e.Clone // its own reply does not read the others
	}
}

// About is what the thread talks about.
func (t *Thread) About() string {
	if t.Skill == "" {
		return "repokit"
	}
	return t.Skill
}

// In is true for the name of what it is about, and for the repo that keeps it.
func (t *Thread) In(name string) bool {
	return t.About() == name || t.Keeper != "" && strings.EqualFold(name, t.Keeper)
}

// Waiting is what a session in this repo should know: how many threads are open for the repo
// to solve, and the ones it reported that have an answer nobody read. It runs on the first
// command in every repo, so it starts git only when some thread needs it.
func Waiting(root string) (repo string, solve int, read []int) {
	all, _ := All()
	clone := ""
	for _, t := range all {
		if t.Unread {
			if clone == "" {
				clone = Clone(root)
			}
			if t.Clone == clone {
				read = append(read, t.ID)
				continue
			}
		}
		if t.Closed == "" && t.Keeper != "" {
			if repo == "" {
				repo = gitx.RemoteName(root)
			}
			if strings.EqualFold(repo, t.Keeper) {
				solve++
			}
		}
	}
	return repo, solve, read
}

// Clone names a clone with all its worktrees. The name is in its git folder, so it survives a
// move, and it is empty when nobody reported anything from here.
func Clone(root string) string {
	b, _ := os.ReadFile(cloneFile(root))
	return string(b)
}

func cloneFile(root string) string {
	dir, err := gitx.CommonDir(root)
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "repokit", "clone")
}

// name gives the clone its name the first time; of two at once, the first one stays.
// Without a name the feedback is still saved, and the command says that nobody will be told.
func name(root string) string {
	if file := cloneFile(root); file != "" && os.MkdirAll(filepath.Dir(file), 0o755) == nil {
		tmp := file + "." + rand.Text()
		if os.WriteFile(tmp, []byte(rand.Text()), 0o600) == nil {
			_ = os.Link(tmp, file)
		}
		_ = os.Remove(tmp)
	}
	return Clone(root)
}

// File only grows, so two agents can write at once and a number never changes.
func File() (string, error) {
	home, err := os.UserHomeDir()
	return filepath.Join(home, ".config", "repokit", "feedback.jsonl"), err
}

// Add writes a line from the current folder and returns how many threads there are, which is
// the number of a new one. No secret gets in the file.
func Add(e Entry) (int, error) {
	if rule, err := secrets.Text("feedback.txt", e.Text); err != nil {
		return 0, err
	} else if rule != "" {
		return 0, fmt.Errorf("the text has a possible secret (%s): take it out and try again", rule)
	}
	e.When = time.Now().Format(time.DateTime)
	if root, err := gitx.Root("."); err == nil {
		e.Repo, e.Clone = filepath.Base(root), name(root)
	}
	file, err := File()
	if err != nil {
		return 0, err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return 0, err
	}
	b, err := json.Marshal(e)
	if err != nil {
		return 0, err
	}
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, err
	}
	_, err = f.Write(append(b, '\n'))
	end, seekErr := f.Seek(0, io.SeekCurrent) // after this line, also when somebody else writes now
	if err := errors.Join(err, seekErr, f.Close()); err != nil {
		return 0, err
	}
	all, err := read(end)
	return len(all), err
}

func All() ([]*Thread, error) { return read(math.MaxInt64) }

// read takes the first bytes of the file.
func read(end int64) ([]*Thread, error) {
	file, err := File()
	if err != nil {
		return nil, err
	}
	f, err := os.Open(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	var all []*Thread
	r := bufio.NewReader(io.LimitReader(f, end)) // not a Scanner: one long line would hide every other
	for n := 1; ; n++ {
		line, err := r.ReadBytes('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		if len(line) == 0 {
			return all, nil
		}
		var e Entry
		if json.Unmarshal(line, &e) != nil {
			e = Entry{Text: fmt.Sprintf("(line %d of the file cannot be read)", n)} // the rest still can
		}
		if of := e.To + e.Done + e.Seen; of == 0 {
			if e.Skill == "" {
				e.Keeper = repokit
			}
			all = append(all, &Thread{Entry: e, ID: len(all) + 1})
		} else if of > 0 && of <= len(all) {
			all[of-1].add(e)
		}
	}
}

const recent = time.Hour

const lastFile = "repokit/last-block.txt"

// Remember keeps the last thing repokit stopped in this clone.
func Remember(root, command, output string) {
	_, _ = gitx.Save(root, lastFile, []byte(command+"\n"+output)) // feedback works without it
}

// Forget drops it: that command passed, or a feedback already took it.
func Forget(root, command string) {
	p, _ := gitx.Path(root, lastFile)
	if b, err := os.ReadFile(p); err == nil && strings.HasPrefix(string(b), command+"\n") {
		_ = os.Remove(p)
	}
}

const (
	maxBlock = 12
	maxLine  = 400 // a minified file is one line
)

// LastBlock is what repokit stopped here in the last hour, cut to its first lines. It is
// empty when they may have a secret.
func LastBlock(root string) string {
	p, _ := gitx.Path(root, lastFile)
	info, err := os.Stat(p)
	if err != nil || time.Since(info.ModTime()) > recent {
		return ""
	}
	b, _ := os.ReadFile(p)
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) > maxBlock {
		lines = append(lines[:maxBlock], "...")
	}
	for i, l := range lines {
		if r := []rune(l); len(r) > maxLine {
			lines[i] = string(r[:maxLine]) + "..."
		}
	}
	text := strings.Join(lines, "\n")
	if rule, err := secrets.Text("feedback.txt", text); err != nil || rule != "" {
		return ""
	}
	return text
}
