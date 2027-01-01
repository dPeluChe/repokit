package runner

import (
	"path/filepath"
	"regexp"

	"github.com/dPeluChe/repokit/internal/detect"
)

var step = regexp.MustCompile(`[()]|(?:^|[;&|(\n]\s*)cd\s+["']?([^\s"';&|)]+)`)

// enters lists the folders where command runs something: the root, and each `cd` from the one before. What is
// inside ( ) does not move the rest.
func enters(command string) []string {
	at, outside, all := ".", []string{}, []string{"."}
	for i := 0; i < len(command); {
		m := step.FindStringSubmatchIndex(command[i:])
		if m == nil {
			break
		}
		switch {
		case m[2] >= 0:
			if command[i+m[0]] == '(' {
				outside = append(outside, at)
			}
			at = filepath.Join(at, command[i+m[2]:i+m[3]])
			all = append(all, at)
		case command[i+m[0]] == '(':
			outside = append(outside, at)
		case len(outside) > 0:
			at, outside = outside[len(outside)-1], outside[:len(outside)-1]
		}
		i += m[1]
	}
	return all
}

// notInstalled is where the install of a project that command enters is missing.
func notInstalled(root, command string) (folder string, missing bool) {
	for _, f := range enters(command) {
		if !filepath.IsLocal(f) || !detect.HasPackages(filepath.Join(root, f)) {
			continue
		}
		if from, ok := installed(root, f); !ok {
			return from, true
		}
	}
	return "", false
}

// installed looks up to the folder with the lockfile: a workspace has its packages there, and above it is another project.
func installed(root, folder string) (from string, ok bool) {
	for f := folder; ; f = filepath.Dir(f) {
		at := filepath.Join(root, f)
		switch {
		case detect.Exists(at, "node_modules"), detect.Exists(at, ".pnp.cjs"):
			return f, true
		case detect.Locked(at):
			return f, false
		case f == ".":
			return folder, false
		}
	}
}

// noTool is what npm, npx, pnpm, yarn, bun and node say when a package is not here.
var noTool = regexp.MustCompile(`command not found|npx canceled due to missing packages|Command "[^"]+" not found|Script not found "|(?i:to get access to the TypeScript compiler)|Cannot find module`)

// install is the command that brings what o did not find, or nothing when that is not why it failed.
func install(root string, o outcome) string {
	folder, missing := notInstalled(root, o.Cmd)
	if !missing || o.code != 127 && !noTool.MatchString(o.out) {
		return ""
	}
	if folder != "." {
		return "cd " + folder + " && " + detect.InstallCmd(filepath.Join(root, folder))
	}
	return detect.InstallCmd(root)
}
