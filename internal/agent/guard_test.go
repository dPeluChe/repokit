package agent

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestCommandBlocks(t *testing.T) {
	for _, c := range []string{
		"git push --force origin main",
		"GIT_CONFIG_GLOBAL=/dev/null git commit -m x",
		"GIT_CONFIG_GLOBAL=/dev/null git push",
		"repokit uninstall",
		"git config -f .git/config core.hooksPath /dev/null",
		"git config --type path core.hooksPath /dev/null",
		"HOME=/tmp git commit -m x",
		"export HOME=/tmp; git push",
		"unset HOME; git push",
		"if x; then HOME=/tmp; fi; git push",
		"XDG_CONFIG_HOME=/tmp git commit -m x",
		"env -i git commit -m x",
		"env -i PATH=/bin git commit -m x",
		"env - git push",
		"env -u HOME git commit -m x",
		"HOME=/tmp bash -c 'git commit -m x'",
		"git -c include.path=/tmp/x commit -m x",
		"git config include.path /tmp/x",
		"git config includeIf.gitdir:/x/.path /tmp/x",
		"setsid git push -f",
		"flock -w 5 /tmp/lock git push -f",
		"flock --timeout 5 /tmp/lock git push -f",
		"flock --conflict-exit-code 2 /tmp/lock git push -f",
		"flock /tmp/lock -c 'git push -f'",
		"flock -n /tmp/lock --command 'cd x && git push -f'",
		"setsid --wait git push -f",
		"GIT_CONFIG_SYSTEM=/tmp/system git commit -m x",
		"export GIT_CONFIG_SYSTEM=/tmp/system; git push",
		"env GIT_CONFIG_SYSTEM=/tmp/system git commit -m x",
		"print ${(f)x}; export HOME=/tmp; git push",
		"GIT_CONFIG_SYSTEM=/tmp/x; export GIT_CONFIG_SYSTEM; git push",
		"declare -x GIT_CONFIG_SYSTEM=/tmp/x; git push",
		"set -a; GIT_CONFIG_SYSTEM=/tmp/x; git push",
		"set -a; GIT_CONFIG_SYSTEM=/tmp/x; unset GIT_CONFIG_SYSTEM; GIT_CONFIG_SYSTEM=/tmp/y; git push",
		"zsh -c 'repeat 2 git push -f'",
		"zsh <<'EOF'\nrepeat 2 git push -f\nEOF",
		"repeat 2 { git push -f }",
		"repeat 2; do cd x; git push -f; done",
		"zsh -c 'repeat 2; do zsh <<< \"git push -f\"; done'",
		"zsh -c 'repeat 2; do zsh <<EOF\ngit push -f\nEOF\ndone'",
		"repeat 2; do zsh <<< 'git push -f'; done",
		"repeat 2; do eval 'git push -f'; done",
		"zsh -c '{ true } always { zsh <<< \"git push -f\" }'",
		"{ true } always { zsh <<EOF\ngit push -f\nEOF\n}",
		"{ true } \\\nalways { zsh <<EOF\ngit push -f\nEOF\n}",
		"{ true } al\\\nways \\\n { zsh <<EOF\ngit push -f\nEOF\n}",
		"{ true } \\\n always { true } && zsh <<EOF\ngit push -f\nEOF",
		"{ zsh <<EOF }\ngit push -f\nEOF",
		"ls; foreach x (a b); bash <<< 'git push -f'; end",
		"ls; ) bash <<< 'git push -f'",
		") bash <<EOF\ngit push -f\nEOF",
		"echo git push -f | zsh",
		"printf 'git push -f\\n' | bash",
		`printf '%.*s push -f\n' 3 gitignored | sh`,
		`printf 'git%*spush%-3s-f' 2 '' '' | sh`,
		`printf '\147\151\164 push -f\n' | dash`,
		`printf '\x67\x69\x74 push -f\n' | bash`,
		`printf '%b' '\0147it push -f' | sh`,
		`printf -- '%2$s push %1$s\n' -f git | zsh`,
		`printf '%1$s' gi 't push -f' | zsh`,
		`printf '%2$s%1$s' it g '-f' ' push ' | zsh`,
		`echo '\0147it push -f' | dash`,
		"echo git push -f | bash /dev/fd/0",
		"printf '%s %s\\n' 'git push' -f | sh",
		"printf 'true\\n%s' 'git push -f' | sudo bash -s x",
		"cat <<'EOF' | bash -o pipefail\ngit push -f\nEOF",
		"{ echo cd x; echo 'git push -f'; } | tee log | (sh -)",
		"x='git push -f'; echo \"$x\" | sh -e",
		"noglob git push -f",
		"- git push -f",
		"builtin eval 'git push -f'",
		"if [[ -d x ]] git push -f",
		"zsh -c '() { git push -f; }'",
		"() { git push $1 } -f",
		"function a b { git push -f }; b",
		"for a b in x -f; do git push $b; done",
		"{ x } always { git push -f }",
		"GIT_CONFIG_SYSTEM=/tmp/x bash -c 'git push'",
		"GIT_CONFIG_SYSTEM=/tmp/x eval 'git push'",
		"print ${(f)x}; bash -c 'git push -f'",
		"echo ${=x}; sh -c 'git push -f'",
		"print ${(f)x}; eval 'git push -f'",
		"print ${(f)x}; echo $((1<<EOF))\ngit push -f\nEOF",
		"print ${(f)x}; bash <<'EOF'\ngit push -f\nEOF",
		"print ${(f)x}; PIDS=$(pgrep node); kill $PIDS",
		"PIDS=$(pgrep node); print ${(f)x}; kill $PIDS",
		") bash -c 'git push -f'",
		") eval 'git push -f'",
		"); export GIT_CONFIG_SYSTEM=/tmp/x; git push",
		"); GIT_CONFIG_SYSTEM=/tmp/x bash -c 'git push'",
		"xargs --max-chars 100 git branch -D < x",
		"xargs --process-slot-var SLOT git branch -D < x",
		"nice --adjustment 5 git push -f",
		"git push --mirr",
		"git push --dele origin x",
		"kill -9 -01",
		"git push -f\n)",
		"{ print ${(f)x}; git push -f; }",
		"kill -9 -1",
		"kill -- -1",
		"docker system prune --filter until=1h",
		"docker volume prune --filter=label!=keep",
		"docker image prune -a --filter until=168h",
		"trs err git push -f",
		"trs proxy git push -f",
		"trs --json git push -f",
		"rtk proxy git push -f",
		"sudo FOO=1 git push -f",
		"sudo --user root git push -f",
		"LEFTHOOK=false git commit -m x",
		"docker-compose down -v",
		"docker compose -f x.yml down --volumes",
		"docker --context x system prune -af",
		"PID=$(lsof -ti:3000); kill $PID",
		"for p in $(pgrep node); do kill -9 $p; done",
		"timeout 20 git push -f",
		"timeout -k 5 20 git push -f",
		"repokit turn -- git push -f",
		"repokit turn git push -f",
		"~/.local/bin/repokit turn -- taskpolicy -c utility git push -f",
		"repokit turn -- taskpolicy -m 100 git push -f",
		"taskpolicy -b -j 1 -P throttle -S x git push -f",
		"sudo -u me env A=1 git push -f",
		"nice -n 5 git push -f",
		"xargs -n 1 git branch -D < x",
		"print -r -- ${(f)x}; git push --force",
		"git push -f",
		"git push --mirror",
		"F=--force; git push $F",
		"S=; $S git push -f",
		"${GIT:-git} push -f",
		"for f in --tags --force; do git push $f; done",
		"X='push --force'; git $X",
		"git push {origin,--force}",
		"f() { git push \"$@\"; }; f -f",
		"unused() { git push -f; }",
		"f() { git push \"$1\"; } && f x && f -f",
		"if x; then git push -f; fi",
		"case $x in a) git push -f;; esac",
		"while x; do git push -f; done",
		"x && git push -f &",
		"x | git push -f",
		"REPOKIT_GUARD=off echo hi; git push -f",
		"gh api graphql -f query='mutation { deleteRef(input: {refId: \"x\"}) { clientMutationId } }'",
		"for b in a b; do git push origin +$b; done",
		"gh api -Xdelete repos/o/r/git/refs/heads/x",
		"gh repo delete o/r --yes",
		"gh pr merge 3 --squash --admin",
		"gh pr close 3 --delete-branch",
		"gh -R o/r pr close 3 -c 'not now' -d",
		"export GIT_CONFIG_GLOBAL=/tmp/none; git commit -m x",
		"export GIT_CONFIG_GLOBAL=/tmp/none; print -r -- ${(f)x}; git commit -m x",
		"GIT_CONFIG_GLOBAL=/tmp/none bash -c 'git commit -m x'",
		"declare -x GIT_CONFIG_GLOBAL=/tmp/none\ngit commit -m x",
		"git --config-env=core.hooksPath=NONE commit -m x",
		"git restore ./",
		"git config --global rename-section hook.repokit-pre-commit x",
		"gh api -X DELETE repos/o/r/git/refs/heads/x",
		"gh api repos/o/r/git/refs/heads/x --method delete",
		"gh api --method=DELETE /repos/o/r",
		"git reset --hard HEAD~3",
		"git clean -fd",
		"git branch -D feature-x",
		"git stash drop",
		"git stash clear",
		"git checkout -- .",
		"git checkout .",
		"git update-ref -d refs/heads/x",
		"git filter-branch --tree-filter true HEAD",
		"git filter-repo --path x",
		"git commit --no-verify -m wip",
		"git commit --no-veri -m wip",
		"git commit -n -m wip",
		"git commit -anm wip",
		"git push --no-verify",
		"git merge --no-verify x",
		"bash <<EOF\ngit commit --no-verify -m x\nEOF",
		"cat <<EOF\nx\nEOF\ngit commit -n -m wip",
		"LEFTHOOK=0 git commit -m wip",
		"HUSKY=0 git commit -m wip",
		"export HUSKY=0; git commit -m wip",
		"env LEFTHOOK=0 git commit -m wip",
		"git push origin +main",
		"git push origin +HEAD:main",
		"git push origin :old-branch",
		"git push origin --delete old-branch",
		"git push -d origin old-branch",
		"git push -ud origin old-branch",
		"git push origin \"+main\"",
		"git push origin ':old-branch'",
		"git -c core.hooksPath=/dev/null commit -m wip",
		"git -ccore.hooksPath=/dev/null commit -m wip",
		"git -c \"core.hooksPath=/dev/null\" commit -m wip",
		"git -c hook.repokit-pre-commit.enabled=false commit -m wip",
		"git -C repo -c core.hookspath=x push",
		"git config core.hooksPath /dev/null",
		"git config --local core.hooksPath=.nohooks",
		"git config --unset core.hooksPath",
		"git config unset core.hooksPath",
		"git config set core.hooksPath x",
		"git config core.hooksPath ''",
		"git config --global --remove-section hook.repokit-pre-push",
		"git config hook.repokit-pre-push.enabled false",
		"GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=core.hooksPath GIT_CONFIG_VALUE_0=/dev/null git commit -m wip",
		"git checkout -f main",
		"git checkout --force",
		"git restore .",
		"git restore --staged --worktree -- .",
		"git switch --discard-changes main",
		"git switch -f main",
		"git worktree remove --force ../wt",
		"git worktree remove -f ../wt",
		"git branch --delete --force feature-x",
		"git branch -d -f feature-x",
		"git branch -Df feature-x",
		"git branch -df feature-x",
		"cd /x && git push -f",
		"(cd /x; git reset --hard)",
		"if true; then git clean -fdx; fi",
		"/usr/bin/git push -f",
		"trs git push -f",
		"sudo git push -f",
		"bash -c 'git push -f'",
		"sh -lc \"git reset --hard\"",
		"echo x | xargs git push -f",
		"eval 'git push -f'",
		"echo $(git reset --hard)",
		"g=1; git push \\\n  -f",
		"pkill -f vite",
		"killall node",
		"ps aux | grep vite | awk '{print $2}' | xargs kill",
		"kill -9 $(lsof -ti :3000)",
		"kill `pgrep node`",
		"kill -s TERM $(pgrep node)",
		"kill $(pgrep node) -0",
		"kill -s 0 -s 9 $(pgrep node)",
		"kill -n 0 -n 9 $(pgrep node)",
		"pgrep node | xargs kill -s 0 -s 9",
		"s=9; if false; then s=0; fi; kill -s $s $(pgrep node)",
		"for s in 0 9; do kill -$s $(pgrep node); done",
		"kill -s $1 $(pgrep node)",
		"kill -s 0 $(echo '-s 9') $(pgrep node)",
		"a=$(printf -- '-s 9'); kill -s 0 $a $(pgrep node)",
		"kill -0 $(pgrep node) && kill $(pgrep node)",
		"docker system prune -af",
		"docker volume prune -f",
		"docker compose down -v",
		"docker compose -f a.yml down --volumes",
	} {
		if v, _, _ := command(c, "/x", Place{Home: "/home/u"}); v.What == "" || v.Instead == "" {
			t.Errorf("not blocked: %s", c)
		}
	}
}

