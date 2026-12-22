package tree

import (
	"path"
	"regexp"
	"strings"
)

// loadedByName are files a tool or a framework opens because of their name or folder: no code
// has to mention them. Each line is one family.
var loadedByName = regexp.MustCompile(strings.Join([]string{
	`(^|/)\.[^/]+`, // .github, .env.example, .repokit.yml
	`(^|/)[^/]+\.(config|conf|rc|setup|workspace)\.[^/]+$|(^|/)[^/]+\.(toml|lock|lockb|mod|sum|cfg|ini|properties|gradle|kts|podspec|csproj|sln|nix|tf|tfvars|plist|entitlements|pbxproj|xcconfig|storyboard|xib|xcstrings|strings|xcprivacy|code-workspace|service|timer)$`,
	`(?i)(^|/)(readme|license|licence|notice|copying|authors|contributing|code_of_conduct|security|support|governance|changelog|claude|agents|gemini|design|skill|codeowners|makefile|dockerfile|containerfile|procfile|justfile|taskfile|brewfile|gemfile|rakefile|podfile|fastfile|appfile|jenkinsfile|vagrantfile|caddyfile|version|gradlew|cname)([.-][^/]*)?$`,
	`(^|/)(package|deno|jsr|composer|vercel|netlify|firebase|turbo|nx|lerna|biome|components|renovate|now|app|eas|manifest|angular|project|plugin|marketplace|opencode|wrangler|railway|fly|jsconfig|tsconfig|cdk|serverless|tauri\.conf)([.-][^/]*)?\.jsonc?$`,
	`(^|/)(docker-)?compose[^/]*\.ya?ml$|(^|/)(mkdocs|lefthook|pnpm-workspace|action|codecov|openapi|dependabot|render|cloudbuild|buildspec|Chart|values|kustomization|pubspec|analysis_options|project)[^/]*\.ya?ml$|(^|/)requirements[^/]*\.txt$|(^|/)repos\.txt$`,
	`\.xcodeproj/|\.xcworkspace/|\.xcassets/|\.lproj/|\.xcdatamodeld?/|(^|/)src/main/res/|AndroidManifest\.xml$|(^|/)fastlane/|(^|/)Package\.swift$`,
	// frameworks that route by file
	`(^|/)app/(.*/)?(page|layout|route|loading|error|global-error|not-found|template|default|icon\d*|apple-icon\d*|opengraph-image|twitter-image|sitemap|robots|manifest|favicon|forbidden|unauthorized)\.[^/]+$`,
	`(^|/)(src/)?(pages|routes)/|(^|/)app/routes/|(^|/)src/content/|(^|/)content/.*\.mdx?$|(^|/)(src/)?(middleware|instrumentation(-client)?|proxy|hooks\.(server|client)|env\.d|service-worker|entry[.-](client|server))\.[jt]sx?$|\+(page|layout|server|error)[^/]*$`,
	`(^|/)(_layout|_app|_document|\+html|\+not-found|\[[^/]+\])\.[jt]sx?$`,
	`(^|/)convex/(schema|http|crons|auth\.config|convex\.config)\.[jt]s$|(^|/)(supabase|netlify|functions|edge-functions)/functions/|^api/.*\.[jt]s$`,
	`(^|/)(migrations?|seeds?|seeders|drizzle|alembic|prisma)/`,
	`(^|/)public/(favicon|apple-touch|android-chrome|icon|robots|sitemap|manifest|site|browserconfig|sw|service-worker|og|_|CNAME|llms|humans|ads|google|BingSite|mstile|safari-pinned)[^/]*$|\.webmanifest$`,
	`(^|/)(__init__|__main__|conftest|manage|wsgi|asgi|setup|settings|urls|admin|apps|models|tasks|signals|noxfile|fabfile)\.py$|(^|/)management/commands/`,
	`(^|/)(build|lib|main|mod)\.rs$|(^|/)src/bin/|(^|/)(examples|benches)/`,
	`\.d\.[cm]?ts$|_generated/|(^|/)generated/|\.gen\.[^/]+$|\.min\.(js|css)$`,
	`(^|/)(templates?|locales?|messages|i18n|__mocks__|__fixtures__|fixtures?|testdata|snapshots?|__snapshots__|evals?|stories|storybook)/|\.stories\.[^/]+$`,
	`(^|/)TASK_[^/]*\.md$|(^|/)[^/]*-lock\.(json|yaml)$|(^|/)(OFL|LICEN[SC]E)[^/]*$|(^|/)src-tauri/(icons|capabilities|gen)/|\d+x\d+(@\dx)?\.png$`,
}, "|"))

var (
	tests = regexp.MustCompile(`(?i)(^|/)(tests?|__tests__|specs?|e2e|cypress|playwright|[^/]*UITests|[^/]*Tests)/|[.-](test|spec|e2e|cy)\.[^/]+$|(^|/)test_[^/]+\.py$|_(test|spec)\.(go|py|dart|[jt]sx?)$|(^|/|_)tests\.rs$|Tests?\.(swift|kt)$`)
	// the names an entry point has when nothing in the repo points at it
	entry   = regexp.MustCompile(`^(src/|lib/|app/|server/|bin/)?(index|main|app|App|server|cli|worker|background|content|popup|preload|entry)\.([cm]?[jt]sx?|py|dart|html|vue|svelte)$`)
	project = regexp.MustCompile(`(^|/)(package\.json|pyproject\.toml|requirements\.txt|pubspec\.yaml|deno\.jsonc?|wrangler\.(toml|jsonc?))$`)
	script  = regexp.MustCompile(`(^|/)(scripts?|bin|tools?|hack|ci|ops|deploy)/|\.(sh|bash|zsh|ps1)$`)
	byHand  = regexp.MustCompile(`\A#!|(?m)^if __name__ ==|\bprocess\.argv\b`)
	// Nuxt imports these without a line of code
	nuxt = regexp.MustCompile(`(^|/)(components|composables|utils|layouts|plugins|middleware|server)/`)
	// languages where the compiler takes every file of a folder: repokit cannot tell
	unknown = regexp.MustCompile(`\.(java|c|cc|cpp|cxx|m|mm|rb|php|cs|scala|ex|exs|erl|clj|hs|lua|pl|r|jl|zig|vb|fs)$`)
)

// roots are the files that are in use without anybody naming them.
func (t *Tree) isRoot(f string, projects map[string]bool) bool {
	if loadedByName.MatchString(f) || history.MatchString(f) || vendor.MatchString(f) {
		return true
	}
	for d := path.Dir(f); ; d = path.Dir(d) {
		if projects[d] {
			rel := f
			if d != "." {
				rel = strings.TrimPrefix(f, d+"/")
			}
			if entry.MatchString(rel) {
				return true
			}
		}
		if d == "." {
			return f == "index.html"
		}
	}
}
