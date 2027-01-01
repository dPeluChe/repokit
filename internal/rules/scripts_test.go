package rules

import (
	"fmt"
	"testing"
)

func TestStopsByName(t *testing.T) {
	const sh = "scripts/dev.sh"
	for _, c := range []struct {
		file, text string
		want       bool
	}{
		{sh, "pkill -f next", true},
		{sh, "ps aux | grep node | awk '{print $2}' | xargs kill", true},
		{sh, "kill $(ps aux | grep node | awk '{print $2}')", true},
		{sh, "lsof -ti:3000 2>&1 | xargs kill -9", true},
		{sh, "PID=$(lsof -ti:3000); kill $PID", true},
		{sh, "for p in $(lsof -ti:3000); do kill $p; done", true},
		{sh, "if pkill -f x; then", true},
		{sh, "  stop) killall node ;;", true},
		{sh, "sudo -n pkill -f x", true},
		{sh, "timeout 5 pkill -f x", true},
		{sh, "yarn kill-port 3000", true},
		{sh, "npx --yes kill-port 3000", true},
		{sh, "pkill -P $$; pkill -f x", true},
		{"Taskfile.yml", "      - pkill -f x", true},
		{"Taskfile.yml", "      - cmd: pkill -f x", true},
		{"makefile", "\t-@pkill -f x", true},
		{"GNUmakefile", "\tpkill -f x", true},
		{"package.json", `"stop": "npm run a && pkill -f x",`, true},

		{sh, "lsof -ti:3000 | while read p; do kill $p; done", true},
		{sh, "npx kill-port@2 3000", true},

		{sh, `[ "$(ps -o ppid= -p $PID)" = "$$" ] && kill $PID`, false},
		{sh, "X=$(ps -p $PID -o comm=); kill $PID", false},
		{sh, "docker compose ps -q | xargs docker kill", false},
		{sh, "pkill -P $$", false},
		{sh, "kill $(pgrep -P $$)", false},
		{sh, "pgrep -P $PID | xargs kill", false},
		{sh, "pkill -g $PGID", false},
		{sh, "pkill --pidfile x.pid", false},
		{sh, "pkill -9 --parent $$", false},
		{sh, "lsof -i:3000 | grep LISTEN || kill $PID", false},
		{sh, "ps -p $PID && kill $PID", false},
		{sh, `echo "port busy; pkill -f x to free it" >&2`, false},
		{sh, `echo "it said $(pkill -f x)"`, true},
		{sh, "kill $PID", false},
		{sh, `kill -0 "$p" && up="yes $(ps -o ppid= -p "$p" | tr -d ' ')"`, false},
		{sh, "# pkill -f x", false},
		{"src/a.ts", "pkill -f x", false},
	} {
		diff := fmt.Sprintf("+++ b/%s\n@@ -0,0 +1 @@\n+%s\n", c.file, c.text)
		if got := len(StopsByName(diff, []string{c.file})) > 0; got != c.want {
			t.Errorf("%s: %s = %v", c.file, c.text, got)
		}
	}
}
