package hooks

import "testing"

func TestStripSignatures(t *testing.T) {
	for in, want := range map[string]string{
		"fix: x\n\nCo-Authored-By: Claude Opus 5 <noreply@anthropic.com>\n":                               "fix: x\n",
		"fix: x\n\n🤖 Generated with [Claude Code](https://claude.com/claude-code)\n\nCo-authored-by: a\n": "fix: x\n\n\nCo-authored-by: a\n",
		"fix: x\n\nGenerated with Codex\n":                                                                "fix: x\n",
		"fix: x\n\nCo-Authored-By: Ana Agyei <a@b.c>\n":                                                   "fix: x\n\nCo-Authored-By: Ana Agyei <a@b.c>\n",
		"docs: created with Cursor rules in mind\n":                                                       "docs: created with Cursor rules in mind\n",
		"Co-Authored-By: Claude <x@y.z>\n":                                                                "Co-Authored-By: Claude <x@y.z>\n",
	} {
		if got, _ := StripSignatures(in); got != want {
			t.Errorf("%q\n got %q\nwant %q", in, got, want)
		}
	}
}
