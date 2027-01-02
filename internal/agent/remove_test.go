package agent

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestRemove(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{
		"home/ws/.git", "home/ws/app/.git", "home/ws/app/dist", "home/ws/app/a b", "home/ws/lib/src", "home/ws/many/x/.git",
		"home/ws/deep/a/b/.git", "home/ws/app/.build/checkouts/x/.git", "home/ws/app/x/deep", "home/other/x/deep", "home/other/p2", "home/other/.git", "home/other/sub", "home/ws/app/.git/hooks", "home/other/src", "home/.cache/tool", "home/Library/Caches/x", "home/docs", "tmp/x/.git", "opt/y",
	} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(root, "home/other"), filepath.Join(root, "home/ws/link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "home/other/sub"), filepath.Join(root, "home/ws/app/sub")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "tmp"), filepath.Join(root, "t")); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(root, "home")
	p := Place{Home: home, Work: []string{home + "/ws", home + "/ws/app"}, Temp: []string{root + "/t"}}
	for cmd, want := range map[string]string{
		"rm -rf dist":                           "",
		"rm -rf ./dist 'a b' node_modules":      "",
		"rm -rf ../lib":                         "",
		"rm -rf ../link":                        "",
		"rm -rf dist/*":                         "",
		"rm -f ~/docs":                          "",
		"rm -rf ROOT/tmp/x":                     "",
		"rm -rf ROOT/t/x":                       "",
		"rm -rf ~/.cache/tool":                  "",
		"rm -rf ~/Library/Caches/x":             "",
		"rm -rf ~/gone":                         "",
		"rm -rf \"$X\"":                         "",
		"rm -rf $(mktemp -d)":                   "",
		"cd ROOT/tmp/x && rm -rf .git ./*":      "",
		"cd $X && rm -rf src":                   "",
		"D=ROOT/tmp/x; rm -rf \"$D\"":           "",
		"echo rm -rf ~":                         "",
		"ssh host 'rm -rf /opt'":                "",
		"docker exec c rm -rf ROOT/opt/y":       "",
		"(cd ~/other) ; rm -rf dist":            "",
		"for d in dist lib; do rm -rf $d; done": "",

		"rm -rf .":                                "whole repo",
		"rm -rf ./*":                              "whole repo",
		"rm -rf * .[!.]*":                         "whole repo",
		"rm -rf .git":                             "history",
		"rm -r --force ../app":                    "whole repo",
		"rm -Rf ../app/":                          "whole repo",
		"rm -rf ..":                               "whole repo",
		"rm -rf ../many":                          "whole repos inside",
		"rm -rf ../a*":                            "whole repo",
		"rm -rf ~":                                "home folder",
		"rm -rf ~/":                               "home folder",
		"rm -rf $HOME/*":                          "home folder",
		"rm -rf \"${HOME}\"":                      "home folder",
		"rm -rf /":                                "home folder",
		"rm -rf ROOT/tmp":                         "temporary files",
		"rm -rf ROOT/t/*":                         "temporary files",
		"rm -rf ~/docs":                           "outside",
		"rm -rf ~/other/src":                      "outside",
		"D=~/other; export D; rm -rf \"$D\"/src":  "outside",
		"D=~/other; bash -c \"rm -rf $D/src\"":    "outside",
		"bash -c 'cd ROOT/tmp/x'; rm -rf .git":    "history",
		"F=-rf; rm $F ~":                          "home folder",
		"D='ROOT/opt/y dist'; rm -rf $D":          "outside",
		"rm -rf {dist,ROOT/opt/y}":                "outside",
		"rm -rf ~other":                           "",
		"cd ~/other || cd ROOT/tmp/x; rm -rf src": "outside",
		"cd ~/other; f() { cd ROOT/tmp/x; }; rm -rf src":                                   "outside",
		"cd ~/other; f() { cd ROOT/tmp/x; }; f; rm -rf .git":                               "",
		"cd ~/other; if x; then cd ROOT/tmp/x; fi; rm -rf src":                             "outside",
		"cd ~/other | cd ROOT/tmp/x; rm -rf .git":                                          "history",
		"D=$PWD; cd ROOT/tmp/x; rm -rf $D/.git":                                            "history",
		"cd ROOT/tmp/x || exit 1; rm -rf .git":                                             "",
		"if ! cd ROOT/tmp/x; then exit 1; fi; rm -rf .git":                                 "",
		"mkdir -p x && cd ROOT/tmp/x && rm -rf .git":                                       "",
		"X=dist; if y; then X=~/docs; fi; rm -rf $X":                                       "outside",
		"del() { rm -rf \"$@\"; }; del dist ~/docs":                                        "outside",
		"del() { rm -rf \"$1\"; }; del dist ~/docs":                                        "",
		"f() { if x; then cd ~/other; return; fi; cd ROOT/tmp/x; }; f; rm -rf src":         "outside",
		"for x in a; do cd ~/other; if y; then break; fi; cd ROOT/tmp/x; done; rm -rf src": "outside",
		"while x; do cd ~/other; y && continue; cd ROOT/tmp/x; done; rm -rf src":           "outside",
		"for d in ../../other x; do cd \"$d\"; done; rm -rf deep":                          "outside",
		"go() { for d in \"$@\"; do cd \"$d\"; done; }; go ../../other x; rm -rf deep":     "outside",
		"in() { true; }; out() { in; rm -rf \"$1\"; }; out ~/docs":                         "outside",
		"f() { rm -rf \"$@\"; }; (f() { true; }); f ~/docs":                                "outside",
		"D=~/docs; f() { local D=dist; }; f; rm -rf \"$D\"":                                "outside",
		"D=dist; f() { D=~/docs; }; f; rm -rf \"$D\"":                                      "outside",
		"f() { shift; rm -rf \"$1\"; }; f dist ~/docs":                                     "outside",
		"die() { echo no; exit 1; }; cd ROOT/tmp/x || die; rm -rf .git":                    "",
		"while read -r d; do cd \"$d\" && rm -rf dist; cd ..; done; rm -rf dist":           "",
		"for d in x dist; do cd $d; rm -rf src; cd ..; done; rm -rf dist":                  "",
		"rm -rf \"${D:-ROOT/opt/y}\"":                                                      "outside",
		"D=dist; rm -rf \"${D:-ROOT/opt/y}\"":                                              "",
		"D=; rm -rf \"${D:=ROOT/opt/y}\"":                                                  "outside",
		"D=; rm -rf \"${D:+ROOT/opt/y}\"":                                                  "",
		"D=; rm -rf \"${D-ROOT/opt/y}\"":                                                   "",
		"D=; rm -rf \"${D=ROOT/opt/y}\"; rm -rf \"$D\"":                                    "",
		"D=; rm -rf \"${D+ROOT/opt/y}\"":                                                   "outside",
		"D=x; rm -rf \"${D:+ROOT/opt/y}\"":                                                 "outside",
		"rm -rf \"${D-ROOT/opt/y}\"":                                                       "outside",
		"D=~/other/src/; rm -rf \"${D%/}\"":                                                "outside",
		"D=~/other/src/a.txt; rm -rf \"${D%/*}\"":                                          "outside",
		"D=~/other/dist; rm -rf \"${D##*/}\"":                                              "",
		"D=dist; D=~/docs bash -c 'rm -rf \"$D\"'":                                         "outside",
		"D=dist; env D=ROOT/opt/y bash -c 'rm -rf \"$D\"'":                                 "outside",
		"D=dist; f() { rm -rf \"$D\"; }; D=~/docs f":                                       "outside",
		"D=dist; D=~/docs true; rm -rf \"$D\"":                                             "",
		"D=dist; D=~/docs eval 'rm -rf \"$D\"'":                                            "outside",
		"f() { bash -c 'rm -rf \"$1\"' _ ~/docs; }; f dist":                                "outside",
		"f() { set -- ~/docs; rm -rf \"$1\"; }; f dist":                                    "outside",
		"set -e; rm -rf dist":                                                              "",
		"f() { shift 2; rm -rf \"$1\"; }; f dist dist ~/docs":                              "outside",
		"cd ~/other; cd ROOT/tmp/x; cd -; rm -rf src":                                      "outside",
		"cd ROOT/tmp/x; cd - >/dev/null; rm -rf dist":                                      "",
		"pushd ~/other; pushd ROOT/tmp/x; popd; rm -rf src":                                "outside",
		"pushd ROOT/tmp/x; popd; rm -rf .git":                                              "history",
		"rm -rf ~/other/p{1..3}":                                                           "outside",
		"X=~; rm -rf \"$X\"/'other'/{x,nope}":                                              "outside",
		"D='  ROOT/opt/y  '; rm -rf $D":                                                    "outside",
		"rm -rf sub/../src":                                                                "outside",
		"rm -rf .git/hooks":                                                                "history",
		"rm -rf .build":                                                                    "",
		"rm -rf ../deep":                                                                   "whole repos inside",
		"go() { ls; } && cd ~/other && rm -rf src":                                         "outside",
		"rm -rf ../link/":                                                                  "whole repo",
		"rm -rf ../link/*":                                                                 "whole repo",
		"rm -rf ../link/src":                                                               "outside",
		"sudo rm -rf ROOT/opt/y":                                                           "outside",
		"cd ~/other && rm -rf src":                                                         "outside",
		"D=~/other; rm -rf \"$D\"/src":                                                     "outside",
		"export D=~/other; rm -rf ${D:?}/src":                                              "outside",
		"for d in src docs; do rm -rf ~/other/$d; done":                                    "outside",
		"bash -c 'cd ~/other; rm -rf src'":                                                 "outside",
		"V=ROOT/opt/y\nrm -rf $V\n)":                                                       "outside",
		"f() { rm -rf $1; }; f ROOT/opt/y\n)":                                              "outside",
		"{ V=ROOT/opt/y; rm -rf $V; }\n)":                                                  "outside",
		"V=ROOT/opt/y; print ${(f)x}; rm -rf $V":                                           "outside",
		"print ${(f)x}; V=ROOT/opt/y; rm -rf \"$V\"":                                       "outside",
		"print ${(f)x}; rm -rf ~/docs":                                                     "outside",
		"print ${(f)x}; rm -rf $V":                                                         "",
		"rm -rf ${(f)V}":                                                                   "too much to read",
		"); rm -rf $V":                                                                     "too much to read",
		"find ROOT/opt/y -exec sh -c 'eval \"rm -rf $1\"' _ {} \\;":                        "outside",
		"find ROOT/opt/y -exec sh -c 'eval \"ls $1\"' _ {} \\;":                            "",
		"D=dist; print ${(f)x}; rm -rf $D":                                                 "",
		"print ${(f)x}; echo $V":                                                           "",
		"D=$(mktemp -d); print ${(f)x}; rm -rf $D":                                         "",
		"rm -rf dist(N)":                                                                   "",
		"rm -rf ~/docs$(true)":                                                             "outside",
		"rm -rf ~/docs\"$(:)\"/x":                                                          "outside",
		"rm -rf ~/docs/$(date)":                                                            "outside",
		"rm -rf ~/gone/$(date)":                                                            "",
		"rm -rf ~/d*/$X":                                                                   "outside",
		"rm -rf ~/.cache/$X":                                                               "",
		"rm -rf ROOT/tmp/$X ROOT/tmp/x/$X":                                                 "",
		"rm -rf dist/$X ./$X out-$(date)":                                                  "",
		"rm -rf ../app$(true)":                                                             "whole repo",
		"rm -rf .git/$X":                                                                   "history",
		"rm -rf ROOT/opt/y{,,,,}{,,,,}{,,,,}{,,,,}{,,,,}":                                  "outside",
		"rm -rf dist/{1..1000}":                                                            "",
		"rm -rf {dist,ROOT/opt/y}{,,,,}{,,,,}{,,,,}{,,,,}":                                 "too much to read",
		"rm -rf $'\\x2f'$'\\56\\56/../../../../../../../../../../../'":                     "home folder",
		"ln -s ~/docs lnk && rm -rf lnk/x":                                                 "",
		"ln -s ~/other lnk && rm -rf ./lnk/src":                                            "outside",
		"ln -sfn ~/other lnk; rm -rf lnk/":                                                 "whole repo",
		"ln -s ~/other; rm -rf other/src":                                                  "outside",
		"ln -s ~/other dist; rm -rf dist/other/src":                                        "outside",
		"ln -s ~/other lnk; cd lnk && rm -rf src":                                          "outside",
		"ln -s ~/other lnk; rm -rf lnk":                                                    "",
		"ln -s dist lnk; rm -rf lnk/*":                                                     "",
		"ln -s ~/other a; ln -s a b; rm -rf b/src":                                         "outside",
		"ln -s a b; ln -s b a; rm -rf b/src":                                               "",
		"mkdir new && ln -s ~/other new && rm -rf new/other/src":                           "outside",
		"if x; then T=dist; else T=~/other; fi; ln -s $T lnk; rm -rf lnk/src":              "outside",
		"print ${(f)x}; V=ROOT/opt/y; echo V=dist; rm -rf $V":                              "outside",
		"print ${(f)x}\necho \"<<EOF\"\nrm -rf ROOT/opt/y":                                 "outside",
		"print ${(f)x}\necho '<<EOF'\nrm -rf ROOT/opt/y\nEOF":                              "outside",
		"print ${(f)x}\ncat <<<EOF\nrm -rf ROOT/opt/y\nEOF":                                "outside",
		"print ${(f)x}\ncat <<'EOF'\nrm -rf ROOT/opt/y\nEOF":                               "",
		"find -f ROOT/opt/y -- -delete":                                                    "outside",
		"find -f dist -- -delete":                                                          "",
		"find ROOT/opt/y -exec bash -c 'rm -rf \"$1\"' _ {} \\;":                           "outside",
		"find ROOT/opt/y -exec sh -c 'echo rm \"$1\"' _ {} \\;":                            "",
		"find ROOT/opt/y -delete":                                                          "outside",
		"find ~/docs -type f -exec rm -rf {} +":                                            "outside",
		"find ~/docs -name '*.tmp' -delete":                                                "outside",
		"find . -delete":                                                                   "whole repo",
		"find . -name '*.pyc' -delete":                                                     "",
		"find . -iname x -exec rm {} \\;":                                                  "",
		"find dist ROOT/tmp/x -delete":                                                     "",
		"find ~/docs -name x":                                                              "",
		"find ~/docs -exec cat {} +":                                                       "",
		"setsid rm -rf ROOT/opt/y":                                                         "outside",
		"busybox rm -rf ROOT/opt/y":                                                        "outside",
		"flock /tmp/l rm -rf ROOT/opt/y":                                                   "outside",
		"print ${(f)x}; rm -rf ROOT/opt/y":                                                 "outside",
	} {
		blocked, asked, _ := command(strings.ReplaceAll(cmd, "ROOT", root), home+"/ws/app", p)
		if blocked.What != "" || len(asked) > 0 != (want != "") || want != "" && !strings.Contains(asked[0].What, want) {
			t.Errorf("%s: want %q, said %v", cmd, want, asked)
		}
	}
	if v, _, _ := command("rm -rf ~; git push -f", home, p); !strings.Contains(v.What, "push") {
		t.Errorf("a yes to the delete would let the push through: %+v", v)
	}
	p.Work = []string{home}
	if _, asked, _ := command("rm -rf docs", home, p); len(asked) == 0 || !strings.Contains(asked[0].What, "outside") {
		t.Errorf("a session that starts at home does not own it: %v", asked)
	}
}

// The folder where a call happens to run is not the work of the session.
func TestPlaceOf(t *testing.T) {
	home := folder(t.TempDir())
	for _, d := range []string{"ws/app", "docs", "repo/sub"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := exec.Command("git", "init", "-q", filepath.Join(home, "repo")).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, c := range []struct {
		project, dir string
		want         []string
	}{
		{home + "/ws", home + "/docs", []string{home + "/ws"}},
		{home + "/ws", home + "/ws/app", []string{home + "/ws", home + "/ws/app"}},
		{"", home + "/docs", []string{home + "/docs"}},
		{home + "/ws", home + "/repo/sub", []string{home + "/ws", home + "/repo/sub", home + "/repo"}},
	} {
		t.Setenv(claudeProject, c.project)
		call := Call{Dir: c.dir, Tool: "Bash", in: input{Command: "rm -rf x"}}
		if got := PlaceOf(call).Work; !slices.Equal(got, c.want) {
			t.Errorf("%s from %s: %v", c.dir, c.project, got)
		}
	}
}
