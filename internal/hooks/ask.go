package hooks

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/gitx"
	"github.com/dPeluChe/repokit/internal/runner"
)

// Show prints the commands as a person has to read them.
func Show(out io.Writer, checks []config.Check, indent string) {
	for _, c := range checks {
		name := Plainly(c.Name)
		if strings.Contains(name, "\n") { // it would look like two checks
			name = strconv.Quote(name)
		}
		fmt.Fprintf(out, "%s%s: %s\n", indent, name, strings.ReplaceAll(Plainly(strings.TrimRight(c.Cmd, "\n")), "\n", "\n"+indent+"    "))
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

// MayRun is false for the commands of a clone that nobody approved, and shows them: to run them is to run the code of
// whoever wrote the repo. yes is --yes. CI runs them, since it is there for that and has nobody to ask.
// It asks nothing on the terminal: an agent can have one and never answer.
func MayRun(out io.Writer, root string, cfg *config.Config, checks []config.Check, yes bool, again string) bool {
	if len(checks) == 0 || !slices.Contains([]string{"", "0", "false"}, strings.ToLower(os.Getenv("CI"))) || Trusted(root, cfg) {
		return true
	}
	clone, err := gitx.CommonDir(root)
	said := commands(cfg) + " " + clone // the same commands in another clone run other files
	if yes && err == nil {
		_ = os.Setenv(runner.SaidYes, said) // a check can call `repokit run` for another one
	}
	if yes || err == nil && os.Getenv(runner.SaidYes) == said {
		return true
	}
	fmt.Fprintf(out, "BLOCKED trust  nobody approved the commands in %s for this clone, or they changed. Nothing ran:\n", config.File)
	Show(out, checks, "  ")
	if len(checks) < len(cfg.Checks) {
		fmt.Fprintf(out, "If one of them calls `repokit run`, the other checks of %s can run too\n", config.File)
	}
	fmt.Fprintf(out, "Read them, and what they call. To run them now: `%s --yes`. To approve them for the hooks too: `repokit trust`\n", again)
	return false
}
