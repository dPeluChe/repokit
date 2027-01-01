package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
)

// server answers as the releases page does; the files are by name.
func server(t *testing.T, latest http.HandlerFunc, files map[string][]byte) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/latest" {
			latest(w, r)
		} else if b, ok := files[path.Base(r.URL.Path)]; ok {
			_, _ = w.Write(b)
		} else {
			http.NotFound(w, r)
		}
	}))
	old := Base
	Base = srv.URL
	t.Cleanup(func() { srv.Close(); Base = old })
}

func TestLatest(t *testing.T) {
	to := func(where string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, where, http.StatusFound) }
	}
	for name, c := range map[string]struct {
		answer    http.HandlerFunc
		want, err string
	}{
		"a release":       {to("/tag/v1.2.3"), "1.2.3", ""},
		"none yet":        {to("/releases"), "", "no published release"},
		"too many":        {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTooManyRequests) }, "", "429"},
		"a proxy says OK": {func(http.ResponseWriter, *http.Request) {}, "", "200"},
	} {
		server(t, c.answer, nil)
		got, err := Latest()
		if got != c.want || (err == nil) != (c.err == "") || err != nil && !strings.Contains(err.Error(), c.err) {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
}

func TestApply(t *testing.T) {
	pack := func(says string) []byte {
		var b bytes.Buffer
		gz := gzip.NewWriter(&b)
		w := tar.NewWriter(gz)
		body := "#!/bin/sh\necho " + says + "\n"
		err := w.WriteHeader(&tar.Header{Name: "repokit", Mode: 0o755, Size: int64(len(body))})
		if _, wrote := w.Write([]byte(body)); err != nil || wrote != nil || w.Close() != nil || gz.Close() != nil {
			t.Fatal("could not pack")
		}
		return b.Bytes()
	}
	good := pack("1.2.3")
	sums := func(b []byte) []byte { return fmt.Appendf(nil, "%x  %s\n", sha256.Sum256(b), asset()) }
	for name, c := range map[string]struct {
		files map[string][]byte
		err   string
	}{
		"good":              {map[string][]byte{asset(): good, "SHA256SUMS": sums(good)}, ""},
		"another checksum":  {map[string][]byte{asset(): good, "SHA256SUMS": sums([]byte("x"))}, "does not match its checksum"},
		"another version":   {map[string][]byte{asset(): pack("1.0.0"), "SHA256SUMS": sums(pack("1.0.0"))}, "does not run here"},
		"nothing published": {nil, "404"},
		"not an archive":    {map[string][]byte{asset(): []byte("x"), "SHA256SUMS": sums([]byte("x"))}, "EOF"},
	} {
		server(t, http.NotFound, c.files)
		dir := t.TempDir()
		bin := filepath.Join(dir, "repokit")
		if err := os.WriteFile(bin, []byte("old"), 0o755); err != nil {
			t.Fatal(err)
		}
		err := Apply(bin, "1.2.3")
		now, readErr := os.ReadFile(bin)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if changed := string(now) != "old"; (err == nil) != (c.err == "") || changed != (c.err == "") || err != nil && !strings.Contains(err.Error(), c.err) {
			t.Errorf("%s: %v, changed %v", name, err, changed)
		}
		if left, err := os.ReadDir(dir); err != nil || len(left) != 1 {
			t.Errorf("%s: it left %v (%v)", name, left, err)
		}
	}
}
