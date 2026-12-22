package migrate

import (
	"testing"

	"github.com/dPeluChe/repokit/internal/config"
)

func TestFromPreship(t *testing.T) {
	cfg := &config.Config{}
	if !fromPreship(cfg, "# x\n## ship config\n\ntext\n\n```yaml\nlint: a # note\ntypecheck:\ntest: omit\nchecks:\n  - bin/tool docs --all\nrequired_proofs:\n  - when: \"api/*\"\n    run: p\n  - when: \"a.ts|b.ts\"\n    run: q\n```\n") {
		t.Fatal("not read")
	}
	want := []config.Check{{Name: "lint", Cmd: "a"}, {Name: "tool-docs-all", Cmd: "bin/tool docs --all"}, {Name: "proof", Cmd: "p", When: "{api/*,api/*/**}"}, {Name: "proof-2", Cmd: "q", When: "{a.ts,b.ts}"}}
	if len(cfg.Checks) != len(want) {
		t.Fatalf("%+v", cfg.Checks)
	}
	for i := range want {
		if cfg.Checks[i] != want[i] {
			t.Errorf("%+v", cfg.Checks[i])
		}
	}
	for f, in := range map[string]bool{"api/x.ts": true, "api/deep/x.ts": true, "lib/x.ts": false} {
		if config.Match(want[2].When, f) != in {
			t.Errorf("%s: %v", f, !in)
		}
	}
	if fromPreship(&config.Config{}, "## preship config\n\nnone\n") {
		t.Error("a heading with no block is not a config")
	}
}
