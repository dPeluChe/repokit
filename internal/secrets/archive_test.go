package secrets

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"slices"
	"strings"
	"testing"

	"github.com/zricethezav/gitleaks/v8/sources"
)

type inner struct{ name, text string }

func zipOf(t *testing.T, flags uint16, files ...inner) string {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, f := range files {
		w, err := z.CreateHeader(&zip.FileHeader{Name: f.name, Method: zip.Deflate, Flags: flags})
		if err == nil {
			_, err = w.Write([]byte(f.text))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func gzOf(t *testing.T, text string) string {
	t.Helper()
	var b bytes.Buffer
	g := gzip.NewWriter(&b)
	if _, err := g.Write([]byte(text)); err != nil || g.Close() != nil {
		t.Fatal(err)
	}
	return b.String()
}

func tarOf(t *testing.T, files ...inner) string {
	t.Helper()
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	for _, f := range files {
		if err := w.WriteHeader(&tar.Header{Name: f.name, Mode: 0o600, Size: int64(len(f.text))}); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(f.text)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestArchive(t *testing.T) {
	a := inner{"a.txt", "hi\n"}
	deep := zipOf(t, 0, a)
	for range maxDepth {
		deep = zipOf(t, 0, inner{"in.zip", deep})
	}
	const passed = "has files that could not be read"
	for name, c := range map[string]struct {
		content string
		want    []string
		why     string
	}{
		// a part of the name that is another kind for the reader of gitleaks: brotli, s2, tar
		"app.browser.zip":    {content: zipOf(t, 0, a), want: []string{"!/a.txt"}},
		"data.s2.zip":        {content: zipOf(t, 0, a), want: []string{"!/a.txt"}},
		"release.target.zip": {content: zipOf(t, 0, a), want: []string{"!/a.txt"}},
		"names.zip": {content: zipOf(t, 0, inner{"env.browser.js", "x"}, inner{"build.target.ts", "x"}, inner{".browserslistrc", "x"}, inner{`users\b.txt`, "x"}, inner{"../../up.txt", "x"}, inner{"/etc/c", "x"}),
			want: []string{"!/env.browser.js", "!/build.target.ts", "!/.browserslistrc", "!/users/b.txt", "!/up.txt", "!/etc/c"}},
		"A.TGZ":       {content: gzOf(t, tarOf(t, a)), want: []string{"!/a.txt"}},
		"dump.sql.gz": {content: gzOf(t, "x\n"), want: []string{""}},
		"in.zip":      {content: zipOf(t, 0, inner{"in.tgz", gzOf(t, tarOf(t, a, inner{"b.zip", zipOf(t, 0, a)}))}, a), want: []string{"!/in.tgz!/a.txt", "!/in.tgz!/b.zip!/a.txt", "!/a.txt"}},
		"image.zip":   {content: zipOf(t, 0, inner{"a.png", "\x89PNG\x00"}, inner{"empty", ""}, a), want: []string{"!/a.txt"}},
		"deep.zip":    {content: deep, why: passed},
		"locked.zip":  {content: zipOf(t, 1, a), why: passed},
		"half.zip":    {content: zipOf(t, 0, inner{"in.gz", "no gz"}, inner{"in.rar", "x"}, a), want: []string{"!/a.txt"}, why: passed},
		"broken.zip":  {content: "PK\x03\x04", why: "could not be opened"},
		"cut.tar.gz":  {content: gzOf(t, tarOf(t, a))[:40], why: "could not be opened"},
		// what an old Windows wrote: a name that is not UTF-8 is longer in lower case
		"win.zip":   {content: zipOf(t, 0, inner{"1. Educaci\xa2n y formaci\xa2n", "x"}, inner{".\u023a\u023a", "x"}, a), want: []string{"!/1. Educaci\xa2n y formaci\xa2n", "!/.\u023a\u023a", "!/a.txt"}},
		"magic.zip": {content: zipOf(t, 0, inner{"countries.csv", "MZ,Mozambique\n"}, inner{"a.ps", "%!PS\n"}), want: []string{"!/countries.csv", "!/a.ps"}},
		"a.7z":      {content: "7z\xBC\xAF\x27\x1C", why: "is a kind of archive that is not opened"},
	} {
		t.Run(name, func(t *testing.T) {
			var got []string
			w := walk{text: 1 << 20, flow: 1 << 20, scan: func(f sources.Fragment) { got = append(got, strings.TrimPrefix(f.FilePath, name)) }}
			if why := w.archive(binary{path: name}, name, []byte(c.content)); why != c.why || !slices.Equal(got, c.want) {
				t.Errorf("got %q %q, want %q %q", got, why, c.want, c.why)
			}
		})
	}
}

// A small archive can hold any size, and many of them more: the limits are for all.
func TestArchiveHasLimits(t *testing.T) {
	const full = "was not read to the end, there is too much inside"
	text, zeros := strings.Repeat("a\n", 3000), strings.Repeat("\x00", 9000)
	for name, c := range map[string][]string{
		"text.zip":   {zipOf(t, 0, inner{"a", text}), "", full},
		"text.gz":    {gzOf(t, text), "", full},
		"zeros.tgz":  {gzOf(t, tarOf(t, inner{"a", zeros})), full, full},
		"zeros.zip":  {zipOf(t, 0, inner{"a.tar", tarOf(t, inner{"a", zeros})}), full, full},
		"zipped.tgz": {gzOf(t, tarOf(t, inner{"a.zip", zipOf(t, 0, inner{"a", zeros}) + zeros})), full, full},
	} {
		t.Run(name, func(t *testing.T) {
			w := walk{text: 8000, flow: 9000, scan: func(sources.Fragment) {}}
			for i, want := range c[1:] {
				if why := w.archive(binary{path: name}, name, []byte(c[0])); why != want {
					t.Errorf("%d: got %q, want %q", i, why, want)
				}
			}
		})
	}
}

// An archive reader that panics must not stop a commit.
func TestArchiveThatPanics(t *testing.T) {
	w := walk{text: 1 << 20, flow: 1 << 20, scan: func(sources.Fragment) { panic("no") }}
	if why := w.archive(binary{path: "a.zip"}, "", []byte(zipOf(t, 0, inner{"a", "x"}))); why != "has files that could not be read" {
		t.Error(why)
	}
}

// Wherever a text is cut, one of the pieces has the whole secret, with its line.
func TestPiecesOverlap(t *testing.T) {
	const secret = "THE-SECRET-IS-LONG-ENOUGH-TO-BE-CUT"
	for name, row := range map[string]string{"rows": strings.Repeat("x", 99) + "\n", "one line": "x"} {
		t.Run(name, func(t *testing.T) {
			filler := strings.Repeat(row, 3*maxPiece/len(row))
			for _, cut := range []int{33_000, maxPiece, 2*maxPiece - overlap} {
				for at := cut - 60; at < cut+60; at += 7 {
					text, line := filler[:at]+secret+filler[at:], 1+strings.Count(filler[:at], "\n")
					found := false
					w := walk{text: 1 << 30, flow: 1 << 30, scan: func(f sources.Fragment) {
						if before, _, ok := strings.Cut(f.Raw, secret); ok {
							found = true
							if got := f.StartLine + strings.Count(before, "\n"); got != line {
								t.Errorf("at %d: line %d, want %d", at, got, line)
							}
						}
					}}
					if err := w.leaf(strings.NewReader(text), "a"); err != nil || !found {
						t.Errorf("at %d: lost, %v", at, err)
					}
				}
			}
		})
	}
}

func TestArchiveName(t *testing.T) {
	a := inner{"a.txt", "x"}
	for file, c := range map[string]struct{ content, want string }{
		"notes.dat":   {gzOf(t, "x"), "notes.dat.gz"},
		"backup":      {zipOf(t, 0, a), "backup.zip"},
		"old":         {tarOf(t, a), "old.tar"},
		"x.bin":       {"7z\xBC\xAF\x27\x1C", "x.bin.7z"},
		"a.zip":       {"no zip", "a.zip"},
		"fast":        {"BZh11AY&SY", "fast.bz2"},
		"best":        {"BZh91AY&SY", "best.bz2"},
		"Report.DOCX": {zipOf(t, 0, a), ""},
		"BZh.txt":     {"BZh", ""},
		"empty":       {"", ""},
	} {
		if got := archiveName(file, []byte(c.content)); got != c.want {
			t.Errorf("%s: %q", file, got)
		}
	}
}

func TestIsText(t *testing.T) {
	log := strings.Repeat("a line of a log\n", 20)
	for text, want := range map[string]bool{
		"": true, "ñ\n": true, log + "\x00" + log: true,
		"\x00": false, "a\x00b\x00": false, "SQLite format 3\x00" + strings.Repeat("\x00", 90) + log: false,
	} {
		if isText([]byte(text)) != want {
			t.Errorf("%q", text)
		}
	}
}
