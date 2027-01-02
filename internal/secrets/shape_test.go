package secrets

import (
	"strings"
	"testing"
)

func TestShapesCountInFilesFullOfHashes(t *testing.T) {
	cfg, err := builtin()
	if err != nil {
		t.Fatal(err)
	}
	hex := "4f9a1c7e2b8d3f60"
	for rule, line := range map[string]string{
		"typeform-api-token":          `typeform = "tfp_` + strings.Repeat("aB3x9Kq", 9)[:59] + `"`,
		"telegram-bot-api-token":      `telegram = "1234567890:A` + strings.Repeat("aB3x9Kq", 5)[:34] + `"`,
		"new-relic-browser-api-token": `new_relic = "NRJS-` + hex + `a1b"`,
		"mailchimp-api-key":           `mailchimp = "` + hex + `7c1e5a9b0d2f8e46-us12"`,
		"sonar-api-token":             `sonar_token = "squ_` + strings.Repeat(hex, 3)[:40] + `"`,
		"atlassian-api-token":         `"ATATT3` + strings.Repeat("aB3x9KqZ7mWv2LpT5cRd", 10)[:186] + `"`,
		"":                            `typeform = "` + hex + hex + `"`,
	} {
		for _, file := range []string{"x.svg", "package-lock.json"} {
			if got := inText(cfg, file, line+"\n"); got != rule {
				t.Errorf("%s: %q, want %q", file, got, rule)
			}
		}
	}
}
