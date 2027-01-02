# Changelog

## Unreleased

- `lowered-bar` no longer counts as lost the assertions of a setup that several tests repeated and now share from one file
- `lowered-bar` tells the type `any` from a value of the file with that name, as `detail: any` in a schema
- A mistake in an `allow` entry says what it is and what goes there. The gate shows the shape of an entry, and `repokit help` where every key of `.repokit.yml` is
- In Codex, and in Claude Code without permission prompts, `REPOKIT_GUARD=off` in front of a command no longer goes past the guard: nobody saw it, so the agent approved itself. There the person runs the command in a terminal of their own
- The guard reads a command up to where it has a syntax error, as a shell does: a lost `)` at the end hid an `rm -r`, a variable or a function that came before
- The guard stops a commit or a push with another `HOME`, `XDG_CONFIG_HOME` or `GIT_CONFIG_SYSTEM`, or with `env -i`: no hook runs there. Also `git config -f <file> core.hooksPath` and `include.path`
- It asks before an `rm -r` whose path starts outside the repo and ends in `$(...)` or in something it cannot read, goes through a link that the same command makes, or is written as `$'\x2f'`. The folder where a command happens to run is no longer yours when it is outside the workspace and is not a repo
- It reads zsh-only commands, such as `print ${(f)x}`, with a zsh parser: a `bash -c` or an `eval` after one of them was not seen. It follows `repeat 2 git push -f`, a function with no name and `noglob`, and asks a person when a command breaks the reading. It also knows options cut short (`git push --del`, `rm --rec`, `env --un HOME`) and the command inside `env -S`
- It asks before `find ... -delete` and `find ... -exec rm` outside the repo or workspace
- It asks the person before `repokit trust` and `repokit clean --machine --apply`. `repokit prompt` told agents to approve the commands that they wrote, and nobody saw them
- It stops `kill` with the PID `-1`, and `docker prune` with a filter that is not a label. It looks behind `setsid`, `flock`, `busybox` and `arch`
- `repokit orphans`: a function of Convex called by its name, `"module:function"`, uses the file
- `data-files` says when `.gitignore` already has the file and git still tracks it
- `file-size` and `repokit size` leave out `LICENSE`, `AUTHORS` and the other texts that go with no extension. Any other file with none still counts
- `repokit docs` does not look for a command that the text denies, as in "Sin `npm run seed`" or "do not run `make x`"
- `ci-hardening` gives no note about pull requests on your own machine in a private repo, and says when it could not tell
- A rule that prints ten lines and "... more" says how to see all of them: `--json`
- `repokit orphans`: a link in `TASK_TODO.md` counts for the doc it goes to
- `repokit init`, `clean` and `prompt` mark with `heavy: true` the commands that compile, also behind a target of a Makefile or a script of `package.json`, and leave them out of `push`. `repokit status` names the ones that are not marked
- They read the targets `lint`, `l10n`, `typecheck`, `test` and `build` of a Makefile: an app of Xcode had no command that repokit knew
- Two lines of a `ship config` with the same command give one check, not two
- `file-size` and `repokit size` leave out generated files by their name (`*.gen.ts`, `*.pb.go`, `*.g.dart`) and by what their first lines say, such as `This file was automatically generated`
- `file-size` and `repokit size` also leave out what `.gitattributes` calls `linguist-generated`
- `elsewhere` takes commands too, as in `make check`: the docs of a workspace name the ones of its other repos
- A check that fails because its tool is not installed names the tool, also behind `make`, which ends with 2 and not with 127. `repokit gate --json` has it in `missing`
- `repokit doctor` prints apart what it found in the machine, in the repo and in this clone: in a fresh clone nothing fails in the repo
- `repokit run`, `repokit gate` and `repokit doctor --lint` do not run the commands of a clone that nobody approved: they show them and stop, and `--yes` runs them that time. Reviewing the branch of somebody else ran their code. CI works as before
- The secret scan also reads lockfiles, `go.sum`, `.svg` and `node_modules`, which gitleaks skips, for keys with a shape of their own. It gave no false alarm in 13,697 of those files, from 534 repos
- It opens an archive by its first bytes too, as a `notes.dat` that is a gzip, and reads a text that has a stray zero byte
- `.ENV` counts as `.env`
- The commit and the push name the lines added to `.gitleaksignore`, as the gate did, also the ones that a merge adds
- The gate lists the `allow` entries that a branch adds, and blocks one for every file or for longer than a year: with it, a branch could exempt itself from `lowered-bar`
- `repokit turn -- <command>` runs any command when no other heavy one is running on this machine, in line with the checks that have `heavy: true`: a build by hand, in a Makefile or in a script. It keeps the output and the exit code, and the guard reads the command inside
- A `heavy` check also waits for its turn in a self-hosted runner of GitHub Actions: it shares the machine with other builds. In the other CI nobody waits, as before
- The guard reads the command that `taskpolicy` launches
- `block: [swallowed-errors, ci-timeout]` in `.repokit.yml` makes those notes fail `repokit gate`. `limits.enforce` is the same for `file-size`
- `ci.runners: [label]` notes a new CI job on any other runner
- `repokit orphans` puts the markdown of `docs/` apart from the code, one line for each folder
- Each release carries a provenance signed by GitHub: `gh attestation verify <file> -R dPeluChe/repokit` says which workflow and commit made it. A tag that is not in `main` is not published
- `install.sh` and `repokit update` only follow https, and a download cut short runs nothing. `update` compares the whole line of the checksum
- `repokit init` does not write through a link named `.repokit.yml`, and `repokit skills` stops reading a `SKILL.md` at 1 MB
- `repokit clean --machine` takes for a wrapper of flowkit only a hook that starts as one, and not any that names it

