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
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/zricethezav/gitleaks/v8/sources"

	"github.com/dPeluChe/repokit/internal/gitx"
)

// Diff says what to scan: the arguments of a git diff or log, its stdin and environment.
type Diff struct {
	Args, Env []string
	Stdin     string
	Unread    func(file, why string) // told about an archive that was not read to the end; can be nil
}

// Message is the File of a finding in the text of a commit.
const Message = "commit message"

// Commits scans what each commit added and says; for a merge, only what the person resolving it wrote.
// The message goes one space in, so no line of it looks like one of git.
func Commits(c gitx.Commits) Diff {
	return Diff{Args: append([]string{"log", "--format=commit %H%n%w(0,1,1)%B", "--remerge-diff"}, c.Args...), Stdin: c.Stdin}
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
	plain, err := gitx.NoAttributes(s.root)
	if err != nil {
		return err
	}
	args := []string{plain, s.diff.Args[0], "-p", "-U0", "--inter-hunk-context=0", "--full-index", "--no-ext-diff", "--no-textconv"}
	cmd := exec.CommandContext(ctx, "git", append(args, s.diff.Args[1:]...)...)
	cmd.Dir, cmd.Env, cmd.Stdin = s.root, append(os.Environ(), s.diff.Env...), strings.NewReader(s.diff.Stdin)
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
	scan := func(f sources.Fragment) {
		slots <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-slots; wg.Done() }()
			_ = yield(f, nil) // it returns an error only when it is given one
		}()
	}
	binaries, readErr := parse(out, scan)
	defer wg.Wait()
	_, _ = io.Copy(io.Discard, out) // git must not wait for a reader that gave up
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("git %s: %w: %s", s.diff.Args[0], err, strings.TrimSpace(warnings.String()))
	}
	if readErr != nil {
		return readErr
	}
	return s.marked(binaries, scan)
}

// marked scans the archives, and the files git calls binary only because an attribute outside the repo
// says so.
func (s *source) marked(files []binary, scan func(sources.Fragment)) error {
	if len(files) == 0 {
		return nil
	}
	var ids strings.Builder
	for _, f := range files {
		ids.WriteString(f.blob + "\n")
	}
	cmd := exec.Command("git", "cat-file", "--batch")
	cmd.Dir, cmd.Stdin = s.root, strings.NewReader(ids.String())
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	in, w := bufio.NewReaderSize(out, 8<<10), walk{scan: scan, text: maxText, flow: maxFlow}
	for _, f := range files {
		text, name, whole, err := blob(in, f.path)
		if errors.Is(err, errMissing) { // not committed yet: git has no copy
			text, err = os.ReadFile(filepath.Join(s.root, f.path))
			name, whole = archiveName(f.path, text), true
		}
		if err != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			return fmt.Errorf("%s: %w", f.path, err)
		}
		if name != "" {
			why := "is bigger than 50 MB"
			if whole && len(text) <= maxArchive {
				why = w.archive(f, name, text)
			}
			if why != "" && s.diff.Unread != nil {
				s.diff.Unread(f.path, why)
			}
		} else if isText(text) {
			scan(sources.Fragment{CommitSHA: f.commit, FilePath: f.path, Raw: string(text), StartLine: 1})
		}
	}
	return cmd.Wait()
}

var errMissing = errors.New("missing")

// blob reads one answer of cat-file --batch. Real binaries end at the first look, which is
// where git itself decides, unless they are archives that can be opened. name is the one of archiveName.
func blob(in *bufio.Reader, file string) (text []byte, name string, whole bool, err error) {
	header, err := in.ReadString('\n')
	if err != nil {
		return nil, "", false, err
	}
	f := strings.Fields(header)
	if len(f) != 3 {
		return nil, "", false, errMissing
	}
	size, err := strconv.Atoi(f[2])
	if err != nil {
		return nil, "", false, err
	}
	first, _ := in.Peek(min(size, 8000)) // a short one fails below
	name = archiveName(file, first)
	if whole = name != "" && size <= maxArchive || name == "" && isText(first); whole {
		text = make([]byte, size)
		_, err = io.ReadFull(in, text)
	} else {
		text = bytes.Clone(first)
		_, err = io.CopyN(io.Discard, in, int64(size))
	}
	if err != nil {
		return nil, "", false, err
	}
	_, err = in.ReadByte()
	return text, name, whole, err
}

var (
	index   = regexp.MustCompile(`^index [0-9a-f]+\.\.([0-9a-f]+)`)
	differs = regexp.MustCompile(`^Binary files .* and ("?b/.*) differ\n$`) // a deleted one ends in /dev/null
)

type binary struct{ commit, blob, path string }

// parse reads the output of git with -U0. Each hunk says how many lines it has, so the text
// of a file is never taken for a header.
func parse(r io.Reader, yield func(sources.Fragment)) (binaries []binary, err error) {
	in := bufio.NewReader(r)
	var commit, file, id string
	var message strings.Builder
	said := func() {
		if strings.TrimSpace(message.String()) != "" {
			yield(sources.Fragment{CommitSHA: commit, FilePath: Message, Raw: message.String(), StartLine: 1})
		}
		message.Reset()
	}
	defer said()
	for {
		line, err := in.ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		switch {
		case strings.HasPrefix(line, " "):
			message.WriteString(line[1:])
		case line == "\n":
			message.WriteString(line)
		case strings.HasPrefix(line, "commit "):
			said()
			commit = strings.TrimSpace(line[len("commit "):])
		case strings.HasPrefix(line, "diff --git "):
			said()
			file, id = "", ""
		case strings.HasPrefix(line, "index "):
			if m := index.FindStringSubmatch(line); m != nil {
				id = m[1]
			}
		case differs.MatchString(line):
			p, err := newPath(differs.FindStringSubmatch(line)[1])
			if err != nil {
				return nil, err
			}
			binaries = append(binaries, binary{commit, id, p})
		case strings.HasPrefix(line, "+++ "):
			if file, err = newPath(line[len("+++ "):]); err != nil {
				return nil, err
			}
		case strings.HasPrefix(line, "@@"):
			gone, fresh, start, ok := gitx.Hunk(line)
			if !ok || file == "" {
				return nil, fmt.Errorf("cannot read this diff line: %.80q", line)
			}
			added, err := body(in, gone, fresh)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", file, err)
			}
			if added != "" {
				yield(sources.Fragment{CommitSHA: commit, FilePath: file, Raw: added, StartLine: start})
			}
		}
		if err != nil {
			return binaries, nil
		}
	}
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
