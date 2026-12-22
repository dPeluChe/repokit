# Changelog

## 0.1.0 (2026-12-22)

First version. It replaces flowkit: one install per machine, no version to pin in each repo.

- Git hooks for every repo on the machine, next to the ones a repo already has.
- Secrets and `.env` files never get into a commit; agent signatures are taken out of the message.
- `.repokit.yml` says which lint, types and tests to run on commit, on push and in the gate.
- One short output for every linter, made for coding agents.
- `repokit gate` reviews a whole branch, the same in a terminal and in CI.
- A guard for Claude Code and Codex: destructive commands, hook bypasses and secrets in files.
- `repokit doctor` proves that the hooks block and that the lint sees every kind of file.
- `repokit clean` takes flowkit out of a repo and imports what it had declared.
- It updates itself at most once a day, after a push.