## 0.2.14 (2027-01-01)

- `repokit prompt` asks the agent to read `repokit janitor` and to tell the person how much space the repo takes and what could go. It deletes nothing
- `repokit janitor` knows that the work of a branch is in the main branch when a commit there has the same files, also without a pull request or without GitHub. `--apply` deletes those too, and writes the line that brings each one back. A branch with a file back as it was before stays for you to decide, with the name of the file
- `repokit janitor` lists the folders in `.claude/worktrees` that git no longer knows, with their size. One of them made `repokit janitor --repos` fail for the whole workspace
- `repokit janitor` no longer takes for a build folder a worktree whose name is `dist`, `target` or another one of those. It gave `rm -rf` for it
- `repokit trust --repos [folder]` shows the commands that wait for an approval in every repo of a workspace, in its worktrees and in the branches not merged yet, and a person approves all of them with one command. It carries a code of what was shown: if something changes in between, nothing is approved
- `janitor --repos` and `repos` see a repo whose folder is named `dist`, `build` or `target`, and say how many folders down they look. `janitor --repos` also takes a folder of worktrees whose clone is somewhere else or is bare
- When a push stops because nobody approved the commands, it says which file to read, and the exact command with its folder
- `repokit doctor --lint` says when `typecheck` reads the files that no lint sees, and then it does not suggest another name for it. It also names a kind of file that is only in `public/`, which it does not try
- The guard reads more ways to write a command: a variable set by `export` after another one, `${ command;}`, and a heredoc that never ends. A dangerous command in one of those got past it
- 8 libraries are up to date

## 0.2.13 (2027-01-01)

- `repokit janitor` also lists, with their size, what a repo leaves outside git: its Docker that nothing runs on, the build folders that git ignores and the temporary folders of agents. Each one comes with the command that deletes it; repokit never runs it
- `repokit janitor --repos [folder]` is one line for each repo of a workspace, with one total, and the Docker that nobody claims
- It says which container keeps its data in a volume with no name, the cause of the volumes that nobody can tell whose they are
- `swallowed-errors` in Rust sees a client through a clone, a lock or a reference: `client.clone().send(request).ok()` read as a channel with nobody listening
- The size rule takes `#` as a comment in `Dockerfile.prod`, `Containerfile`, `Makefile.local`, Terraform and scripts with no extension, which say in their first line what runs them
- `ci-hardening` sees a job that loses its `permissions:`, not only a new one with none
- `swallowed-errors` sees `.catch(() => undefined)` at the end of a chain written in several lines

