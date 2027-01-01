package e2e

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"testing"
)

type fakeReleases struct {
	*httptest.Server
	latest, sums string
	archive      []byte
}

func (f *fakeReleases) publish(version string, archive []byte) {
	f.latest, f.archive = version, archive
	f.sums = fmt.Sprintf("%x  %s\n", sha256.Sum256(archive), asset)
}

func releases(t *testing.T) *fakeReleases {
	t.Helper()
	f := &fakeReleases{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/latest" && f.latest == "":
			http.Redirect(w, r, "/releases", http.StatusFound) // what GitHub does with none
		case r.URL.Path == "/latest":
			http.Redirect(w, r, "/tag/v"+f.latest, http.StatusFound)
		case strings.HasPrefix(r.URL.Path, "/download/") && !strings.HasPrefix(r.URL.Path, "/download/v"+f.latest+"/"):
			http.NotFound(w, r)
		case path.Base(r.URL.Path) == "SHA256SUMS":
			_, _ = fmt.Fprint(w, f.sums)
		case path.Base(r.URL.Path) == asset:
			_, _ = w.Write(f.archive)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.Close)
	return f
}
