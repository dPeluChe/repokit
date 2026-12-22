package secrets

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/zricethezav/gitleaks/v8/sources"

	"github.com/dPeluChe/repokit/internal/gitx"
)

// Diff says what to scan: the arguments of a git diff or log, and its environment.
type Diff struct{ Args, Env []string }

// Commits scans what each commit added; for a merge, only what the person resolving it wrote.
func Commits(logArgs []string) Diff {
	return Diff{Args: append([]string{"log", "--format=commit %H", "--remerge-diff"}, logArgs...)}
}

// source replaces the git reader of gitleaks, which stops at the first warning git prints or
// at the first diff it cannot read, and reports neither.
type source struct {
	root string
	diff Diff
	err  error // DetectSource drops the error of its source
}

func (s *source) Fragments(ctx context.Context, yield sources.FragmentsFunc) error {
	s.err = s.read(ctx, yield)
	return s.err
}

func (s *source) read(ctx context.Context, yield sources.FragmentsFunc) error {
	// attributes read from an empty tree: `*.json binary` in a repo cannot hide a file
	empty, err := gitx.Run(s.root, "hash-object", "-t", "tree", os.DevNull)
	if err != nil {
		return err
	}
	args := []string{"--attr-source=" + empty, s.diff.Args[0], "-p", "-U0", "--no-ext-diff", "--no-textconv"}
	cmd := exec.CommandContext(ctx, "git", append(args, s.diff.Args[1:]...)...)
	cmd.Dir, cmd.Env = s.root, append(os.Environ(), s.diff.Env...)
	var warnings bytes.Buffer
	cmd.Stderr = &warnings
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	var wg sync.WaitGroup
	slots := make(chan struct{}, runtime.NumCPU())
	readErr := parse(out, func(f sources.Fragment) {
		slots <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-slots; wg.Done() }()
			_ = yield(f, nil) // it returns an error only when it is given one
		}()
	})
	wg.Wait()
	_, _ = io.Copy(io.Discard, out) // git must not wait for a reader that gave up
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("git %s: %w: %s", s.diff.Args[0], err, strings.TrimSpace(warnings.String()))
	}
	return readErr
}

var hunk = regexp.MustCompile(`^@@ -\d+(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

// parse reads the output of git with -U0. Each hunk says how many lines it has, so the text
// of a file is never taken for a header.
func parse(r io.Reader, yield func(sources.Fragment)) error {
	in := bufio.NewReader(r)
	var commit, file string
	for {
		line, err := in.ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		switch {
		case strings.HasPrefix(line, "commit "):
			commit = strings.TrimSpace(line[len("commit "):])
		case strings.HasPrefix(line, "diff --git "):
			file = ""
		case strings.HasPrefix(line, "+++ "):
			if file, err = newPath(line[len("+++ "):]); err != nil {
				return err
			}
		case strings.HasPrefix(line, "@@"):
			m := hunk.FindStringSubmatch(line)
			if m == nil || file == "" {
				return fmt.Errorf("cannot read this diff line: %.80q", line)
			}
			start, _ := strconv.Atoi(m[2])
			added, err := body(in, count(m[1]), count(m[3]))
			if err != nil {
				return fmt.Errorf("%s: %w", file, err)
			}
			if added != "" {
				yield(sources.Fragment{CommitSHA: commit, FilePath: file, Raw: added, StartLine: start})
			}
		}
		if err != nil {
			return nil
		}
	}
}

func count(s string) int {
	if s == "" {
		return 1
	}
	n, _ := strconv.Atoi(s)
	return n
}

func body(in *bufio.Reader, removed, added int) (string, error) {
	var b strings.Builder
	for removed > 0 || added > 0 {
		line, err := in.ReadString('\n')
		if line == "" {
			return "", fmt.Errorf("the diff ends too soon: %w", err)
		}
		switch line[0] {
		case '-':
			removed--
		case '+':
			added--
			b.WriteString(line[1:])
		case '\\': // "\ No newline at end of file"
		default:
			return "", fmt.Errorf("cannot read this diff line: %.80q", line)
		}
	}
	return b.String(), nil
}

// newPath reads what follows "+++ ": git quotes odd names and ends one with spaces in a tab.
func newPath(s string) (string, error) {
	s = strings.TrimSuffix(strings.TrimSuffix(s, "\n"), "\t")
	if strings.HasPrefix(s, `"`) {
		var err error
		if s, err = strconv.Unquote(s); err != nil {
			return "", fmt.Errorf("cannot read this file name: %s", s)
		}
	}
	return strings.TrimPrefix(s, "b/"), nil
}