## 0.2.12 (2027-01-01)

What the reviews of real projects with repokit found:

- `repokit gate` ends in `RULES ONLY` in a repo that declares no check. It said `PASS  the rules only`, and an agent or a CI log could read that as the project having passed. It still exits with 0; `repokit gate --require-checks` fails there
- A check that stops at a command that is not here (exit 127) says so: it is a tool to install or a wrong path, not a problem in the code
- `repokit docs` in the root of a workspace follows its links into a repo cloned beside it, when `.gitignore` has the folder of that repo. Each one came out as broken
- The gate names an `allow` entry that covers nothing, for a misspelt `rule` or a bad pattern
- `repokit size` lists the files over the limit in the whole repo, and `repokit size 400` the ones that are close. With `limits: {enforce: true}` the gate fails for a long file that the branch made longer. `repokit status` says that the limit counts lines of code
- `swallowed-errors` reads Rust: a statement that drops a `Result` with no comment, as in `let _ = save();`
- `elsewhere` in `.repokit.yml`: paths that the docs name and that are not in this repo on purpose, so `repokit docs` and the gate do not look them up
- `repokit doctor --lint --strict` also fails for a kind of file that is only helpers and that no lint reads
- A Rust link that fails shows its error, and not the command of the linker, which is hundreds of files long
- `repokit docs` no longer takes `make -C <folder>` for a target, and `orphans` leaves `robots.txt` and the like in `docs/` alone
- `repokit gate` with nothing to review says so: `skip every rule`, and `NOTHING REVIEWED` when no check ran either. It printed `ok` for each rule and `PASS` in a main branch that it had not looked at
- `repokit gate --all` reads the whole repo and not a branch: long files, swallowed errors, scripts that stop by name, workflows and data files that were already there. It blocks nothing
- `repokit gate --json` and `repokit status --json`, for CI and for agents
- `ci-hardening`, a new note: an action of a third party that is not fixed to a commit, a new job with no `permissions:`, and the first one that runs pull requests on your own machine, also when it is an old job that moved there
- `swallowed-errors` sees the ways around it: `catch { return }`, `catch (e) { void e }`, `.catch(noop)`, `.catch(() => undefined)` when nobody takes the result, and `with suppress(Exception):` in Python. A comment on the line before, or on the same one, is a reason in every language
- `repokit run` names the checks that passed when another one fails
- A check with `npx` no longer downloads a package when the dependencies are not installed, in the root, in a workspace or in the folder that the check enters: `npx tsc` got one that is not TypeScript. `init` writes `npx --no-install`, or `bun run` in place of `bunx`
- `repokit feedback` works again after a block with a line of more than 1 MB, which made the whole list unreadable
- `repokit docs` leaves out paths that `.gitignore` takes, as `core/target` before a build, and links from `docs/RESEARCH/` to code that is gone
- `install.sh` on macOS accepted a download when `SHA256SUMS` had a line for it that could not be read: the `sha256sum` of the system only warns. It compares the checksum itself now. `repokit update` always did
- `install.sh` leaves the binary whole or as it was if something stops it, and `REPOKIT_VERSION=0.2.11` installs that version
- `repokit update` says when GitHub did not answer; it said that there was no release. `repokit help <command>` fails for one that does not exist, and the exit codes are in `repokit help`
- Secrets: a push and the gate read the message of a commit with no files too, as `git commit --allow-empty` makes

## 0.2.11 (2026-12-31)

What two reviews of the whole project found, and four notes:

