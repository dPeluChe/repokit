// Package feedback keeps what people and agents say about repokit and the skills, on this
// machine only. Each one is a short thread: who reported it reads how it ended.
package feedback

import (
	"bufio"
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
)

// Repokit is the repo that keeps this tool.
const Repokit = "dPeluChe/repokit"

// Entry is a line of the file. One with To, Done or Seen belongs to the thread of that number.
type Entry struct {
	When    string `json:"when,omitempty"`
	Version string `json:"version,omitempty"`
	Skill   string `json:"skill,omitempty"`  // what it is about; empty is repokit itself
	Keeper  string `json:"keeper,omitempty"` // the repo that can change it, as owner/name
	Repo    string `json:"repo,omitempty"`
	Clone   string `json:"clone,omitempty"` // where it was written, the same for every worktree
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
	mine := t.Clone != "" && e.Clone == t.Clone
	switch {
	case e.Seen > 0:
		t.Unread = false
		return
	case e.Done > 0:
		t.Closed = e.When
	default:
		t.Closed = "" // an answer to a closed one opens it again
	}
	t.Unread = !mine && e.Text != ""
	if e.Text != "" {
		t.Answers = append(t.Answers, e)
	}
}

// About is what the thread talks about.
func (t *Thread) About() string {
	if t.Skill == "" {
		return "repokit"
	}
	return t.Skill
}

// KeptBy is true for the repo where the thread gets solved. The first ones did not say it.
func (t *Thread) KeptBy(repo string) bool {
	return strings.EqualFold(repo, t.Keeper) || t.Skill == "" && strings.EqualFold(repo, Repokit)
}

// Waiting is what a session in this repo should know: the threads open here to solve, and the
// ones it reported that have an answer nobody read.
func Waiting(root string) (solve, read []int) {
	all, err := All()
	if err != nil || len(all) == 0 {
		return nil, nil
	}
	repo, clone := gitx.RemoteName(root), Clone(root)
	for _, t := range all {
		switch {
		case t.Unread && t.Clone != "" && t.Clone == clone:
			read = append(read, t.ID)
		case t.Closed == "" && t.KeptBy(repo):
			solve = append(solve, t.ID)
		}
	}
	return solve, read
}

// Clone names a clone with all its worktrees, or is empty outside a repo.
func Clone(root string) string {
	dir, _ := gitx.Run(root, "rev-parse", "--path-format=absolute", "--git-common-dir")
	return dir
}

// File only grows, so two agents can write at once and a number never changes.
func File() (string, error) {
	home, err := os.UserHomeDir()
	return filepath.Join(home, ".config", "repokit", "feedback.jsonl"), err
}

// Add writes a line and returns how many threads there are, which is the number of a new one.
func Add(e Entry) (int, error) {
	e.When = time.Now().Format(time.DateTime)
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
	s := bufio.NewScanner(io.LimitReader(f, end))
	s.Buffer(nil, 1<<20)
	for n := 1; s.Scan(); n++ {
		var e Entry
		if json.Unmarshal(s.Bytes(), &e) != nil {
			e = Entry{Text: fmt.Sprintf("(line %d of the file cannot be read)", n)} // the rest still can
		}
		if of := e.To + e.Done + e.Seen; of == 0 {
			all = append(all, &Thread{Entry: e, ID: len(all) + 1})
		} else if of > 0 && of <= len(all) {
			all[of-1].add(e)
		}
	}
	return all, s.Err()
}

const recent = time.Hour

const lastFile = "repokit/last-block.txt"

// Remember keeps the last thing repokit stopped in this clone.
func Remember(root, command, output string) {
	_, _ = gitx.Save(root, lastFile, []byte(command+"\n"+output)) // feedback works without it
}

const maxBlock = 12

// LastBlock is what repokit stopped here in the last hour, cut to its first lines.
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
	return strings.Join(lines, "\n")
}
