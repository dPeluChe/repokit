package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstaller(t *testing.T) {
	b := sandbox(t)
	script, err := filepath.Abs("../install.sh")
	if err != nil {
		t.Fatal(err)
	}
	srv, bin := releases(t), filepath.Join(b.home, "bin")
	srv.publish("1.0.0", pack(t, filepath.Join(binDir, "repokit")))
	env := []string{"REPOKIT_RELEASES=" + srv.URL, "REPOKIT_BIN=" + bin}
	run := func(more ...string) []string {
		return append(append(append([]string{}, env...), more...), "sh", script)
	}

	b.says(b.must("env", run()...), "repokit 1.0.0 in "+bin)
	b.says(b.must("env", run("REPOKIT_VERSION=1.0.0")...), "repokit 1.0.0 in "+bin)
	b.says(b.must("env", run("REPOKIT_VERSION=v1.0.0")...), "repokit 1.0.0 in "+bin)
	b.fails([]string{"is there a version 0.9.9?"}, "env", run("REPOKIT_VERSION=0.9.9")...)
	for _, sums := range []string{"0  " + asset, strings.Repeat("0", 64) + "  " + asset, strings.Repeat("0", 64) + "  other", "  " + asset} {
		srv.sums = sums + "\n"
		b.fails([]string{"does not match its checksum"}, "env", run()...)
		b.fails([]string{"does not match its checksum"}, "env", run("PATH=/sbin:/usr/bin:/bin")...)
	}
	b.says(b.must(filepath.Join(bin, "repokit"), "version"), "1.0.0")
	if left, err := os.ReadDir(bin); err != nil || len(left) != 1 {
		t.Errorf("it left %v (%v)", left, err)
	}
}
