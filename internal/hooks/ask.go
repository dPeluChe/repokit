package hooks

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/dPeluChe/repokit/internal/config"
)

// Show prints the commands as a person has to read them.
func Show(out io.Writer, checks []config.Check, indent string) {
	for _, c := range checks {
		fmt.Fprintf(out, "%s%s: %s\n", indent, Plainly(c.Name), strings.ReplaceAll(Plainly(strings.TrimRight(c.Cmd, "\n")), "\n", "\n"+indent+"    "))
	}
}

// Plainly quotes a text that could hide part of itself on a terminal: a person approves what they read.
func Plainly(s string) string {
	for _, r := range s {
		if r != '\n' && r != '\t' && !strconv.IsPrint(r) {
			return strconv.Quote(s)
		}
	}
	return s
}

const saidYes = "REPOKIT_SAID_YES" // to these commands, by --yes

// MayRun is false for the commands of a clone that nobody approved, and shows them: to run them is to run the code of
// whoever wrote the repo. yes is --yes. CI runs them, since it is there for that and has nobody to ask.
// It asks nothing on the terminal: an agent can have one and never answer.
func MayRun(out io.Writer, root string, cfg *config.Config, checks []config.Check, yes bool, again string) bool {
	if yes {
		_ = os.Setenv(saidYes, commands(cfg)) // a check can call `repokit run` for another one
	}
	if len(checks) == 0 || os.Getenv("CI") != "" || os.Getenv(saidYes) == commands(cfg) || Trusted(root, cfg) {
		return true
	}
	fmt.Fprintf(out, "BLOCKED trust  nobody approved the commands in %s for this clone, or they changed. Nothing ran:\n", config.File)
	Show(out, checks, "  ")
	fmt.Fprintf(out, "Read them, and what they call. To run them now: `%s --yes`. To approve them for the hooks too: `repokit trust`\n", again)
	return false
}
