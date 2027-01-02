# Configuration

One file, `.repokit.yml`, at the root of the repo. Every key is optional and an unknown key is an
error, so a typo never turns a check off in silence.

```yaml
checks:                       # name: command, run with sh at the root of the repo
  lint: npm run lint
  typecheck: npx --no-install tsc --noEmit
  test: npm test
  smoke:
    run: node scripts/api-smoke.mjs
    when: "api/**"            # only when a changed file matches
  build:
    run: cargo build --release
    heavy: true               # one at a time on this machine, see below
commit: []                    # checks to run on each commit; keep it to a second or two
push: [lint, typecheck]       # the default when those two exist
parallel: [lint, typecheck]   # these can run at the same time, see below
limits:
  file_lines: 500             # lines of code per file: comments and blank lines are not counted
  enforce: true               # the gate fails for a file over it that the branch made longer; without this, a note
off: [docs]                   # rules this repo does not want
block: [swallowed-errors]     # notes of the gate that fail it in this repo
ci:
  runners: [team-small]       # a new CI job on any other label is a note of `ci-hardening`
allow:                        # exceptions to lowered-bar; they always end
  - rule: any
    files: "src/legacy/**"    # one glob; for several, "src/{a,b}.ts" or an entry for each
    until: 2027-03-01
    why: typed when the port to v3 lands
only: [README.md, docs/]      # a workspace root: nothing else may be committed here
keep: [public/press/**]       # used from outside the repo: `repokit orphans` leaves them alone
elsewhere: [api/, make check] # paths and commands that the docs name and that are in another repo: not looked up
min_version: 0.2.7            # only if this file uses a key that older versions do not know
```

With no `node_modules`, `npx tsc` downloads a package called `tsc` that is not TypeScript, and runs it. `--no-install` stops
that download, and so does repokit for any check with `npx` while the project, or the folder that the check enters
(`cd web && ...`), has dependencies and none installed. If that package is already in the cache of `npx`, it still runs:
the check fails, and repokit names the install that is missing. A check that needs a tool from the network says so:
`npx --yes tool@1.2.3`. To change `npx tsc` into `npx --no-install tsc` in a repo that had it is to change a check,
and `lowered-bar` stops it like any other: it goes with an `allow`.

`when`, `files`, `only` and `keep` are globs: `*` stays in one folder, `**` crosses them, `{a,b}` is
either, and `docs/` is everything below it.

`keep` is new in 0.2.0, `elsewhere` and `limits.enforce` in 0.2.12, and `block` and `ci` in 0.2.15: write that `min_version` with them, so an
older repokit asks for the update and does not report an unknown key.

`block` takes the rules of the gate that are notes: `file-size`, `doc-links`, `orphans`, `swallowed-errors`, `stop-by-name`,
`ci-timeout`, `ci-hardening` and `data-files`. `limits.enforce` is the same as `block: [file-size]`. To take one out of the list
later is a finding of `lowered-bar`, like to turn a rule off.

`file_lines` counts code, not the lines of the file: with the other count, the quickest way under the limit is to
delete the comments. `repokit size` lists every file over it in the whole repo, and `repokit size 400` the ones
that are close. `LICENSE`, `AUTHORS` and other texts known by their name do not count, nor does a generated file. repokit knows it by its name, by its first lines, or by
`src/api/schema.ts linguist-generated` in `.gitattributes`, which also folds it in the PRs of GitHub.

`elsewhere` is for the root of a workspace whose repos may not be cloned, and for a tool whose docs talk about the files
that it makes in the project of its user. It takes a command as the docs write it, `make check` or `npm run dev`, since 0.2.15;
an older repokit still gives the note for it.

A push with only `.md` files runs no checks, except the ones that ask for docs in their `when`: `**`, a `docs/` folder,
or a name with `.md`, as in `"{src/**,README.md}"`. `web/**` alone does not: it is about the code in it.

To skip a check when nothing it looks at changed, give it a `when` with everything that can break it: `when: "{src/**,package*.json,tsconfig*.json}"`. A change
to `.repokit.yml` runs the checks without a `when`, on purpose: it is what proves that its commands work.

The checks run in your folder, not on the commits: with uncommitted files, the push names them, because
they can break or save a check.

## Checks at the same time

The name of a check is one line with no control characters, and does not begin with `-`: repokit puts it in commands
for you to copy. The checks run one after another. The ones in `parallel` start together, before the others, and each one prints
its result in the order of `checks`. List only checks that do not write the same folder: two that build into
`.next/` or `dist/` break each other in a way that looks like a bug of the project. Compare the time with and without
it: checks that already use every core gain little. A `heavy` one still waits for its turn. The key is new in 0.2.7: write
`min_version: 0.2.7` with it.

## Heavy checks

Two or more builds at the same time take longer than one after the other: with four, a `cargo` build
went from 44 to 172 seconds. A check with `heavy: true` waits while another heavy one runs for the same person on
the machine, in any repo or session, and says which one it waits for. The turn ends when repokit does, also when
somebody stops it, and nobody waits more than 30 minutes. The key is new in 0.2.6: write `min_version: 0.2.6` with it.

