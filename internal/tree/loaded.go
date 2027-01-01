package tree

import (
	"path"
	"regexp"
	"strings"
)

func set(words string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(words) {
		m[w] = true
	}
	return m
}

// What a tool or a framework opens because of its name or folder: no code has to mention it.
// Names are compared up to the first dot or hyphen: README.es.md is a readme.
var (
	rootNames = set(`readme license licence ofl notice copying authors contributing code_of_conduct security support
		governance changelog claude agents gemini design skill codeowners makefile dockerfile containerfile procfile
		justfile taskfile brewfile gemfile rakefile podfile fastfile appfile jenkinsfile vagrantfile caddyfile version
		gradlew cname`)
	rootJSON = set(`package deno jsr composer vercel netlify firebase turbo nx lerna biome components renovate now app eas
		manifest angular project plugin marketplace opencode wrangler railway fly jsconfig tsconfig cdk serverless tauri`)
	rootYAML = set(`compose docker mkdocs lefthook pnpm action codecov openapi dependabot render cloudbuild buildspec chart
		values kustomization pubspec analysis_options project`)
	rootPython = set(`__init__ __main__ conftest manage wsgi asgi setup settings urls admin apps models tasks signals
		noxfile fabfile`)
	rootRust = set(`build lib main mod`)
	rootExts = set(`.toml .lock .lockb .mod .sum .cfg .ini .properties .gradle .kts .podspec .csproj .sln .nix .tf .tfvars
		.plist .entitlements .pbxproj .xcconfig .storyboard .xib .xcstrings .strings .xcprivacy .code-workspace .service
		.timer .webmanifest`)
	rootDirs = set(`fastlane pages routes migrations migration seeds seed seeders drizzle alembic prisma examples benches
		locales locale messages i18n stories storybook`)
	rootDirExts = set(`.xcodeproj .xcworkspace .xcassets .lproj .xcdatamodel .xcdatamodeld`)

	// the ones where the folder and the name count together
	routes = regexp.MustCompile(strings.Join([]string{
		`(^|/)[^/]+\.(config|conf|rc|setup|workspace)\.[^/]+$`,
		`(^|/)app/(.*/)?(page|layout|route|loading|error|global-error|not-found|template|default|icon\d*|apple-icon\d*|opengraph-image|twitter-image|sitemap|robots|manifest|favicon|forbidden|unauthorized)\.[^/]+$`,
		`(^|/)src/(content|bin|main/res)/|(^|/)content/.*\.mdx?$|(^|/)management/commands/|(^|/)src-tauri/(icons|capabilities|gen)/`,
		`(^|/)(src/)?(middleware|instrumentation(-client)?|proxy|hooks\.(server|client)|service-worker|entry[.-](client|server))\.[jt]sx?$|\+(page|layout|server|error)[^/]*$`,
		`(^|/)(_layout|_app|_document|\+html|\+not-found|\[[^/]+\])\.[jt]sx?$`,
		`(^|/)convex/(schema|http|crons)\.[jt]s$|(^|/)(supabase|netlify|functions|edge-functions)/functions/|^api/.*\.[jt]s$`,
		`(^|/)public/(favicon|apple-touch|android-chrome|icon|robots|sitemap|manifest|site|browserconfig|sw|service-worker|og|_|CNAME|llms|humans|ads|google|BingSite|mstile|safari-pinned)[^/]*$`,
		`^(docs|site|www|static)/(robots\.txt|sitemap\.xml|llms(-full)?\.txt|humans\.txt|favicon\.\w+)$`,
		`\.d\.[cm]?ts$|\.min\.(js|css)$|\.stories\.[^/]+$|(^|/)AndroidManifest\.xml$|(^|/)Package\.swift$|(^|/)(requirements[^/]*|repos)\.txt$|(^|/)[^/]*-lock\.(json|yaml)$|\d+x\d+(@\dx)?\.png$`,
	}, "|"))
)

func loadedByName(f string) bool {
	dir, name := path.Split(f)
	for part := range strings.SplitSeq(dir, "/") {
		if strings.HasPrefix(part, ".") || rootDirs[part] || rootDirExts[path.Ext(part)] {
			return true
		}
	}
	ext := path.Ext(name)
	if strings.HasPrefix(name, ".") || rootExts[ext] {
		return true
	}
	stem := strings.ToLower(name)
	if i := strings.IndexAny(stem, ".-"); i >= 0 {
		stem = stem[:i]
	}
	if rootNames[stem] {
		return true
	}
	byExt := map[string]map[string]bool{".json": rootJSON, ".jsonc": rootJSON, ".yml": rootYAML, ".yaml": rootYAML, ".py": rootPython, ".rs": rootRust}
	return byExt[ext][stem] || routes.MatchString(f)
}

var (
	tests = regexp.MustCompile(`(?i)(^|/)(tests?|__tests__|specs?|e2e|cypress|playwright|[^/]*Tests)/|[.-](test|spec|e2e|cy)\.[^/]+$|(^|/)test_[^/]+\.py$|_(test|spec)\.(go|py|dart|[jt]sx?)$|(^|/|_)tests\.rs$|Tests?\.(swift|kt)$`)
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

// isRoot is true for a file that is in use without anybody naming it. projects has "." and
// every folder with a project of its own.
func isRoot(f string, projects map[string]bool) bool {
	if loadedByName(f) || history.MatchString(f) || vendor.MatchString(f) || generated.MatchString(f) || fixture.MatchString(f) || taskFile.MatchString(f) {
		return true
	}
	for d := path.Dir(f); ; d = path.Dir(d) {
		if projects[d] && entry.MatchString(strings.TrimPrefix(f, d+"/")) {
			return true
		}
		if d == "." {
			return false
		}
	}
}
