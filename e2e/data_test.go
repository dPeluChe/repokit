package e2e

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"strings"
	"testing"
)

func zipped(t *testing.T, name string, content []byte) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	w, err := z.Create(name)
	if err == nil {
		_, err = w.Write(content)
	}
	if err != nil || z.Close() != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func tarred(t *testing.T, name string, content []byte) []byte {
	t.Helper()
	var b bytes.Buffer
	g := gzip.NewWriter(&b)
	w := tar.NewWriter(g)
	if err := w.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(content))}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(content); err != nil || w.Close() != nil || g.Close() != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestSecretsInsideArchives(t *testing.T) {
	b := sandbox(t)
	b.remote()
	for name, content := range map[string][]byte{
		"export.zip":      zipped(t, "users/plain.jsonl", []byte(token)),
		"export.tgz":      tarred(t, "plain.jsonl", []byte(token)),
		"nested.zip":      zipped(t, "in.zip", zipped(t, "a.txt", []byte(token))),
		"my data.zip":     zipped(t, "a b.txt", []byte(token)),
		"app.browser.zip": zipped(t, `users\a.txt`, []byte(token)),
	} {
		b.write(name, string(content))
		b.must("git", "add", name)
		b.fails([]string{"BLOCKED secrets", name + "!"}, "git", "commit", "-m", "x")
		b.must("git", "rm", "-q", "--cached", name)
		b.fails([]string{"BLOCKED secrets", name + "!"}, "repokit", "gate") // git does not have it yet
		b.must("rm", name)
	}

	// already in a commit: the push and the gate look too, and a reviewed one can be let through
	b.write("export.zip", string(zipped(t, "plain.jsonl", []byte(token))))
	b.must("git", "add", ".")
	b.must("git", "commit", "--no-verify", "-m", "x")
	b.fails([]string{"BLOCKED secrets", "export.zip!/plain.jsonl"}, "git", "push")
	out := b.fails([]string{"BLOCKED secrets"}, "repokit", "gate")
	_, line, _ := strings.Cut(out, "add this line to .gitleaksignore: ")
	line, _, _ = strings.Cut(line, "\n")
	b.write(".gitleaksignore", line+"\n")
	b.silent(b.must("git", "push"), "BLOCKED")

	// a name as Windows writes it can be let through too, and the exceptions of gitleaks count inside
	b.write("win.zip", string(zipped(t, `users\a.txt`, []byte(token))))
	_, line, _ = strings.Cut(b.fails([]string{"BLOCKED secrets"}, "repokit", "gate"), "add this line to .gitleaksignore: ")
	line, _, _ = strings.Cut(line, "\n")
	b.write(".gitleaksignore", line+"\n")
	b.write("nm.zip", string(zipped(t, "node_modules/pkg/a.js", []byte(guessed))))
	b.silent(b.must("repokit", "gate"), "BLOCKED")

	// what cannot be opened stops nothing, and somebody is told
	b.write("broken.zip", "PK\x03\x04\x00\x00 not a zip")
	b.write("a.7z", "7z\xBC\xAF\x27\x1C\x00")
	b.must("git", "add", ".")
	b.says(b.must("git", "commit", "-m", "x"), "note secrets  broken.zip could not be opened", "note secrets  a.7z is a kind of archive that is not opened")
}

func TestDataFiles(t *testing.T) {
	const dump = "-- PostgreSQL database dump\n\nCOPY public.users (id, email) FROM stdin;\n1\ta@example.org\n\\.\n"
	b := sandbox(t)
	b.remote()
	b.write("old.zip", string(zipped(t, "a.txt", []byte("x"))))
	b.must("git", "add", ".")
	b.says(b.must("git", "commit", "-m", "x"), "note data-files", "old.zip  ")
	b.must("git", "push")
	b.must("git", "switch", "-qc", "feat")

	want := map[string]string{
		"export.zip": string(zipped(t, "a.txt", []byte("x"))), "db/app.sqlite": "SQLite\x00", "dump.rdb": "R\x00",
		"backup.sql": dump, "db/respaldos/2612/users.json": "[]\n", "prod-backup/a.csv": "a\n",
	}
	quiet := map[string]string{
		"db/migrations/001.sql": "CREATE TABLE a (id int);\nINSERT INTO a VALUES (1);\n", "schema.sql": "-- PostgreSQL database dump\nCREATE TABLE a (id int);\n",
		"testdata/a.zip": "PK\x00", "tests/fixtures/a.db": "x\x00", "vendor/a.tgz": "x\x00", "src/backup/index.ts": "export {}\n",
		"src/a.ts.bak": "x\n", "Thumbs.db": "x\x00", "backups/README.md": "x\n",
	}
	for _, files := range []map[string]string{want, quiet} {
		for f, text := range files {
			b.write(f, text)
		}
	}
	says := []string{"note data-files  an archive, a database or a backup"}
	for f := range want {
		says = append(says, "  "+f+"  ")
	}
	not := []string{"old.zip"}
	for f := range quiet {
		not = append(not, f+"  ")
	}
	out := b.must("repokit", "gate")
	b.says(out, says...)
	b.silent(out, not...)
	b.must("git", "add", ".")
	out = b.must("git", "commit", "-m", "x")
	b.says(out, says...)
	b.silent(out, not...)

	b.write("export.zip", string(zipped(t, "b.txt", []byte("y")))) // it was there: a new version of it is not news
	b.must("git", "add", ".")
	b.silent(b.must("git", "commit", "-m", "x"), "data-files")
	b.says(b.must("repokit", "orphans"), "data", "old.zip", "export.zip")

	b.write(".gitignore", "prod-backup/\n")
	out = b.must("repokit", "gate")
	b.says(out, "  prod-backup/a.csv  2 bytes; .gitignore has it, but git still tracks it: `git rm --cached` takes it out")
	b.silent(out, "dump.rdb  2 bytes;")
	b.write(".gitignore", "")

	b.must("git", "rm", "-q", "export.zip", "backup.sql", "db/migrations/001.sql") // gone from the end of the branch, not from what a push sends
	b.must("git", "commit", "-m", "x")
	b.says(b.must("repokit", "gate"), "  export.zip  not here any more, but a commit has it", "  dump.rdb  ", "  backup.sql  not here any more")

	b.write("big.zip", strings.Repeat("x", 1<<20+1))
	b.says(b.must("repokit", "gate"), "note uncommitted  new files over 1 MB are not read until you `git add` them\n  big.zip")

	b.write(".repokit.yml", "off: [data-files]\n")
	b.silent(b.must("repokit", "gate"), "data-files")
}