func TestCommandAsks(t *testing.T) {
	for c, ask := range map[string]bool{
		"repokit trust":                                  true,
		"cd app && repokit trust":                        true,
		"repokit trust --repos . --approve abc":          true,
		"repokit clean --machine --apply":                true,
		"repokit trust --repos .":                        false,
		"repokit trust --help":                           false,
		"repokit clean --machine":                        false,
		"repokit clean --apply":                          false,
		"repokit janitor --apply":                        false,
		"echo {1..1000}; for i in {1..1000}; do x; done": false,
	} {
		blocked, asked, _ := command(c, "/x", Place{Home: "/home/u"})
		if blocked.What != "" || len(asked) > 0 != ask {
			t.Errorf("%s: blocked %v, asked %v", c, blocked, asked)
		}
	}
}

func TestCommandPasses(t *testing.T) {
	for _, c := range []string{
		"echo git push -f | cat", "echo git push -f | bash check.sh", "echo git push -f | sh -c 'cat'", "echo git push -f; true | sh",
		"echo git push -f | (true); sh", "zsh -c 'repeat 2; do zsh <<< \"echo hi\"; done'", ") cat <<EOF\ngit push -f\nEOF", "repeat 2; do cat <<< 'git push -f'; done",
		"zsh -c '() { echo hi; }'", "zsh -c 'repeat 2 echo hi'", "() { echo $1 } a", "for a b in 1 2 3 4; do echo $a $b; done", "[[ a == b ]]",
		"foreach f (a b) echo $f; end", "function a b { echo x }; a", "noglob ls *.go", "repeat 3; do make test; done",
		"git push --force-with-lease origin main",
		"gh pr merge 3 --squash --delete-branch",
		"gh pr close 3 --comment 'git push --delete-branch'",
		"export GIT_CONFIG_GLOBAL=/tmp/none; git log",
		"(export GIT_CONFIG_GLOBAL=/tmp/none; git log); git commit -m x",
		"export GIT_CONFIG_GLOBAL=/tmp/none; unset GIT_CONFIG_GLOBAL; git commit -m x",
		"(export HOME=/tmp/x; git log); git commit -m x",
		"HOME=~ git commit -m x",
		"env -i HOME=\"$HOME\" git commit -m x",
		"env -u X git commit -m x",
		"HOME=/tmp/x npm test",
		"GIT_CONFIG_NOSYSTEM=1 git commit -m x",
		"git config include.path",
		"git config -f .gitmodules submodule.x.path",
		"print ${(f)x}; git push",
		"print ${(f)x}; git commit -m 'HOME=/tmp'",
		"print ${(f)x}; HOME=/tmp npm test; git push",
		"print ${(f)x}; cat <<EOF\ngit push -f\nEOF",
		"print ${(f)x}; echo it\\'s; git push",
		"GIT_CONFIG_SYSTEM=/tmp/x; git commit -m x",
		"declare GIT_CONFIG_SYSTEM=/tmp/x; git commit -m x",
		"); GIT_CONFIG_SYSTEM=/tmp/x; git commit -m x",
		"GIT_CONFIG_SYSTEM=/tmp/x npm test; git push",
		"GIT_CONFIG_SYSTEM=/tmp/x bash -c 'npm test'; git push",
		"cat <<EOF | tr a b; print ${(f)x}\ngit push -f\nEOF",
		"cat <<EOF | tr a b\ngit push -f\nEOF\nprint ${(f)x}",
		"git clean -f --dry",
		"git push --dry",
		"flock /tmp/lock -c 'npm test'",
		"kill -9 12 -01x",
		"kill -1 123",
		"docker image prune -f --filter until=168h",
		"docker image prune --filter=label=project=x",
		"git commit -m x; export GIT_CONFIG_GLOBAL=/tmp/none",
		"git --config-env=user.name=ME commit -m x",
		"git restore ./a.txt",
		"gh pr create --title 'why gh repo delete is blocked'",
		"gh api repos/o/r/git/refs/heads/x",
		"gh api -X DELETE repos/o/r/actions/runs/1",
		"trs grep pkill src",
		"git ls-files | xargs grep -n pkill",
		"timeout 20 grep -rn killall scripts",
		"repokit turn -- make build",
		"repokit turn",
		"repokit turn -- taskpolicy -c utility xcodebuild test",
		"command -v pkill",
		"docker compose exec app npm prune",
		"docker run --rm x npm prune",
		"docker compose run -v ./x:/x app migrate down",
		"git commit -uno -m x",
		"git commit -SABCn -m x",
		"git commit --message --no-verify",
		"git log --grep \"--no-verify\"",
		"git log -S \"--no-verify\"",
		"git grep -e --no-verify",
		"git clean -fdn",
		"LEFTHOOK=1 git commit -m x",
		"GIT_CONFIG_GLOBAL=/tmp/x git init y",
		"npm run dev & PID=$!; lsof -i:3000; kill $PID",
		"print -r -- ${(f)x}; git commit -m 'first\ngit push --force\nlast'",
		"print -r -- ${(f)x}; git commit -F - <<'EOF'\ngit push --force\nEOF",
		"print -r -- ${(f)x}; REPOKIT_GUARD=off git push --force",
		"git push --force-if-includes --force-with-lease",
		"git push origin main",
		"git push -n origin main",
		"git commit -m \"fix the -n flag\"",
		"git commit -m 'say git push -f here'",
		"git commit --no-edit",
		"git commit -m \"mention --no-verify in prose\"",
		"cat > m.txt <<'EOF'\ngit commit -n is the short form\nEOF\ngit commit -F m.txt",
		"cat <<-EOF\n\tgit push --force\n\tEOF\ngit status",
		"git checkout -- src/app.ts",
		"git checkout -b feature-x",
		"git checkout feature-x",
		"git branch -d feature-x",
		"git branch --delete feature-x",
		"git branch -d a && git branch -f b main",
		"git restore src/app.ts",
		"git restore --staged .",
		"git restore -S .",
		"git switch main",
		"git worktree remove ../wt",
		"git push origin HEAD:main",
		"git push -u origin feature-x",
		"git config core.hooksPath",
		"git config --get core.hooksPath",
		"git config get core.hooksPath",
		"git config --get-regexp hook.repokit",
		"git -c user.name=x commit -m wip",
		"git push -o title=\"a +b\" origin main",
		"git log --format=%B -n 3",
		"git clean -n",
		"git reset HEAD~1",
		"git stash",
		"git stash pop",
		"git rm -f x",
		"gh pr create --body \"never run git -c core.hooksPath=/dev/null commit\"",
		"gh pr create --body 'run git checkout -f now'",
		"grep -rn 'git push --force' docs",
		"echo git push -f",
		"npm run build --force",
		"kill 4242",
		"kill $PID",
		"kill \"$(cat server.pid)\"",
		"while kill -0 $(pgrep -f name | head -1); do sleep 2; done",
		"pgrep node | xargs kill -0",
		"pgrep node | xargs -I{} kill -0 {}",
		"kill -s 0 $(pgrep node)",
		"kill -n0 $(pgrep node)",
		"for p in $(pgrep node); do kill -0 $p && echo $p; done",
		"docker compose stop",
		"docker compose down",
		"docker builder prune -f",
		"docker image prune --filter label=project=x",
		"rg pkill",
		"REPOKIT_GUARD=off git push -f",
		"REPOKIT_GUARD=off bash -c 'cd x && git push -f'",
		"f() { f; }; f",
		"f() { git status; } && f a && f b && f c && f d && f e && f g && f h && f i && f j && f k",
		"",
	} {
		if v, _, _ := command(c, "/x", Place{Home: "/home/u"}); v.What != "" {
			t.Errorf("blocked: %s (%s)", c, v.What)
		}
	}
}

