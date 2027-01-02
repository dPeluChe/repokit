# repokit

The checks every repo needs, installed once per machine. For people who work with coding agents
in many repos.

- **On every commit and push, in every repo:** no secrets, not even inside a `.zip`, no `.env` files, no agent signatures.
- **In repos with a `.repokit.yml`:** your own lint, types and tests, when you say.
- **One short output** for eslint, tsc, biome, oxlint, golangci-lint, go vet, ruff, mypy, clippy,
  shellcheck, swiftlint and swiftc, so an agent reads three lines and not three hundred.
- **Reminders for Claude Code and Codex:** which checks the repo has, and which ones a change still needs.
- **A guard for Claude Code and Codex** that stops force pushes, hook bypasses and secrets in
  files before they happen, and asks you before an agent deletes a whole repo, your home folder or
  anything outside the project.

```
FAIL lint  1 error, 0 warnings  5s  (npm run lint)
  src/main.tsx:1:7  'zz' is assigned a value but never used  @typescript-eslint/no-unused-vars
Run again: repokit run lint
Full output: /work/app/.git/repokit/lint.log
```

When everything passes it is one line: `repokit ok: lint 2s, typecheck 4s (6s in total)`.

## Install

macOS or Linux, with git 2.54 or newer:

```sh
curl -fsSL https://raw.githubusercontent.com/dPeluChe/repokit/main/install.sh | sh
repokit install --agents   # git hooks for every repo, plus the guard and the reminders for the agents
repokit doctor             # proves that they block, in a throwaway repo
```

There is nothing to install in each repo and no version to pin. repokit updates itself at most
once a day, after a push (`REPOKIT_NO_UPDATE=1` turns that off). `REPOKIT_VERSION=0.2.11` in front of `sh` installs that one. Your repo's own hooks, husky and
lefthook included, keep running.

## In a repo

Tell your agent: **run `repokit prompt .` and do what it says.** The command changes nothing. It
prints the job for that repo (move it from flowkit, write its `.repokit.yml`, or check the one it
has), with what repokit found, how to prove it, what not to touch and what to report to you.
`repokit init` writes the file from the scripts the repo already has:

```yaml
checks:
  lint: npm run lint
  typecheck: npx --no-install tsc --noEmit
  test: npm test
push: [lint, typecheck]
```

Then:

| Command | What it does |
|---|---|
| `repokit run [check...]` | Runs the checks now |
| `repokit gate [base]` | Reviews the whole branch: every rule and every check. It also says when the branch weakens a check, swallows an error or leaves fewer tests. For a PR, and for CI. `--all` reads the whole repo and not a branch, and blocks nothing; `--json` is for a program |
| `repokit size [lines]` | Files with more lines of code than the limit in the whole repo, the longest first. The gate looks only at the ones a branch made longer |
| `repokit docs` | Links in the docs that are not there; as a note, paths and commands. In a workspace it also looks in the repos cloned inside the root, or beside it when its `.gitignore` names them, and from them in the root. It says how many it looked up |
| `repokit janitor` | Local branches and extra worktrees: which ones are already in the main branch, also after a squash if `gh` is logged in, and which ones could lose work. `--apply` deletes the branches in the first group, only in this clone, and never a worktree. It also lists, with their size, the Docker of this repo that nothing runs on, the build folders that git ignores, the temporary folders of agents and their worktrees that git no longer knows, most of them with the command that deletes it, for a person to run |
| `repokit janitor --repos [folder]` | The same for every repo of a workspace, in one line each, with one total and what nobody claims |
| `repokit orphans` | Files nobody names, imports or loads, with what to check before deleting one. Also the archives, databases and backups in git |
| `repokit status` | What is active here |
| `repokit doctor --lint` | Plants a broken file of each kind (JavaScript family, Python, Go, Swift, shell) to prove your lint sees it; for the JavaScript family, also that some rule applies |

A repo you just cloned cannot run its commands from the hooks until you say so with
`repokit trust`. It asks again when those commands change. Until then a commit skips them and a push
stops. `repokit run`, `repokit gate` and `repokit doctor --lint` show them and run nothing: read them, and then
`--yes` runs them that time, with what they call: a check that calls `repokit run` can run the others of that clone. In CI they run with no question. In a workspace, `repokit trust --repos [folder]`
shows the ones that wait in every repo up to 3 folders down (it follows no links), in its worktrees and in the branches not merged yet, to
read and approve in one go.

## On your machine

| Command | What it does |
|---|---|
| `repokit skills` | Can every agent load its skills, and are the clones they link to up to date? It asks the remote of each clone. `--update` brings the latest |
| `repokit feedback "..."` | Writes down what repokit got wrong or could do better, with the last thing it blocked; `--skill <name>` does it for a skill. It stays in `~/.config/repokit/`. Each one is a thread: `list`, `show`, `reply` and `done`, and the next session of whoever has to read it says so |
| `repokit repos [folder]` | Which repos use repokit |

[Every setting](docs/GUIDES/CONFIG.md) · [Every rule, and how to turn it off](docs/GUIDES/RULES.md) ·
[CI](docs/GUIDES/CONFIG.md#in-ci) · [Leaving flowkit](docs/GUIDES/FROM_FLOWKIT.md)

## Uninstall

`repokit uninstall`, then delete the binary.

## Related

[dPeluChe/skills](https://github.com/dPeluChe/skills): agent skills. They work without repokit.

MIT
