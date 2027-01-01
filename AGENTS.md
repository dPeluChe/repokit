# AGENTS.md

Instructions for any coding agent working in this repo.

repokit is a Go CLI installed once per machine. It checks commits and pushes in every repo and
stops coding agents before a destructive command. [docs/ARCHITECTURE/DESIGN.md](docs/ARCHITECTURE/DESIGN.md)
explains the decisions; [docs/GUIDES/RULES.md](docs/GUIDES/RULES.md) describes every rule;
[docs/ARCHITECTURE/FIELD_NOTES.md](docs/ARCHITECTURE/FIELD_NOTES.md) is what already went wrong in real repos: read
the part of the command you are about to change.

| Path | What lives there |
|---|---|
| `cmd/repokit/` | The commands: they read arguments and print |
| `internal/hooks/` | What runs on commit, on push and in the gate; the install in git |
| `internal/rules/`, `internal/secrets/` | The rules that need no project command |
| `internal/runner/`, `internal/report/` | Run a project's checks and shorten any linter's output |
| `internal/tree/` | Who names whom in a repo: broken docs and orphan files |
| `internal/skills/`, `internal/feedback/` | The skills of this machine; what people say about repokit |
| `internal/agent/` | The hook of Claude Code and Codex: its format, its install and the guard |
| `internal/session/` | What an agent is told when a session starts and when a turn ends |
| `internal/janitor/` | Local branches and worktrees: what deleting each one would lose |
| `internal/detect/`, `internal/migrate/` | Propose a config; take flowkit out |
| `internal/config/`, `internal/gitx/` | Read `.repokit.yml`; talk to git |
| `internal/doctor/`, `internal/update/` | Prove the hooks work; update the binary |
| `e2e/` | The real binary through real git, in a home of its own |

## Where something new goes

1. It teaches an agent to do a job: a skill, in [dPeluChe/skills](https://github.com/dPeluChe/skills).
2. It must always hold and needs no AI to check: a rule, here.
3. Only one project needs it: that project's `.repokit.yml`.

## Agreements

- A rule enters only after it failed for real in some project. Say which failure in the PR.
- Updating repokit never asks a project for a PR. No version is pinned in a repo; `min_version`
  exists for a config that needs a newer key.
- Work on repokit starts at `repokit feedback list repokit`: what it got wrong, in real repos. Close each
  one with `repokit feedback done <number> "..."`, saying what changed or why not: who reported it is told.
  Then add a line to FIELD_NOTES.md, with no private project named.
- A new rule starts as a note. It blocks only if letting it through cannot be undone.
- Skills work without repokit. They may mention it, never need it.
- A project can turn off any rule except secrets.
- For a team, installing it is optional: CI runs the same rules with `repokit gate`.
- Scanners for one job (SEO, UI, iOS, dependencies) belong to their skill, not here.

## Rules for the code

- Pull requests only; `main` is protected. Evidence in the PR: commands and their output.
- `go test ./...` and `golangci-lint run ./...` pass, with no new `nolint` without a reason.
- Tests never touch the real home: use `sandbox(t)` in `e2e/`. Do not run `repokit install`,
  `uninstall` or `clean --machine` from a development build with your own `HOME`.
- A parser change in `internal/report` comes with real output of that tool in `testdata/`.
- The guard and the secret scan say what they blocked and what to do instead, and never print
  the secret.
- Comments say why, at most three lines. Files under 500 lines of code. English everywhere
  except `docs/TASK_TODO.md` and `docs/TASK_COMPLETED/`, in the owner's language. No em dashes.
- No personal identity, client names or secrets: this repo is public.
- User-facing changes add a line to `CHANGELOG.md`. A release is a `vX.Y.Z` tag on `main` with
  its section there; every machine takes it within a day, so try it on a real repo first.
