package agent

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/dPeluChe/repokit/internal/gitx"
)

// wrappers only launch the real command; each has the short options that take a value.
var wrappers = map[string]string{
	"sudo": "ugpCDhrTU", "env": "uSCaP", "command": "", "exec": "a", "nohup": "", "time": "fo", "nice": "n",
	"timeout": "sk", "xargs": "InPLsdEaJR", "trs": "", "rtk": "",
	"caffeinate": "tw", "taskpolicy": "dgcptlmjPS", "stdbuf": "ioe", "doas": "uCa",
	"setsid": "", "flock": "wE", "busybox": "", "arch": "",
	"builtin": "", "noglob": "", "nocorrect": "", "-": "", "repeat": "", "{": "", // the last ones are of zsh: bash reads them as a command
}

var (
	// the long ones that take the next word, by program: `--f` is the --format of time and the --foreground of timeout
	wrapperValues = map[string][]string{
		"sudo": {"--user", "--group", "--host", "--chdir", "--prompt", "--close-from", "--role", "--type", "--other-user", "--command-timeout", "--chroot"},
		"env":  {"--unset", "--chdir", "--argv0", "--split-string"}, "time": {"--format", "--output"}, "nice": {"--adjustment"},
		"timeout": {"--signal", "--kill-after"},
		"xargs":   {"--max-args", "--max-procs", "--max-chars", "--process-slot-var", "--delimiter", "--arg-file"},
		"stdbuf":  {"--input", "--output", "--error"}, "flock": {"--timeout", "--wait", "--conflict-exit-code"},
	}
	launchers = []string{"err", "proxy", "run", "raw", "diff", "benchmark"}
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
		if gnu, ok := strings.CutPrefix(name, "g"); ok { // Homebrew: genv, gnohup, gxargs
			if _, ok := wrappers[gnu]; ok {
				name = gnu
			}
		}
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
			default:
				next := ""
				if len(rest) > 0 && (takesNext(a, values) || valueNext(a, wrapperValues[name])) {
					next, rest = rest[0], rest[1:]
				}
				if name != "env" {
					continue
				}
				option, value := envOption(a, next)
				if option == 'i' || option == 'u' && value == "HOME" {
					k.env = append(k.env, "HOME=") // without the home folder, where the global config of git is
				}
				if option == 'S' { // more arguments of env, in one text
					value = envEscape.ReplaceAllStringFunc(value, envUnescape)
					for _, w := range rest {
						value += " " + gitx.Word(w)
					}
					rest = []string{"sh", "-c", "env " + value}
				}
			}
		}
		if slices.Contains([]string{"timeout", "flock", "repeat"}, name) && len(rest) > 0 {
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

// The text of `env -S` is not of a shell: \_ and \t part two arguments, and \c ends it.
var envEscape = regexp.MustCompile(`(?s)\\c.*|\\.`)

func envUnescape(s string) string {
	switch s[1] {
	case 'c':
		return ""
	case '_', 't', 'n', 'r', 'f', 'v':
		return " "
	}
	return s
}

// envOption tells what matters in an option of env: i (no variables at all), u (without one) or S (more arguments in a
// text), with its value. An i in a cluster does not hide the S: `-iS 'git push'` says i to the env that the S opens.
func envOption(a, next string) (rune, string) {
	if long := []string{a}; strings.HasPrefix(a, "--") {
		_, value, _ := strings.Cut(a, "=")
		switch {
		case says(long, "--ignore-environment"):
			return 'i', ""
		case says(long, "--unset"):
			return 'u', value + next
		case says(long, "--split-string"):
			return 'S', value + next
		}
		return 0, ""
	}
	at := strings.IndexAny(a, wrappers["env"])
	cleared := a == "-" || strings.Contains(a[:max(at, 0)], "i") || at < 0 && strings.Contains(a, "i")
	switch {
	case at > 0 && a[at] == 'S' && cleared:
		return 'S', "-i " + a[at+1:] + next
	case cleared:
		return 'i', ""
	case at > 0:
		return rune(a[at]), a[at+1:] + next
	}
	return 0, ""
}
