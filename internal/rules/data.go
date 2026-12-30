package rules

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"

	"github.com/dPeluChe/repokit/internal/secrets"
	"github.com/dPeluChe/repokit/internal/tree"
)

var (
	database = regexp.MustCompile(`(?i)\.(sqlite3?|db3?|mdb|rdb|dump)$`)
	aside    = regexp.MustCompile(`(^|/)(node_modules|vendor|third_party|Pods|testdata|(__)?fixtures?(__)?)/|(^|/)Thumbs\.db$`)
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
		sql := sqlFile.MatchString(f)
		named := secrets.IsArchive(f) || database.MatchString(f) || backup.MatchString(f)
		if !sql && !named || aside.MatchString(f) || tree.IsTest(f) {
			continue
		}
		info, err := os.Lstat(filepath.Join(root, f))
		switch {
		case err != nil && named:
			out = append(out, f+"  not here any more, but a commit has it")
		case err == nil && info.Mode().IsRegular() && (named || isDump(filepath.Join(root, f), info.Size())):
			out = append(out, f+"  "+size(info.Size()))
		}
	}
	return out
}

func isDump(path string, size int64) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	top := make([]byte, 4<<10)
	n, _ := io.ReadFull(f, top)
	if top = top[:n]; !dumped.Match(top) {
		return false
	}
	rest, _ := io.ReadAll(io.LimitReader(f, maxSQL))
	return size > maxSQL || rows.Match(append(top, rest...))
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
