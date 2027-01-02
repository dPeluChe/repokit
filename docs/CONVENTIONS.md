# Conventions

The rules for the code of repokit. What belongs here and what does not is in [AGENTS.md](../AGENTS.md).

- Pull requests only; `main` is protected. Evidence in the PR: commands and their output.
- `go test ./...` and `golangci-lint run ./...` pass, with no new `nolint` without a reason.
- The tests in `e2e/` need git 2.54 or newer, because the hooks live in its config. With an older one that
  package fails with one message and runs nothing. The rest does not need it: `go test ./internal/... ./cmd/...`.
- `govulncheck` runs with the Go of `go.mod`, as CI does: `GOTOOLCHAIN=go1.26.12 go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...`.
  A newer Go on your machine reports flaws of its own library, not of this repo.
- Tests never touch the real home: use `sandbox(t)` in `e2e/`. Do not run `repokit install`,
  `uninstall` or `clean --machine` from a development build with your own `HOME`.
- A parser change in `internal/report` comes with real output of that tool in `testdata/`.
- The guard and the secret scan say what they blocked and what to do instead, and never print
  the secret.
- Files under 500 lines of code, and split one by responsibility before it passes 400: `repokit size 400` lists them.
- What the e2e tests reach: `E2E_COVERDIR=<absolute path of a folder> go test -count=1 ./e2e`, then `go tool covdata percent -i=<its box-* folders, with commas>`. The numbers of
  `go test -cover ./internal/...` leave out what the real binary runs.
- Comments say why, at most three lines. English everywhere
  except `docs/TASK_TODO.md` and `docs/TASK_COMPLETED/`, in the owner's language. No em dashes.
- No personal identity, client names or secrets: this repo is public.
- User-facing changes add a line to `CHANGELOG.md`. A release is a `vX.Y.Z` tag on `main` with
  its section there; every machine takes it within a day, so try it on a real repo first.
