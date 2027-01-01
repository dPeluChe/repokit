package e2e

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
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

func TestUpdate(t *testing.T) {
	b := sandbox(t)
	dir := filepath.Join(b.home, "bin")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	srv := releases(t)
	build := func(v string) string {
		out := filepath.Join(t.TempDir(), "repokit")
		flags := "-X main.version=" + v + " -X github.com/dPeluChe/repokit/internal/update.Base=" + srv.URL
		if msg, err := exec.Command("go", "build", "-ldflags", flags, "-o", out, "../cmd/repokit").CombinedOutput(); err != nil {
			t.Fatal(string(msg))
		}
		return out
	}
	bin := filepath.Join(dir, "repokit")
	b.must("cp", build("1.0.0"), bin)
	b.fails([]string{"no published release"}, bin, "update")
	srv.publish("1.1.0", pack(t, build("1.1.0")))
	b.oldGuard()
	b.silent(b.must(bin, "update", "--background"), "agent guard") // nobody would see that Codex waits for a yes
	b.says(b.must(bin, "version"), "1.1.0")
	b.says(b.must("repokit", "doctor"), "older repokit")
	b.says(b.must(bin, "update"), "is the latest", "agent guard in "+b.home+"/.claude/settings.json")
	b.silent(b.must("repokit", "doctor"), "older repokit")
	b.silent(b.must(bin, "update"), "agent guard")
	b.write("../.codex/hooks.json", "{}") // a person took the guard out of Codex only
	b.oldGuard()
	b.silent(b.must(bin, "update"), ".codex")

	srv.publish("1.2.0", pack(t, build("1.2.0")))
	srv.sums = strings.Repeat("0", 64) + "  " + asset + "\n"
	b.fails([]string{"does not match its checksum"}, bin, "update")
	srv.publish("1.3.0", pack(t, build("1.2.9"))) // the wrong binary in the right file
	b.fails([]string{"does not run here"}, bin, "update")
	b.says(b.must(bin, "version"), "1.1.0")

	srv.publish("1.0.0", pack(t, build("1.0.0"))) // the owner rolls back
	b.oldGuard()
	b.says(b.must(bin, "update"), "repokit 1.1.0 -> 1.0.0", "agent guard in")
}

var asset = fmt.Sprintf("repokit_%s_%s.tar.gz", runtime.GOOS, runtime.GOARCH)

func pack(t *testing.T, bin string) []byte {
	t.Helper()
	body, err := os.ReadFile(bin)
	if err != nil {
		t.Fatal(err)
	}
	return tarred(t, "repokit", body)
}
