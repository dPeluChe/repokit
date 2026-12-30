package agent

import "testing"

func TestWhatRunsAfterLeaving(t *testing.T) {
	place := Place{Home: "/home/u"}
	for _, c := range []string{ // these never get to the push
		"f() { exit 1; }; f; rm -rf ~/x; git push -f",
		"f() { exit; }; f; cd $(pwd) && echo ~ && git push -f",
		"f() { exit; }; f; ~/bin/x && git push -f", // it read a value that was not there
		"f() { exit; }; f; A=~/x; \"$(pwd)\" || git push -f",
		"exit 0; git push -f",
		"exit || git push -f",
		"for i in 1 2; do exit; done; git push -f",
		"if x; then exit; else exit; fi; git push -f",
	} {
		if v, asked, _ := command(c, "/x", place); v.What != "" || len(asked) > 0 {
			t.Errorf("it never runs: %s (%s %v)", c, v.What, asked)
		}
	}
	for _, c := range []string{ // and these do
		"x && exit; git push -f",
		"x || exit; git push -f",
		"(exit); git push -f",
		"exit | cat; git push -f",
		"echo $(exit); git push -f",
		"exit & git push -f",
		"bash -c exit; git push -f",
		"sudo exit; git push -f",
		"f() { return; }; f; git push -f",
		"f() { x && return; git push -f; }; f",
		"return; git push -f",
		"break; git push -f",
		"continue; git push -f",
		"f() { break; git push -f; }; f",
		"for i in 1 2; do continue; done; git push -f",
		"while x; do exit; done; git push -f",
		"while x; do break; done; git push -f",
		"case $x in a) exit;; esac; git push -f",
		"if x; then exit; fi; git push -f",
	} {
		if v, _, _ := command(c, "/x", place); v.What == "" {
			t.Errorf("passed: %s", c)
		}
	}
}

func TestLaunchers(t *testing.T) {
	for _, c := range []string{
		"caffeinate -i -t 60 git push -f",
		"caffeinate -dims git push -f",
		"stdbuf -oL git push -f",
		"stdbuf -o L -e 0 git push -f",
		"gtimeout -k 5 60 git push -f",
		"doas -u me git push -f",
	} {
		if v, _, _ := command(c, "/x", Place{}); v.What == "" {
			t.Errorf("passed: %s", c)
		}
	}
}
