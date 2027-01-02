// Package update keeps one repokit per machine current.
package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"
)

// Base is where the releases live; tests point it at a local server.
var Base = "https://github.com/dPeluChe/repokit/releases"

const (
	every   = 24 * time.Hour
	maxSize = 200 << 20
)

// Background is the flag of an update nobody is looking at.
const Background = "--background"

var client = &http.Client{Timeout: 2 * time.Minute, CheckRedirect: func(to *http.Request, via []*http.Request) error {
	if via[0].URL.Scheme == "https" && to.URL.Scheme != "https" || len(via) > 9 {
		return errors.New("refused to follow " + to.URL.Redacted())
	}
	return nil
}}

// Latest is the version of the release marked latest: marking an older one rolls every
// machine back.
func Latest() (string, error) {
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := c.Head(Base + "/latest")
	if err != nil {
		return "", err
	}
	defer func() { _ = res.Body.Close() }()
	to := res.Header.Get("Location")
	if to == "" { // a limit of requests, a proxy or a problem of the server
		return "", fmt.Errorf("could not ask for the latest version: %s answered %s. Try again later", Base, res.Status)
	}
	tag := path.Base(to)
	if !strings.HasPrefix(tag, "v") {
		return "", errors.New("there is no published release yet")
	}
	return strings.TrimPrefix(tag, "v"), nil
}

// asset is the release file for this machine.
func asset() string { return fmt.Sprintf("repokit_%s_%s.tar.gz", runtime.GOOS, runtime.GOARCH) }

// Apply replaces bin with that version, only after its checksum matches and it runs.
func Apply(bin, version string) error {
	dir := Base + "/download/v" + version + "/"
	sums, err := get(dir + "SHA256SUMS")
	if err != nil {
		return err
	}
	archive, err := get(dir + asset())
	if err != nil {
		return err
	}
	sum := sha256.Sum256(archive)
	if !slices.Contains(strings.Split(string(sums), "\n"), hex.EncodeToString(sum[:])+"  "+asset()) {
		return errors.New("the download does not match its checksum: nothing changed")
	}
	next, err := extract(archive)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(bin), ".repokit-*") // same disk, so the rename is atomic
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(next); err != nil {
		return err
	}
	if err := errors.Join(tmp.Chmod(0o755), tmp.Close()); err != nil {
		return err
	}
	out, err := exec.Command(tmp.Name(), "version").Output()
	if got := strings.TrimSpace(string(out)); err != nil || got != version {
		return fmt.Errorf("the new version does not run here (%q, %v): nothing changed", got, err)
	}
	return os.Rename(tmp.Name(), bin)
}

func get(url string) ([]byte, error) {
	res, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, res.Status)
	}
	return io.ReadAll(io.LimitReader(res.Body, maxSize))
}

func extract(archive []byte) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	for r := tar.NewReader(gz); ; {
		h, err := r.Next()
		if err != nil {
			return nil, fmt.Errorf("repokit is not in the download: %w", err)
		}
		if path.Base(h.Name) == "repokit" {
			return io.ReadAll(io.LimitReader(r, maxSize))
		}
	}
}

// InBackground starts at most one update a day and never makes a push wait.
func InBackground(version string) {
	if version == "dev" || os.Getenv("CI") != "" || os.Getenv("REPOKIT_NO_UPDATE") != "" {
		return
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return
	}
	stamp := filepath.Join(cache, "repokit", "last-update-check")
	if info, err := os.Stat(stamp); err == nil && time.Since(info.ModTime()) < every {
		return
	}
	bin, err := os.Executable()
	if err != nil || os.MkdirAll(filepath.Dir(stamp), 0o755) != nil {
		return
	}
	log, err := os.Create(stamp) // it also keeps what the last check said
	if err != nil {
		return
	}
	defer func() { _ = log.Close() }()
	cmd := exec.Command(bin, "update", Background)
	cmd.Dir, cmd.Stdout, cmd.Stderr = filepath.Dir(stamp), log, log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if cmd.Start() == nil {
		_ = cmd.Process.Release()
	}
}
