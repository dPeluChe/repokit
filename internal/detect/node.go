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
	nodeOwn  = map[string][]string{"pnpm": {"audit", "ci", "deploy", "doctor", "pack", "publish", "rebuild", "setup"}, "bun": {"audit", "build", "ci", "publish", "test"}}
)

// nodeScript is the folder and the text of the script that `npm --prefix web run build` runs; w is what follows npm. npm
// reads its flags up to a `--`, and the other programs give the script all that comes after its name.
func (c call) nodeScript(w []string) (dir, text string) {
	program := filepath.Base(c.words[len(c.words)-len(w)-1])
	dir, script, member := c.dir, "", ""
	run, top := false, false
	for i := 0; i < len(w) && w[i] != "--" && (script == "" || program == "npm"); i++ {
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
		case one || slices.Contains(nodeOthers[program], flag): // several packages
			return dir, ""
		case program == "pnpm" && (flag == "-w" || flag == "--workspace-root"):
			top = true
		case script != "" || flag == "" || flag[0] == '-':
		case !run && (w[i] == "run" || w[i] == "run-script"):
			run = true
		default:
			script = w[i]
		}
	}
	if !run && (program == "npm" && !slices.Contains(npmShort, script) || slices.Contains(nodeOwn[program], script)) {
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
		text = pkg.Scripts[script]
	}
	return dir, text
}
