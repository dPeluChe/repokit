package secrets

import (
	"bytes"
	"context"
	"errors"
	"regexp"
	"strings"

	"github.com/zricethezav/gitleaks/v8/sources"
)

const (
	// MaxArchive is the biggest archive that is opened to look for secrets.
	MaxArchive = 50 << 20
	maxInside  = 200 << 20 // a small archive can hold any size
	maxDepth   = 3
)

var archive = regexp.MustCompile(`(?i)\.(zip|tar|tgz|gz|tbz2?|bz2|txz|xz|tzst|zst|7z|rar)$`)

// IsArchive says whether the secret scan looks inside a file.
func IsArchive(file string) bool { return archive.MatchString(file) }

// The reader knows an archive by its name, and only by the long one.
var short = regexp.MustCompile(`(?i)\.t(gz|bz2?|xz|zst)$`)

func longName(file string) string {
	return short.ReplaceAllStringFunc(file, func(ext string) string {
		if ext = strings.ToLower(ext[2:]); ext == "bz" {
			ext = "bz2"
		}
		return ".tar." + ext
	})
}

var errFull = errors.New("enough")

// inside scans the files of an archive. One that is broken or has a password is left alone: there is
// nothing to read in it.
func inside(ctx context.Context, f binary, content []byte, scan func(sources.Fragment)) {
	left := maxInside
	file := &sources.File{Content: bytes.NewReader(content), Path: longName(f.path), MaxArchiveDepth: maxDepth}
	_ = file.Fragments(ctx, func(part sources.Fragment, err error) error {
		if err != nil {
			return nil // the next file may be fine
		}
		if left -= len(part.Raw); left < 0 {
			return errFull
		}
		scan(sources.Fragment{CommitSHA: f.commit, FilePath: f.path + strings.TrimPrefix(part.FilePath, longName(f.path)), Raw: part.Raw, StartLine: part.StartLine})
		return nil
	})
}
