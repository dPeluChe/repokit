package e2e

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"io"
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

func tarred(t *testing.T, name, text string) []byte {
	t.Helper()
	var b bytes.Buffer
	g := gzip.NewWriter(&b)
	w := tar.NewWriter(g)
	if err := w.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(text))}); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(w, text); err != nil || w.Close() != nil || g.Close() != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestSecretsInsideArchives(t *testing.T) {
	b := sandbox(t)
	b.remote()
	for name, content := range map[string][]byte{
		"export.zip":  zipped(t, "users/plain.jsonl", []byte(token)),
		"export.tgz":  tarred(t, "plain.jsonl", token),
		"nested.zip":  zipped(t, "in.zip", zipped(t, "a.txt", []byte(token))),
		"my data.zip": zipped(t, "a b.txt", []byte(token)),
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
	b.fails([]string{"BLOCKED secrets", "export.zip!plain.jsonl"}, "git", "push")
	out := b.fails([]string{"BLOCKED secrets"}, "repokit", "gate")
	_, line, _ := strings.Cut(out, "add this line to .gitleaksignore: ")
	line, _, _ = strings.Cut(line, "\n")
	b.write(".gitleaksignore", line+"\n")
	b.silent(b.must("git", "push"), "BLOCKED")

	// what cannot be opened stops nothing
	b.write("broken.zip", "PK\x03\x04\x00\x00 not a zip")
	b.must("git", "add", "broken.zip")
	b.must("git", "commit", "-m", "x")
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

	b.write(".repokit.yml", "off: [data-files]\n")
	b.silent(b.must("repokit", "gate"), "data-files")
}
