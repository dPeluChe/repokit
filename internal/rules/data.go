package rules

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/dPeluChe/repokit/internal/gitx"
	"github.com/dPeluChe/repokit/internal/secrets"
	"github.com/dPeluChe/repokit/internal/tree"
)

var (
	database = regexp.MustCompile(`(?i)\.(sqlite3?|db3?|mdb|rdb|dump)$`)
	system   = regexp.MustCompile(`(^|/)Thumbs\.db$`)
	backup   = regexp.MustCompile(`(?i)(^|/)([\w.-]+[-_.])?(backups?|dumps?|respaldos?)([-_.][\w.-]+)?/(.*/)?[^/]+\.(jsonl?|ndjson|csv|tsv|xlsx?|parquet|sql)$`)
	sqlFile  = regexp.MustCompile(`(?i)\.sql$`)
	// what pg_dump, mysqldump and mariadb-dump write at the top; with rows, not only tables
	dumped = regexp.MustCompile(`(?m)^-- (PostgreSQL database|MySQL|MariaDB) dump`)
	rows   = regexp.MustCompile(`(?mi)^(INSERT INTO|COPY \S+ .*FROM stdin)`)
)

const maxSQL = 5 << 20

// DataFiles lists the archives, databases and backups in files: what they hold does not show in a review.
func DataFiles(root string, files []string) (out []string) {
	for _, f := range files {
		if tree.Borrowed(f) || tree.IsTest(f) || system.MatchString(f) {
			continue
		}
		info, err := os.Lstat(filepath.Join(root, f))
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		zipped := secrets.IsArchive(f)
		isData := zipped || database.MatchString(f) || backup.MatchString(f) || sqlFile.MatchString(f) && isDump(filepath.Join(root, f), info.Size())
		if !isData {
			continue
		}
		line := f + "  " + size(info.Size())
		if zipped && info.Size() > secrets.MaxArchive {
			line += "  too big: nobody looked inside for secrets"
		}
		out = append(out, line)
	}
	return out
}

// NewDataFiles are the ones that were not there before.
func NewDataFiles(root, before string, files []string) []string {
	if len(DataFiles(root, files)) == 0 {
		return nil
	}
	had, _ := gitx.Files(root, "ls-tree", "-r", "-z", "--name-only", "--full-tree", before) // no commit yet: all are new
	return DataFiles(root, slices.DeleteFunc(slices.Clone(files), func(f string) bool {
		_, was := slices.BinarySearch(had, f)
		return was
	}))
}

func isDump(path string, size int64) bool {
	if size > maxSQL {
		return true
	}
	b, _ := os.ReadFile(path)
	return dumped.Match(b) && rows.Match(b)
}

func size(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", n>>10)
	}
	return fmt.Sprintf("%d bytes", n)
}
