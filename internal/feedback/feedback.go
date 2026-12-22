// Package feedback keeps what people and agents say about repokit, on this machine only.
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

type Entry struct {
	ID      int    `json:"-"`
	When    string `json:"when,omitempty"`
	Version string `json:"version,omitempty"`
	Repo    string `json:"repo,omitempty"`
	Text    string `json:"text,omitempty"`
	Blocked string `json:"blocked,omitempty"` // what repokit had just stopped
	Done    int    `json:"done,omitempty"`    // closes that entry
	Closed  string `json:"-"`
}

// File only grows, so two agents can write at once and a number never changes.
func File() (string, error) {
	home, err := os.UserHomeDir()
	return filepath.Join(home, ".config", "repokit", "feedback.jsonl"), err
}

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

func All() ([]Entry, error) { return read(math.MaxInt64) }

// read takes the first bytes of the file.
func read(end int64) ([]Entry, error) {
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
	var all []Entry
	s := bufio.NewScanner(io.LimitReader(f, end))
	s.Buffer(nil, 1<<20)
	for n := 1; s.Scan(); n++ {
		var e Entry
		if json.Unmarshal(s.Bytes(), &e) != nil {
			e = Entry{Text: fmt.Sprintf("(line %d of the file cannot be read)", n)} // the rest still can
		}
		if e.Done == 0 {
			e.ID = len(all) + 1
			all = append(all, e)
		} else if e.Done <= len(all) {
			all[e.Done-1].Closed = e.When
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