- Secrets: a `gitleaks:allow` comment on the line no longer hides one. To let a false alarm through, its line goes in `.gitleaksignore`, which the gate shows
- Secrets: a git option no longer hides one. `git -c color.diff=always commit` changed the text that repokit reads, and the commit went through without a word. Nor does `git replace`, which showed the scan another commit than the one that the push sends
- Secrets: a push and the gate also read the commit messages. A `postgresql+asyncpg://` address with its password counts too
- Secrets: a push goes by what the repo it pushes to says that it has. It went by the copy that the clone keeps, so an old secret could go out without a word after `origin` changed from a private repo to a public one, or with a `pushurl`. It asks only for a new branch, or when some of the commits look as if they were there: about half a second
- `lowered-bar` compares a limit with a vague name, as in `max` or `limit`, only in files that configure checks, and leaves out versions. It blocked an upgrade of `express-rate-limit`, a `mem_limit` and a `max_tokens`
- `lowered-bar` names a test that gets a name no test has, and an `only` list that is gone. An added line that starts with `++` no longer hides the ones after it. The gate lists what `allow` covers, not only how many
- Guard: it stops `gh pr close --delete-branch`, an exported `GIT_CONFIG_GLOBAL` before a commit, `--config-env=core.hooksPath=...`, `git config rename-section` on the hooks, and `git restore ./`
- `janitor`: when no pull request has the commits of a branch, it says how many of their titles are in the main branch, and in which pull requests. It also lists the branches left on GitHub whose pull request is merged, for a person to delete
- The agent no longer reads the text of a config that does not load: a new clone could talk to it that way. `npm test || true` does not count as a check that passed
- `status` without a `.repokit.yml` says how to start
- A `pytest` failure says which test and why: `test_total: AssertionError: assert 5 == 6`. It gave only the type of the error, and counted warnings as errors. With `--tb=short`, for a test file that does not import, a doctest or a strict `xfail` that passes, it gave nothing. What a test prints no longer counts as an error
- A check that leaves something running in the background no longer holds the commit or the push until that ends
- `clean`, when it runs again, keeps the copy that the first run made of a file
- Built with Go 1.26 and newer versions of three libraries that read archives. The ones before had known flaws that a broken archive could reach

## 0.2.10 (2026-12-31)

What the first day of migrations found:

- A push of only `.md` files runs the checks that ask for docs in their `when`: `**`, `docs/**`, or one that names `.md` files. A check that reads the docs never ran on those pushes
- `init` and `prompt`: a `tsconfig.json` with `references` and code of its own gets `tsc --noEmit`. `tsc -b --noEmit` always failed there. A `package.json` with only a build gets that as its check, and `prompt` says when it found no linter
- `doctor --lint` tries alone what the first try did not reach, because `tsc && eslint` stops at the first error; takes out what the lint compiled from its files; and `repokit run`, the gate and the push wait until it ends, because its broken files made them fail
- `lowered-bar`: a `when` that now takes more files is not a weaker check, and one that may take fewer says so. It also sees a lint rule turned off when the config has several in one line
- `clean` in a worktree names the skills and agent files that git ignores and only the main clone has, when they still call flowkit

## 0.2.9 (2026-12-30)

- `lowered-bar` names again every test file that a branch deletes. In 0.2.8, one with a `test.each` could go away without a word if its assertions were new in another test file. And with fewer copies than losses, it names the file that lost most, whatever the names of the files

## 0.2.8 (2026-12-30)

- `lowered-bar` does not block a long file split in two: an assertion, a skipped test, an `any` or a suppression that leaves one file and is the same in another only moved. The note about fewer tests leaves out the files whose tests moved
- `docs`, `orphans` and the gate leave out what a generated file says when `.gitattributes` calls it `linguist-generated`: a digest of the repo gave false broken links and hid files nobody uses
- `orphans`: a Rust module that only a test declares, also with `#[path]`, is a test
- Guard: `kill -0` passes, also with a process found by name: it only asks if it is there. A second option or target still blocks