In CI nobody waits, because the machine is only for that job. A self-hosted runner of GitHub Actions does wait
(`RUNNER_ENVIRONMENT=self-hosted`): it is a machine where other builds run. Give its job more minutes for that.

A command that is not a check waits in the same line with `repokit turn`:

```sh
repokit turn -- make build
repokit turn -- taskpolicy -c utility xcodebuild test   # also with low priority, on macOS
```

It keeps the input, the output and the exit code (128 and the number of the signal, as a shell says it). To stop it, send
`TERM` or `HUP` to repokit, which passes the signal to the command and to everything still running below it. The turn lasts as long as
the command does, also when it takes its time to stop or ignores the signal. Once it ends, the turn waits ten seconds at most
for the others that got the signal.

So the next one can start with work still running when one of those others ignores the signal, when the signal went to the command and not to
repokit, after a `kill -9` to repokit, and when the command leaves something in the background.

Inside a turn nobody waits again, so a target of a Makefile can use
it and be a `heavy` check too.

`repokit init` marks the commands that compile (`cargo`, `swift`, `xcodebuild`, `gradle`, `docker build`), also behind a
target of a Makefile or a script of `package.json`, and leaves them out of `push`. `repokit status` names the ones that are
not marked. So a Swift package with no linter gets an empty `push`, and only the gate builds it: to build it on each push too,
add `push: [typecheck]`. A linter is not one of them: it runs on push, and there nobody should wait for the build of another repo.

## A root with several projects

When the root has no project, `repokit init` looks in the folders: each one gets its own checks, such
as `lint-web`, with `when: web/**`. The same for a linter of another language, such as
`lint-scripts` for shellcheck: `repokit doctor --lint` only tries `lint` and the checks that start with `lint-`.

It puts its broken files in your folder, next to the real ones, because a copy would have no `node_modules`. The checks
of repokit wait until it ends, five minutes at most; a build or a lint that you start by hand at the same time can fail because of them.

## A lint that already fails

Do not leave it out: let it fail on new errors only. Linters do this themselves, and better than a
copy of it here.

- **ESLint** 9.24 or later: `npx eslint . --suppress-all` once. It writes `eslint-suppressions.json`; commit
  it, and `--prune-suppressions` takes out what gets fixed.
- **golangci-lint**: `golangci-lint run --new-from-merge-base=main`; replace `main` with the name of your
  main branch.

## Secrets

The rules are the ones of [gitleaks](https://github.com/gitleaks/gitleaks), which is built in, plus
Sentry DSNs, Postgres URLs with a password and `dpat_` tokens.

- **A false positive:** add the line repokit prints to `.gitleaksignore`.
- **More rules for a repo:** its own `.gitleaks.toml`.
- **More rules for this machine** (the shape of a private token): `~/.config/repokit/gitleaks.toml`.

Those files add findings. They cannot mute the built-in rules. The commit, the push and the gate use them,
and so does the guard when an agent writes a file.

## In CI

The gate runs the same rules and checks, so somebody without repokit finds out in the pull
request:

```yaml
- uses: actions/checkout@v7
  with:
    fetch-depth: 0
# ... set up your language and install dependencies ...
- run: |
    curl -fsSL https://raw.githubusercontent.com/dPeluChe/repokit/main/install.sh | sh
    ~/.local/bin/repokit gate "origin/$GITHUB_BASE_REF"
```

`repokit gate --rules` leaves the checks out, for a repo whose CI already runs them.

In a repo that declares no check, the gate ends in `RULES ONLY`, not in `PASS`: nothing was built, linted or tested.
It exits with 0, so CI stays green. `repokit gate --require-checks` fails there instead.

| Exit code | Meaning |
|---|---|
| 0 | It passed, or there is nothing to say. A note does not change it |
| 1 | A rule blocked, a check failed, or repokit could not do what you asked |
| 2 | Only from the guard of the agents: Claude Code and Codex read it as "do not run that command" |

For a program, `repokit gate --json` and `repokit status --json` print one object, and the exit code is the same. In the
gate, `result` is `pass`, `fail`, `rules-only`, `nothing-reviewed` or `audit` (with `--all`); each of `rules` has its `rule`, its `status`
(`ok`, `note`, `blocked` or `skipped`), `why` and every line in `lines`; each of `checks` has its `name`, `status` (`pass`, `fail` or `skipped`),
`command`, `seconds` and the path of its `log`, and `missing` when it failed because that command is not on the machine. New keys can come; these stay.

## Environment

| Variable | Effect |
|---|---|
| `REPOKIT_NO_UPDATE=1` | No daily update |
| `REPOKIT_VERSION=0.2.11` | `install.sh` puts that version, not the latest one. Set `REPOKIT_NO_UPDATE=1` too, or the next push brings the latest |
| `REPOKIT_BIN=<folder>` | Where `install.sh` puts the binary, in place of `~/.local/bin` |
| `REPOKIT_GUARD=off` | In front of one command: a person approved what the agent guard blocks. It counts only where Claude Code asks them. In the environment of the agent: no guard in that session |