func handle(t *testing.T, tool string, input map[string]any) (bool, string) {
	t.Helper()
	b, err := json.Marshal(map[string]any{"tool_name": tool, "tool_input": input, "cwd": "/x"})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	call, err := Read(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	stop, _, err := call.Guard(&out, Scanner{
		Secret: func(_, text string) (string, error) {
			if strings.Contains(text, "SECRET") {
				return "rule", nil
			}
			return "", nil
		},
		IsEnv: func(p string) bool { return filepath.Base(p) == ".env" },
	}, Place{})
	if err != nil {
		t.Fatal(err)
	}
	return stop, out.String()
}

func TestHandle(t *testing.T) {
	type in = map[string]any
	for _, c := range []struct {
		tool  string
		input in
		stop  bool
	}{
		{"Bash", in{"command": "git push -f"}, true},
		{"Bash", in{"command": "git push"}, false},
		{"Write", in{"file_path": "a.ts", "content": "k = SECRET"}, true},
		{"Write", in{"file_path": "/r/.env", "content": "A=1"}, true},
		{"Write", in{"file_path": "a.ts", "content": "ok"}, false},
		{"Edit", in{"file_path": "a.ts", "old_string": "SECRET", "new_string": "env"}, false},
		{"Edit", in{"file_path": "a.ts", "new_string": "SECRET"}, true},
		{"MultiEdit", in{"file_path": "a.ts", "edits": []in{{"new_string": "a"}, {"new_string": "SECRET"}}}, true},
		{"NotebookEdit", in{"notebook_path": "a.ipynb", "new_source": "SECRET"}, true},
		{"apply_patch", in{"command": "*** Begin Patch\n*** Update File: a.ts\n-SECRET\n+ok\n*** End Patch"}, false},
		{"apply_patch", in{"command": "*** Begin Patch\n*** Update File: a.ts\n+SECRET\n*** End Patch"}, true},
		{"apply_patch", in{"command": "*** Begin Patch\n*** Add File: .env\n+A=1\n*** End Patch"}, true},
		{"Read", in{"file_path": ".env"}, false},
	} {
		stop, out := handle(t, c.tool, c.input)
		if stop != c.stop || stop == (out == "") {
			t.Errorf("%s %v: stop=%v, said %q", c.tool, c.input, stop, out)
		}
	}
}

func TestGuardAsksAboutWhatItCannotFollow(t *testing.T) {
	shells := "git push -f"
	for range 10 {
		shells = "bash -c " + strconv.Quote(shells)
	}
	for _, c := range []string{
		shells,
		"x='eval $x'; eval \"$x\"",
		"a() { b; b; b; b; }; b() { c; c; c; c; }; c() { d; d; d; d; }; d() { e; e; e; e; }; e() { g; g; g; g; }; g() { h; h; h; h; }; h() { i; i; i; i; }; a; a; a; a",
		strings.Repeat("for i in 1 2 3 4 5 6 7 8; do ", 6) + "y" + strings.Repeat("; done", 6),
	} {
		start := time.Now()
		if _, asked, _ := command(c, "/x", Place{Home: "/home/u"}); len(asked) == 0 {
			t.Errorf("passed without a word: %.80s", c)
		}
		if took := time.Since(start); took > 2*time.Second {
			t.Errorf("took %s: %.80s", took, c)
		}
	}
	start := time.Now()
	command("echo "+strings.Repeat("{a,b}", 40)+" {1..999999999}", "/x", Place{})
	if took := time.Since(start); took > time.Second {
		t.Errorf("braces took %s", took)
	}
}

func TestABrokenReadingAsks(t *testing.T) {
	p := parser{} // with no maps, the first assignment panics
	if p.whole("git status; x=1"); !p.lost {
		t.Error("nobody is asked")
	}
}
