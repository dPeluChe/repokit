package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstall(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "settings.json")
	const before = `{
  "model": "x",
  "hooks": {
    "PreToolUse": [
      {
        "matcher": "Bash",
        "hooks": [
          {
            "type": "command",
            "command": "trs rewrite"
          },
          {
            "type": "command",
            "command": "$HOME/.agents/hooks-harness/git-guard.sh"
          }
        ]
      },
      {
        "matcher": "Edit|Write",
        "hooks": [
          {
            "type": "command",
            "command": "$HOME/.agents/hooks-harness/secret-guard.sh"
          }
        ]
      }
    ]
  },
  "z": "<a&b>",
  "a": []
}
`
	if err := os.WriteFile(file, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	bin := "'/opt/bin/repokit'"
	for range 2 { // the second time changes nothing
		if here, err := Install(file, "Bash", bin); err != nil || !here {
			t.Fatal(here, err)
		}
	}
	b, _ := os.ReadFile(file)
	got := string(b)
	if strings.Contains(got, "hooks-harness") || strings.Count(got, "repokit") != len(events) || !strings.Contains(got, "trs rewrite") {
		t.Errorf("after install:\n%s", got)
	}
	if !strings.HasPrefix(got, "{\n  \"model\": \"x\",") || !strings.Contains(got, `"z": "<a&b>",`) {
		t.Errorf("other settings moved:\n%s", got)
	}
	if b, _ := os.ReadFile(file + ".before-repokit"); string(b) != before {
		t.Errorf("the backup is not the original:\n%s", b)
	}
	if _, err := Install(file, "Bash", ""); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(file); strings.Contains(string(b), "repokit") || strings.Contains(string(b), "SessionStart") || !strings.Contains(string(b), "trs rewrite") {
		t.Errorf("after uninstall:\n%s", b)
	}
	if here, err := Install(filepath.Join(dir, "none", "hooks.json"), "Bash", bin); here || err != nil {
		t.Errorf("an agent that is not here: %v %v", here, err)
	}
	if err := os.WriteFile(file, []byte("{ // comment\n}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(file, "Bash", bin); err == nil {
		t.Error("broken JSON was rewritten")
	}
}
