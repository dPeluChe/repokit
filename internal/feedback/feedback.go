// Package feedback keeps what people and agents say about repokit, on this machine only.
package feedback

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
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
	if _, err := f.Write(append(b, '\n')); err != nil {
		return 0, errors.Join(err, f.Close())
	}
	if err := f.Close(); err != nil {
		return 0, err
	}
	all, err := All()
	for _, a := range all {
		if a.When == e.When && a.Text == e.Text {
			return a.ID, err
		}
	}
	return 0, err
}

func All() ([]Entry, error) {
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
	s := bufio.NewScanner(f)
	s.Buffer(nil, 1<<20)
	for n := 1; s.Scan(); n++ {
		var e Entry
		if err := json.Unmarshal(s.Bytes(), &e); err != nil {
			return nil, fmt.Errorf("%s:%d: %w", file, n, err)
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

func lastFile(root string) string {
	p, err := gitx.Path(root, "repokit/last-block.txt")
	if err != nil {
		return ""
	}
	return p
}

// Remember keeps the last thing repokit stopped in this clone.
func Remember(root, command, output string) {
	if p := lastFile(root); p != "" && os.MkdirAll(filepath.Dir(p), 0o755) == nil {
		_ = os.WriteFile(p, []byte(command+"\n"+output), 0o600)
	}
}

const maxBlock = 12

// LastBlock is what repokit stopped here in the last hour, cut to its first lines.
func LastBlock(root string) string {
	p := lastFile(root)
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
