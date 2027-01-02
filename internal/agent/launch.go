package agent

import (
	"path"
	"slices"
	"strings"
)

// wrappers only launch the real command; each has the short options that take a value.
var wrappers = map[string]string{
	"sudo": "ugpCDhrTU", "env": "uSC", "command": "", "exec": "a", "nohup": "", "time": "fo", "nice": "n",
	"timeout": "sk", "gtimeout": "sk", "xargs": "InPLsdEaJR", "trs": "", "rtk": "",
	"caffeinate": "tw", "taskpolicy": "dgcptlmjPS", "stdbuf": "ioe", "doas": "uCa",
	"setsid": "", "flock": "wE", "busybox": "", "arch": "",
	"builtin": "", "noglob": "", "nocorrect": "", "-": "", "repeat": "", "{": "", // the last ones are of zsh: bash reads them as a command
}

var (
	wrapperValues = []string{"--user", "--group", "--host", "--chdir", "--unset", "--signal", "--kill-after", "--max-args", "--max-procs", "--max-chars", "--process-slot-var", "--delimiter", "--arg-file", "--input", "--output", "--error", "--format", "--adjustment"}
	flockValues   = []string{"--timeout", "--wait", "--conflict-exit-code"} // setsid has a --wait with no value
	launchers     = []string{"err", "proxy", "run", "raw", "diff", "benchmark"}
)

// takesNext: `-t 60` and `-it 60` take the next word, `-t60` and `-oL` have it inside.
func takesNext(option, values string) bool {
	at := strings.IndexAny(option, values)
	return at > 0 && at == len(option)-1 && option[1] != '-'
}

// unwrap finds the real command in `env A=1 git ...`, `xargs git ...`, `timeout 20 git ...`.
func unwrap(k call) call {
	for len(k.args) > 0 {
		name := path.Base(k.args[0])
		values, ok := wrappers[name]
		if name == "repokit" && len(k.args) > 1 && k.args[1] == "turn" {
			k.args, ok = k.args[1:], true // its `--` goes with the options below
		}
		if !ok {
			return k
		}
		rest := k.args[1:]
		for len(rest) > 0 && (strings.HasPrefix(rest[0], "-") || (name == "env" || name == "sudo") && strings.Contains(rest[0], "=")) {
			a := rest[0]
			rest = rest[1:]
			switch {
			case name == "command" && strings.ContainsAny(a, "vV"): // it only asks where it is
				return call{env: k.env}
			case a[0] != '-':
				k.env = append(k.env, a)
			case name == "env" && noHome(a, rest):
				k.env = append(k.env, "HOME=")
				if a == "-u" || a == "--unset" {
					rest = rest[1:]
				}
			case len(rest) > 0 && (takesNext(a, values) || slices.Contains(wrapperValues, a) || name == "flock" && slices.Contains(flockValues, a)):
				rest = rest[1:]
			}
		}
		if slices.Contains([]string{"timeout", "gtimeout", "flock", "repeat"}, name) && len(rest) > 0 {
			rest = rest[1:] // the duration, the lock, the times
			if name == "flock" && len(rest) > 1 && (rest[0] == "-c" || rest[0] == "--command") {
				rest = append([]string{"sh", "-c"}, rest[1:]...)
			}
		}
		if (name == "trs" || name == "rtk") && len(rest) > 1 && slices.Contains(launchers, rest[0]) {
			rest = append([]string{name}, rest[1:]...) // `trs err git ...`, `trs err --json git ...`
		}
		if name == "xargs" {
			k.found = true // its arguments come from another command
		}
		k.args = rest
	}
	return k
}

// noHome is an option of env that leaves the command without the home folder, where the global config of git is.
func noHome(a string, rest []string) bool {
	long, short, _ := flags([]string{a}, wrappers["env"], "")
	return a == "-" || says(long, "--ignore-environment") || strings.Contains(short, "i") ||
		a == "-uHOME" || a == "--unset=HOME" || (a == "-u" || a == "--unset") && len(rest) > 0 && rest[0] == "HOME"
}
