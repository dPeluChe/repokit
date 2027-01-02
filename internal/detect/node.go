package detect

import (
	"path/filepath"
	"slices"
	"strings"
)

var (
	nodeRuns   = []string{"npm", "pnpm", "yarn", "bun"}
	nodeFolder = map[string][]string{"npm": {"--prefix", "-C"}, "pnpm": {"--dir", "-C", "--prefix"}, "yarn": {"--cwd"}, "bun": {"--cwd"}}
	nodeOthers = map[string][]string{"npm": {"-ws", "--workspaces"}, "pnpm": {"-r", "--recursive", "-F", "--filter"}, "bun": {"-F", "--filter"}}
	// without `run`, npm takes only these scripts, and the others keep these names for commands of their own
	npmShort = []string{"test", "start", "stop", "restart", "install"}
	nodeOwn  = map[string][]string{"pnpm": {"audit", "ci", "deploy", "doctor", "pack", "publish", "setup"}, "bun": {"audit", "build", "publish", "test"}}
	// the commands that run the script of another name: `npm ci` runs the one that is called install, and yarn alone too
	nodeAlias = map[string]map[string]string{
		"npm":  aliases("ci i in add ic clean-install install-clean", "t tst", "it cit install-test install-ci-test clean-install-test"),
		"pnpm": aliases("i add update up prune dedupe rebuild rb", "t", "it install-test"),
		"yarn": {"": "install", "add": "install"},
		"bun":  aliases("i ci add a update remove rm uninstall", "", ""),
	}
)

// aliases by what they run: the script install, the script test, or both.
func aliases(install, test, both string) map[string]string {
	all := map[string]string{}
	for runs, names := range map[string]string{"install": install, "test": test, "install test": both} {
		for _, name := range strings.Fields(names) {
			all[name] = runs
		}
	}
	return all
}

// nodeScript is the folder and the text of the script that `npm --prefix web run build` runs; w is what follows npm. npm
// reads its flags up to a `--`, and the other programs give the script all that comes after its name, but not what comes
// after a command of their own, as in `pnpm install -C web`.
func (c call) nodeScript(w []string) (dir, text string) {
	program := filepath.Base(c.words[len(c.words)-len(w)-1])
	dir, script, member := c.dir, "", ""
	run, top, own := false, false, program == "npm"
	for i := 0; i < len(w) && w[i] != "--" && (script == "" || own); i++ {
		flag, value, _ := strings.Cut(w[i], "=")
		folder := slices.Contains(nodeFolder[program], flag)
		one := program == "npm" && (flag == "-w" || flag == "--workspace")
		if (folder || one) && value == "" && i+1 < len(w) {
			i++
			value = w[i]
		}
		switch {
		case folder:
			dir = at(dir, value)
		case one && member == "":
			member = value
		case script != "" && program != "npm" && !folder: // the root runs its script too, whatever else does
		case one || slices.Contains(nodeOthers[program], flag): // several packages
			return dir, ""
		case program == "pnpm" && (flag == "-w" || flag == "--workspace-root"):
			top = true
		case script != "" || flag == "" || flag[0] == '-':
		case !run && (w[i] == "run" || w[i] == "run-script"):
			run = true
		default:
			script = w[i]
			own = own || !run && (script == "install" || strings.Contains(nodeAlias[program][script], "install"))
		}
	}
	if other, ok := nodeAlias[program][script]; ok && !run {
		script = other
	} else if !run && (program == "npm" && !slices.Contains(npmShort, script) || slices.Contains(nodeOwn[program], script)) {
		return dir, ""
	}
	for up := dir; top; up = filepath.Dir(up) {
		if top = !Exists(up, "pnpm-workspace.yaml"); !top {
			dir = up
		} else if up == filepath.Dir(up) {
			return dir, ""
		}
	}
	dir = at(dir, member) // a workspace by its name is not a folder, and leads nowhere
	if pkg := readPackage(dir); pkg != nil {
		for _, s := range strings.Fields(script) {
			text += pkg.Scripts[s] + "\n"
		}
	}
	return dir, strings.TrimSpace(text)
}
