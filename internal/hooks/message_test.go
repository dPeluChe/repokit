package hooks

import "testing"

func TestStripSignatures(t *testing.T) {
	for _, who := range []string{"Claude <noreply@anthropic.com>", "Claude Sonnet 5.6 (1M context) <x@y.z>", "Cursor Agent <cursoragent@cursor.com>",
		"Anything <cursoragent@cursor.com>", "devin-ai-integration[bot] <1+devin-ai-integration[bot]@users.noreply.github.com>",
		"Copilot <175728472+Copilot@users.noreply.github.com>", "OpenAI Codex <codex@openai.com>", "GPT-5.2 Codex <a@b.c>", "github-copilot[bot] <a@b.c>", "Gemini CLI", "gemini-code-assist[bot] <a@b.c>", "chatgpt-codex-connector[bot] <a@b.c>",
		"Copilot Autofix powered by AI <1+github-advanced-security[bot]@users.noreply.github.com>", "Gemini 3 Pro Preview <a@b.c>", "Codex GPT-5.2 <a@b.c>"} {
		if _, n := stripSignatures("x\n\nCo-Authored-By: " + who + "\n"); n != 1 {
			t.Errorf("kept: %s", who)
		}
	}
	for _, who := range []string{"Devin Smith <devin@acme.com>", "Claude Dupont <claude.dupont@acme.fr>", "Ana <ana@cursor-labs.io>", "Ana Codex <ana@acme.com>"} {
		if _, n := stripSignatures("x\n\nCo-authored-by: " + who + "\n"); n != 0 {
			t.Errorf("removed a person: %s", who)
		}
	}
	for in, want := range map[string]string{
		"fix: x\n\nCo-Authored-By: Claude Opus 5 <noreply@anthropic.com>\n":                               "fix: x\n",
		"fix: x\n\n🤖 Generated with [Claude Code](https://claude.com/claude-code)\n\nCo-authored-by: a\n": "fix: x\n\n\nCo-authored-by: a\n",
		"fix: x\n\nGenerated with Codex\n":                                                                "fix: x\n",
		"fix: x\n\nCo-Authored-By: Ana Agyei <a@b.c>\n":                                                   "fix: x\n\nCo-Authored-By: Ana Agyei <a@b.c>\n",
		"docs: created with Cursor rules in mind\n":                                                       "docs: created with Cursor rules in mind\n",
		"Co-Authored-By: Claude <x@y.z>\n":                                                                "Co-Authored-By: Claude <x@y.z>\n",
	} {
		if got, _ := stripSignatures(in); got != want {
			t.Errorf("%q\n got %q\nwant %q", in, got, want)
		}
	}
}
