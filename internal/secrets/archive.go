package secrets

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"path"
	"regexp"
	"strings"

	"github.com/klauspost/compress/zip"
	"github.com/mholt/archives"
	"github.com/zricethezav/gitleaks/v8/sources"
)

const (
	maxArchive = 50 << 20
	maxText    = 64 << 20  // read in all the archives of a scan, about ten seconds
	maxFlow    = 256 << 20 // comes out of them, text or not: a small one can hold any size
	maxDepth   = 3
)

var archive = regexp.MustCompile(`(?i)\.(zip|tar|tgz|gz|tbz2?|bz2|txz|xz|tzst|zst|7z|rar)$`)

// IsArchive goes by the name. The scan opens all but 7z, whose reader takes all the memory with a broken
// one, and rar.
func IsArchive(file string) bool { return archive.MatchString(file) }

var (
	short = map[string]string{".tgz": ".gz", ".tbz": ".bz2", ".tbz2": ".bz2", ".txz": ".xz", ".tzst": ".zst"}

	pressed = map[string]archives.Decompressor{".gz": archives.Gz{}, ".bz2": archives.Bz2{}, ".xz": archives.Xz{}, ".zst": archives.Zstd{}}
	packed  = map[string]archives.Extractor{".zip": archives.Zip{}, ".tar": archives.Tar{}}
)

var (
	errFull = errors.New("no more room")
	errKind = errors.New("not opened")
)

// walk reads the archives of a scan, and all of them share its limits.
type walk struct {
	scan       func(sources.Fragment)
	text, flow int
	file       binary
	skipped    bool // some file inside was not read
}

// archive says why it could not read all of one, or nothing.
func (w *walk) archive(f binary, content []byte) (why string) {
	w.file, w.skipped = f, false
	defer func() {
		if recover() != nil { // the readers are not ours, and a broken file must not stop a commit
			why = "could not be opened"
		}
	}()
	err := w.read(bytes.NewReader(content), f.path, f.path, 0)
	switch {
	case errors.Is(err, errFull):
		return "was not read to the end, there is too much inside"
	case errors.Is(err, errKind):
		return "is a kind of archive that is not opened"
	case err != nil:
		return "could not be opened"
	case w.skipped:
		return "has files that could not be read"
	}
	return ""
}

// read goes by the end of the name. The reader of gitleaks goes by any part of it, and does not open an
// app.browser.zip.
func (w *walk) read(r io.Reader, name, shown string, depth int) error {
	ext := strings.ToLower(path.Ext(name))
	name = name[:len(name)-len(ext)]
	if long := short[ext]; long != "" {
		name, ext = name+".tar", long
	}
	if kind := pressed[ext]; kind != nil {
		in, err := kind.OpenReader(r)
		if err != nil {
			return err
		}
		defer func() { _ = in.Close() }()
		return w.read(&flow{in, &w.flow}, name, shown, depth)
	}
	kind := packed[ext]
	switch {
	case kind == nil && !IsArchive(ext):
		return w.leaf(r, shown)
	case kind == nil || depth == maxDepth:
		return errKind
	}
	if _, seeks := r.(io.ReaderAt); ext == ".zip" && !seeks {
		b, err := io.ReadAll(io.LimitReader(r, int64(w.text)+1))
		if w.text -= len(b); w.text < 0 {
			return errFull
		}
		if err != nil {
			return err
		}
		r = bytes.NewReader(b)
	}
	return kind.Extract(context.Background(), r, func(_ context.Context, m archives.FileInfo) error {
		if !m.Mode().IsRegular() {
			return nil
		}
		err := w.member(m, shown, depth+1)
		if errors.Is(err, errFull) {
			return err
		}
		w.skipped = w.skipped || err != nil // the next one may be fine
		return nil
	})
}

func (w *walk) member(m archives.FileInfo, in string, depth int) error {
	if h, ok := m.Header.(zip.FileHeader); ok && h.Flags&1 != 0 {
		return errKind // it has a password
	}
	r, err := m.Open()
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()
	name := path.Clean("/" + strings.ReplaceAll(m.NameInArchive, `\`, "/"))
	return w.read(r, name, in+"!"+name, depth)
}

func (w *walk) leaf(r io.Reader, shown string) error {
	in := bufio.NewReaderSize(r, 8000)
	if first, _ := in.Peek(8000); bytes.Contains(first, []byte{0}) {
		return nil // no text, as git sees it
	}
	file := sources.File{Content: in, Path: "text"} // a name that is no archive
	return file.Fragments(context.Background(), func(part sources.Fragment, err error) error {
		if w.text -= len(part.Raw); w.text < 0 {
			return errFull
		}
		if part.Raw != "" {
			w.scan(sources.Fragment{CommitSHA: w.file.commit, FilePath: shown, Raw: part.Raw, StartLine: part.StartLine})
		}
		return err
	})
}

type flow struct {
	io.Reader
	left *int
}

func (f *flow) Read(p []byte) (int, error) {
	n, err := f.Reader.Read(p)
	if *f.left -= n; *f.left < 0 {
		return n, errFull
	}
	return n, err
}