## 0.2.7 (2026-12-30)

- Secrets: the scan looks inside `.zip`, `.tar.gz` and other archives, and a note names the ones it could not read. One with a token used to be committed
  without a word.
- New note `data-files`, on commit and in the gate: a new archive, database file or backup, because what it holds does
  not show in a review. The gate also names one that a later commit takes out: a push sends it all the same. `repokit orphans` lists the ones already in git.
- The gate names the new files over 1 MB that it does not read until they are added to git. It said nothing.
- `only` looks at how a branch ends. It blocked a file that an early commit changed and a later one removed, and nothing in the branch could fix it.
- `parallel: [lint, test]` runs those checks at the same time. It needs `min_version: 0.2.7`.
- `repokit run` prints the time of each check, `repokit <command> --help` prints only that command, and a failure with one
  message more than three times says it once, with where.
- `repokit docs` looks for a path or a command also in the repos cloned inside a workspace root, and from one of them in the root, and knows paths
  written as an import, without the extension, and Go names such as `internal/job.Classify`.
- `repokit orphans` follows `@/types` and other aliases of one word, and Go packages made for tests.
- `repokit clean` keeps the blank lines and the comments of `lefthook.yml`, and names the ones about flowkit that it takes out; carries the commands of the
  preship config in a workspace root too; lets git see `.repokit.yml` when `.gitignore` ignores everything; removes `.workspace-allowed` or says who
  reads it; and names apart the scripts that fail without flowkit.
- `repokit janitor` knows a branch whose commits went into the main branch with the pull request of another one built on it.
- `clean` and the guard say not to follow lefthook when it proposes to unset the global `core.hooksPath`.

## 0.2.6 (2026-12-29)

- `repokit janitor` gives the same answer inside a git alias or a hook, where git points its variables at one
  worktree. It could miss staged files in a worktree whose folder is gone.
- A branch cannot turn `lowered-bar` off for itself: it could do so in `.repokit.yml` and pass `repokit gate` without a word. The end of an agent's turn says it too, also when the checks changed with it.
- `lowered-bar` and `swallowed-errors` also read the files that a `.gitattributes` calls binary.
- Secrets: `dpat_` tokens are known, and the guard uses the rules of `.gitleaks.toml` and of
  `~/.config/repokit/gitleaks.toml` when an agent writes a file, not only on commit. The gate names the lines a branch adds to `.gitleaksignore`.
- `repokit gate` says `PASS  the rules only: no check ran` when no command ran, also with an empty `checks:`.
- New notes in the gate: `stop-by-name`, for a script that stops processes by name or port, and `ci-timeout`, for
  a new CI job without a time limit. `off` takes both.
- A check with `heavy: true` waits for its turn: one at a time on the machine, in any repo or session.
- `repokit docs` puts first the paths and commands that are wrong in `CLAUDE.md` and `AGENTS.md`, and no longer says ok when there was nothing to look up.
- The guard no longer fails with "index out of range" on a command that goes on after a function that always exits, and reads
  what `caffeinate`, `stdbuf`, `gtimeout` and `doas` launch, and names `repokit janitor --apply` when it stops a `git branch -D`.

## 0.2.5 (2026-12-24)

- `repokit janitor` sorts the local branches and extra worktrees of a clone: already in the main branch, also
  after a squash if `gh` is logged in; could lose work, and why; in use. `--apply` deletes the branches in the
  first group, never a worktree, and writes down how to bring each one back. The guard names it when it stops a `git branch -D`.

## 0.2.4 (2026-12-23)

- A push stops when this clone has not approved the commands of `.repokit.yml`, or they changed: read them, run
  `repokit trust` and push again. It used to go out without the checks, with a warning. A commit still goes on.
- `repokit run` and `repokit gate` say when this clone has not approved them, and `repokit prompt` says when to run `repokit trust`.
- `repokit clean` names the files that still have a flowkit command, also once its hooks are gone, says what to use instead, and always copies the
  file size limit of the preship config.
