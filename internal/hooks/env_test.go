package hooks

import "testing"

func TestIsEnv(t *testing.T) {
	for f, want := range map[string]bool{
		".env": true, "a/.env.local": true, ".env.production": true,
		".env.example": false, "a/.env.local.example": false, ".env.production.sample": false, ".envrc": false, "env.ts": false,
	} {
		if IsEnv(f) != want {
			t.Errorf("%s: %v", f, !want)
		}
	}
}
