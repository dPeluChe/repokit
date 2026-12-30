package agent

import "testing"

// Reading what follows an `exit` stops a push that would never run, and that is on purpose: each of the
// others does run, in bash or in zsh, and looks as if it did not.
func TestWhatRunsAfterLeaving(t *testing.T) {
	for _, c := range []string{
		"f() { exit 1; }; f; rm -rf ~/x; git push -f", // it read a value that was not there
		"f() { exit; }; f; cd $(pwd) && echo ~ && git push -f",
		"f() { exit; }; f; ~/bin/x && git push -f",
		"f() { exit; }; f; A=~/x; \"$(pwd)\" || git push -f",
		"for i in 1 2; do exit; done; cd ~ && git push -f",
		"if x; then exit; else exit; fi; A=~; git push -f",

		"exit $(git push -f)",
		"die() { echo \"$1\"; exit 1; }; die \"it said: $(git push -f 2>&1)\"",
		"while read l; do echo $l; done < <(git log; exit); git push -f",
		"for i in 1 2; do bash -c 'break; git push -f'; done",
		"deploy() { exit 1; }; ./deploy; git push -f",
		"check() { exit 1; }; timeout 5 check; git push -f",
		"if x; then RUN=exit; else RUN=echo; fi; $RUN; git push -f",
		"if x; then stop() { exit; }; fi; stop; git push -f",
		"cd build && exit; git push -f",
		"for f in *.lock; do exit 1; done; git push -f",
		"exit() { :; }; exit; git push -f",
		"x && exit; git push -f",
		"(exit); git push -f",
		"echo $(exit); git push -f",
		"sudo exit; git push -f",
		"f() { return; }; f; git push -f",
		"return; git push -f",
		"break; git push -f",
		"for i in 1 2; do continue; done; git push -f",
		"if x; then exit; fi; git push -f",
	} {
		if v, _, _ := command(c, "/x", Place{Home: "/home/u"}); v.What == "" {
			t.Errorf("passed: %s", c)
		}
	}
}

func TestLaunchers(t *testing.T) {
	for _, c := range []string{
		"caffeinate -i -t 60 git push -f",
		"caffeinate -it 60 git push -f",
		"caffeinate -dims git push -f",
		"stdbuf -oL git push -f",
		"stdbuf -o L -e 0 git push -f",
		"stdbuf --output L git push -f",
		"gtimeout -k 5 60 git push -f",
		"doas -u me git push -f",
		"sudo -nu me git push -f",
		"xargs -0I{} git push -f",
		"env -u A git push -f",
		"env - git push -f",
	} {
		if v, _, _ := command(c, "/x", Place{}); v.What == "" {
			t.Errorf("passed: %s", c)
		}
	}
}