- A new `.repokit.yml` tells an agent on a machine without repokit to ask the person to install it.
- `repokit orphans` knows the files that Go takes in with `go:embed`.
- `repokit doctor --lint` says that a second linter, such as shellcheck, has to be named `lint-<something>`.
- `repokit docs` says how many links, paths and commands it looked up.

## 0.2.3 (2026-12-23)

- A push says when uncommitted files were there for its checks: they read the folder, not the commits.
- `repokit doctor` proves that a push with a failing check is stopped, and `doctor --lint` also looks at the
  kinds of file that only live in `scripts/` or `tests/`, and says when the lint reads a JavaScript or
  TypeScript file and applies no rule to it.
- `repokit clean` says when the preship config still has the commands that moved to `.repokit.yml`.
- `repokit feedback` takes along what repokit had just stopped once, and not after the same command passed.
- `repokit update` leaves alone an agent whose guard a person took out.

## 0.2.2 (2026-12-23)

- `repokit prompt [folder]` replaces `repokit setup`, which still works. It prints the whole job for an agent
  that has not seen repokit: the goal for that repo, the steps, what not to touch and what to report.

## 0.2.1 (2026-12-22)

- `repokit feedback` is a thread now, and also takes `--skill <name>` for a skill. `reply` and `done` need
  a text, and the next session in the repo that reported it says there is an answer. A session in the repo
  that keeps repokit or the skill says how many are open.
- `repokit update` also brings the hooks of the agents up to date when a version has new ones. The daily update
  does not: Codex skips a hook that changed until a person approves it.
- Claude Code and Codex are told which checks a repo has when a session starts and after its context is
  compacted, and at the end of a turn, which ones have not passed on the code that changed or how a check got
  weaker. From 0.2.0, run `repokit install --agents` once more to get it; Codex asks for `/hooks` again. A project turns
  it off with `off: [agent-notes]`.
- The agent guard asks the person before a recursive `rm` of a whole repo, its `.git`, the home folder or
  anything outside the repo or workspace. It also stops `gh repo delete`, `gh pr merge --admin` and deleting
  a remote branch with `gh api`. In Claude Code, `REPOKIT_GUARD=off` now needs the person's yes too.
- The gate notes two more things: errors that a branch catches and says nothing about (`swallowed-errors`),
  and how many tests there are fewer than before it. Neither blocks. `AppTests/` and `LoginTests.swift` now
  count as tests, so deleting one blocks like in any other language.
- `repokit setup` says how to start with a lint that already fails: on new errors only.
- `repokit doctor --lint` also proves Go, Swift and shell. It runs `lint` and every `lint-...` check,
  proves each package that has its own `when`, and works with a lint that asks git for its files. A
  language that is a small part of the code, such as the two scripts of a web app, is only a note.
- `repokit docs` no longer fails on a command that is not in the repo: in a workspace it is almost
  always another repo's. It is a note now. The gate still says when a branch takes away a command that
  a doc uses, and no longer reports one that was never there.
- The gate also says when a branch takes away a file that a doc in a folder names from that folder.
- `repokit clean` removes the empty `.gitleaks-baseline.json` that flowkit wrote. One with reviewed
  findings stays, and `clean` says so.

## 0.2.0 (2026-12-22)

- `repokit setup` tells an agent everything it needs to write a good `.repokit.yml`, and a push from a
  repo without one says so once a day. Before, nothing said that no lint had run.
- `repokit init` finds projects in folders when the root has none.
- `repokit orphans` lists the files nobody names, imports or loads, and says how to decide on each one.
- `repokit docs` finds links and commands in the docs that are not there. The gate mentions both, only for
  what the branch touched.
- `repokit skills` checks that every agent on the machine can load its skills and that their clones are up
  to date; `--update` brings the latest.
- `repokit feedback "..."` writes down what repokit got wrong, on this machine only.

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
