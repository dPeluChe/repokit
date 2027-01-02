# Rules

| Rule | When | What it does | `off` |
|---|---|---|---|
| `secrets` | commit, push, gate, agent writes | Blocks | Never |
| `env-files` | commit, push, gate, agent writes | Blocks `.env` and `.env.*`, in any case, except `.example`, `.ejemplo`, `.sample`, `.template` and `.dist` | Yes |
| `only` | commit, push, gate | Blocks a file outside the list in `.repokit.yml`. On push and in the gate, only if the file is still there at the end of the branch | Remove the list |
| `trust` | commit: note. Push, gate, `run`: blocks | The commands of `.repokit.yml` this change needs were not approved in this clone, or they changed. Read them, then `repokit trust`, or `--yes` to run them once. Not in CI | Never |
| `agent-signature` | commit | Takes "Co-Authored-By: Claude" and the like out of the message | Yes |
| `lowered-bar` | commit: note. Gate: blocks | See below | Yes, or `allow` |
| `file-size` | commit, gate | Note: this change made a file longer than `limits.file_lines`. Not for a generated one: by its name (`*.gen.ts`, `*.pb.go`) or by what its first 15 lines say (`This file was automatically generated`, `DO NOT EDIT`) | Yes |
| `default-branch` | commit | Note: you are committing on the main branch of a published repo | Yes |
| `lockfile` | commit | Note: a new linter version can leave files out | Yes |
| `docs` | push | Note: code changed and no `.md` did | Yes |
| `done-tasks` | push, once a day | Note: finished tasks still in `docs/TASK_TODO.md` | Yes |
| `doc-links` | gate | Note: what this branch broke in a doc: a link that now points at nothing, or a path or command it took away | Yes |
| `orphans` | gate | Note: a file that nobody uses, new or in use before this branch | Yes |
| `swallowed-errors` | gate | Note: this branch adds a `catch` or `except` that says nothing. See below | Yes |
| `stop-by-name` | gate | Note: this branch adds to a script a `pkill`, a `killall`, or a `kill` of whatever has a port: it can stop the work of another session | Yes |
| `ci-timeout` | gate | Note: a new job in `.github/workflows/` has no `timeout-minutes`, so one that hangs runs for up to 6 hours | Yes |
| `ci-hardening` | gate | Note: what this branch lets into CI. See below | Yes |
| `data-files` | commit, gate | Note: a new archive, database file or backup. See below | Yes |
| `agent-notes` | agent session | Note: which checks there are, and which ones a turn left without passing | Yes |

A note never stops anything, unless the repo lists its rule in [`block`](CONFIG.md): then it fails the gate, and is still a note on commit. During a merge there are no notes.

Every rule of the gate looks at what the branch changes, except `doc-links` and `orphans`, which read the whole repo and
name only what the branch broke. So in the main branch there is nothing to review: the gate says `skip every rule`,
and ends in `NOTHING REVIEWED` when no check ran either. `repokit gate --all` reads every file of the repo with
`file-size`, `swallowed-errors`, `stop-by-name`, `ci-timeout`, `ci-hardening` and `data-files`. It lists what was already
there and never fails. Secrets and `lowered-bar` need a branch to compare.

A push looks at every commit that remote does not have, so a secret that was committed and deleted
later is still found: it would stay in the history. In a merge, only what you wrote to resolve it
counts, not what the other branch brought. A push and the gate also read the commit messages, not those of tags.

For a new branch, and when some of the commits look as if they were there, repokit asks the server which branches it
has. What the server already has is not judged again, also when the same push takes it out of a branch: a secret there is
already out, and only a new one in its place helps. With no answer from the server, every commit is judged.

## Archives and backups

The secret scan opens `.zip`, `.tar`, `.gz`, `.bz2`, `.xz` and `.zst`, also an archive inside another one, and
names what it finds as `export.zip!/users/a.txt`. A note says when it could not read all of one: it is broken, has a
password, is a `.7z` or a `.rar`, is over 50 MB, or holds too much (64 MB of text in all the archives of a commit).
With Git LFS it only sees the pointer, and says nothing. A file with another name, such as a backup with no
ending, is opened when its first bytes are those of one of them. A text with a stray zero byte, which git takes for a binary,
is read too. It reads no other binary file and no text in UTF-16, and gives no note either: a `.pdf`, a `.docx` or a `.jar` goes by.

## Files full of hashes

In the files below, the scan looks only for keys with a shape of their own, such as `ghp_...`, `tfp_...` or a private key. It leaves out the rules that go by a word like
`token` next to a long text, because there a hash looks the same:

- lockfiles of npm, pnpm, yarn, Deno, pip, Poetry, Cargo and Gradle, `go.mod` and `go.sum`
- `.svg` and the other image and font formats
- `node_modules/`, `bower_components/`, `vendor/` of Go and Ruby, the packages of a Python environment
- copies of jQuery, Bootstrap, Angular, Plotly and Swagger UI, `gradlew` and `mvnw`

`.envrc` is not one of the `env-files`, because most only load a tool and the team shares them. The scan reads it, but a password
in it that looks like a common word goes in: keep those in a `.env` that it loads.

It does not read a `gitleaks.toml`, which lists examples of what to let through.

A secret is not the only thing a backup can hold, and no rule can tell the data of real people from sample data.
So `data-files` names each new archive, database file (`.sqlite`, `.db`, `.rdb`, `.dump`), `.sql` that
`pg_dump` or `mysqldump` wrote with rows, and data file in a folder called `backups`, `dumps` or
`respaldos`. It leaves out tests, fixtures and `vendor/`. The gate looks at each commit of the branch, so it also
names one that a later commit takes out. A rule in `.gitignore` does not take out a file that git already has, and the line
of that file says so. `repokit orphans` lists the ones that git already has.

Taking one out of the branch is not enough when it had real data: it stays in the history, and GitHub keeps the
commits of a pull request even after a force push. Ask GitHub Support to remove them.

## lowered-bar

An agent under pressure makes the check pass instead of fixing the code. This rule reads the diff
for the ways that happens:

| Kind | Example |
|---|---|
| `suppression` | `eslint-disable`, `@ts-ignore`, `# noqa`, `//nolint`, `#[allow(...)]` with no reason. With a reason on the same line it is listed for the reviewer and does not block |
| `any` | The type `any` in TypeScript. In a file that declares or imports something called `any`, `key: any` is that value |
| `test-skipped`, `test-deleted`, `assertions-lost` | `.skip`, a test file deleted or renamed so that nothing runs it, three or more assertions fewer in one. Assertions that move to another test do not count, nor one copy in each test of what goes to a file that they share, as `tests/common/mod.rs`: with no test in it, nor the name of one |
| `threshold` | Coverage or complexity, in any config; a `max` or a `limit` only in a file that configures checks, not in a `compose.yml`. Never the version of a dependency |
| `rule-weakened`, `loosened` | A lint rule from `error` to `warn` or `off`; `strict: false` |
| `gate-softened` | `continue-on-error: true`, `npm test \|\| true`, `--max-warnings 0` removed, hooks skipped in a script |
| `config` | A check removed, changed or no longer run, a rule turned off, an `only` list gone or a label added to `ci.runners`, in `.repokit.yml` itself |

What only moves to another file, as when a long one is split, does not count: a line that leaves one file has to be
new in another, once for each time. When there are fewer copies than losses, the file that lost most is the one
named. It compares text, so a line rewritten on the way counts, and `t.Fatal(err)`
is the same line in any test. A test file that goes away whole is always named, also when its tests moved: the
rule cannot tell every way to declare a test, such as `test.each`.

A check in `.repokit.yml` can take more files in its `when`: that is no finding when it is plain, as from `src/ui/**` to
`src/**`, or one more name inside `{a,b}`. Any other change of it is for a person to read.

When it is right, say so in the config with an end date: see `allow` in [CONFIG.md](CONFIG.md).
Its `rule` is one of these kinds, or `lowered-bar` for all of them; the gate names an entry that covers nothing.

A branch cannot turn this rule off for itself: it is still reviewed, and turning it off is one of the
findings. The gate lists each `allow` that the branch adds and what it covers, so the reviewer sees what the branch let through.
It blocks a new one that is for every file (`**`) or for longer than a year. Attributes such as `*.ts binary` in `.gitattributes` hide nothing from it.

Deleting the config of a linter or a CI workflow does not count: moving to another tool looks the same, and
no project has lost a check that way yet.

The commit, the push and the gate name the lines that were added to `.gitleaksignore`, because each one tells the secret scan to look
away. They do not block: a person has to agree, and no config can say who did. The gate also adds up the tests of the whole branch and notes when there are fewer than before, and in
which files. That does not block: joining tests is a normal refactor. It counts them in JavaScript,
TypeScript, Python, Go, Rust, Swift, Java, Kotlin, C# and Bats.

## swallowed-errors

An empty `catch {}` or `.catch(() => {})`, and in Python an `except:` or `except Exception:` with only a
`pass`, or a `with suppress(Exception):`. The ways around it count too: `catch { return }`, `catch (e) { void e }`,
`.catch(noop)` with an empty `noop` in the same file, and `await save().catch(() => undefined)` when nobody takes the result.
In `const user = await load().catch(() => null)` the code can look at the answer, so it does not count; nor does a
`return undefined` in a function that returns something else. In Rust, a `Result` that is dropped: `let _ = save();`, `save().ok();`, `if let Err(e) = save() {}` or
an arm `Err(_) => {}`. With `?`, `unwrap` or `expect` at the end it is not dropped. An error nobody hears about is
found later, by a user. Handle it, report it, or write in a comment inside why it can be ignored: the comment is enough for the rule. It leaves out tests, compiled files,
browser storage, cleaning up (`unlink`, `close`, `kill`, `remove_file`), a value sent to a
channel that nobody may be listening to, and code that only moved. The comment can also be on the line or on the one before.

## ci-hardening

Things in `.github/workflows/` that a branch can add without anybody seeing them:

- **An action of a third party by a tag or a branch**, as in `someone/deploy@v2`. Whoever controls that repo can move the
  name to other code, and it runs with the secrets of the job. Use the commit, and say the version in a comment: `someone/deploy@<sha> # v2`.
  The ones of `actions/`, `github/` and the owner of this repo are left out, so an `ok` here does not say that they are
  pinned. If your team pins those too, check it by hand: `grep -rnE 'uses: (actions|github)/' .github | grep -vE '@[0-9a-f]{40}'`.
- **A new job with no `permissions:`**, in it or in the workflow. Its token can do what the setting of the repo says, which can
  be to write. Start with `contents: read`.
- **The first job that runs pull requests on a `self-hosted` machine.** In a public repo anybody can open one, so a private
  one gets no note. CI says which it is; on your machine it asks `gh`, and the note says so when it could not tell.
- **A job on a runner that is not yours**, only in a repo with `ci.runners`: a new job, or one that moves, whose `runs-on` has
  none of those labels. An expression such as `${{ matrix.os }}` is not judged.

With actions fixed to a commit, something has to say that there is a newer one: Dependabot and Renovate do.

## Orphans

`repokit orphans` starts at the files something loads by its name: the entry of each project, config
files, routes, workflows, READMEs. From there it follows imports, links, `mod`, `url()`, scripts and
names built from parts, and the aliases `@/`, `~/` and `$lib/`. What it never reaches goes in the list, from the surest reason to the weakest:

| Group | What it means |
|---|---|
| Nobody names them | No file has its name |
| Code that only a test or a doc names | The code is alive only for its test |
| Only another file of this list names them | It goes when that one goes |
| Something reads or describes their whole folder | Data or content that may be read without its name |

A list of tasks (`TASK_*.md`) names code that is to go, so a name in it does not count. Its links to a doc do.

Markdown in a `docs/` folder goes apart, one line for each folder, because people may read it with no link to it. The gate
still names one that a branch adds or leaves with no link.

It reads names and does not run the project, so it can be wrong both ways. The list is for a person or
an agent to decide on, and the command never fails. Go is judged by package, with what it takes in with
`go:embed`; one that only the tests of others import is in use when its name says so, such as `testdb` or `mocks`. And Swift and Kotlin by the
types they declare. In Rust, the modules a test declares are tests, except inside an inline `mod x { }`. Java, C#, Ruby, PHP and other languages that load whole folders are counted and not
judged. A file that only something outside the repo loads goes in [`keep`](CONFIG.md).

A command that the text denies, as in "Sin `npm run seed`" or "do not run `make x`", is not looked up.

`repokit docs` does not look up a path that `.gitignore` takes, such as `core/target`: it is right in a clone that has not
built it. In `docs/RESEARCH/`, a link to code that is gone does not count, because a study cites it as it was that day.

A generated file that quotes the repo, such as a digest for agents, would give broken links and make every
file look used. Say so in `.gitattributes` with `docs/DIGEST.md linguist-generated`: `docs`, `orphans`, `size` and
the gate leave out what it says, and GitHub folds it in a PR. Only a `.gitattributes` of the repo counts, and for the gate only once
it is committed: what is on your machine alone, as in `.git/info/attributes`, would hide a file with no line in the PR.

## What the agent is told

`repokit install --agents` also makes repokit speak to Claude Code and Codex, in repos with a
`.repokit.yml` that this clone trusts:

- **When a session starts, and again after its context is compacted:** which checks there are, to run
  `repokit run` after a change and `repokit gate` before a PR. In a workspace, each repo says it the first
  time the agent acts in it.
- **When a turn ends:** if the agent changed code, or docs that a check reads, the checks of commit and push that have not passed on
  it, and any way in which the turn made a check weaker. The agent reads it and goes on, once per turn.

It never runs a check by itself. A check counts when it passed on the same content, with `repokit run` or
with the project's own command. Before a pipe or a `;`, as in `npm test | tail`, what counts is how the whole command
ended, so a failure can pass for a pass until the push or the gate runs it. Changes to `.md` files that no check [asks for](CONFIG.md), commits that came from a
remote and turns that wait for a subagent say nothing. What it needs to compare stays in the cache folder of the machine for a week.

## The agent guard

In the same two agents, the guard reads each command before it runs. It reads it as
bash or zsh does, also an option cut short such as `--del`, so a word inside a commit message or a heredoc does not count. It stops:

- **Going around the hooks:** `--no-verify`, `commit -n`, `LEFTHOOK=0`, `HUSKY=0`, changing
  `core.hooksPath`, the `hook.*` settings or `include.path`, a commit or push with another
  `GIT_CONFIG_GLOBAL`, `GIT_CONFIG_SYSTEM`, `XDG_CONFIG_HOME` or `HOME`, also exported before it or with `env -i` (a shell variable that is not exported does not reach git, and passes),
  `repokit uninstall`, `gh pr merge --admin`.
- **Losing work:** force push (`--force-with-lease` passes), deleting a remote branch (with
  `gh api` or `gh pr close --delete-branch` too), `gh repo delete`,
  `reset --hard`, `clean -f`, `branch -D`, `checkout .`, `restore .`, forced checkout,
  `stash drop`, `worktree remove --force`, `update-ref -d`, history rewrites.
- **Reaching what is not yours:** `pkill`, `killall`, `kill` with a list found by name or port or
  with the PID `-1`, `docker prune` without `--filter label=` (`until=` is enough for images with no name), `docker compose down -v`.
- **Writing** a secret or a `.env` file.

**It asks the person** before a recursive `rm` of a whole repo or its `.git`, a folder with
repos inside, the folder the session works in, the home folder, or anything outside that repo
or workspace. Temporary folders, caches and what is inside the repo go without a question. It
follows `cd`, variables, loops, conditions and functions of the same command, and where a command
may be in two folders it looks at both. `find` with `-delete` or `-exec rm` counts as an `rm` of what its folders
have inside. When only the first part of a path is known, as in `~/x/$(date)`, that part decides. A command that
nests or repeats too much to read it all asks too.

It also asks before `repokit trust` and `repokit clean --machine --apply`: those are the yes of a person. If the same command also has something the guard stops, it stops.

It looks behind what launches another command here (`sudo`, `env`, `timeout`, `xargs`, `bash -c` and the like), not
behind what runs it somewhere else, such as `ssh` or `docker exec`. Nor does it stop `fuser -k` or `kill-port`: in a
script, the `stop-by-name` note names them.
It reads the tools that run a command or write a file: `Bash`, `Edit`, `Write`, `MultiEdit` and `NotebookEdit`
in Claude Code, `Bash` and `apply_patch` in Codex. A command sent through another tool, such as an MCP server, is not seen.

A shell that reads a pipe, as in `echo git push -f | sh`, runs what the command before it says with `echo`, `printf`
or `cat <<EOF`. It cannot know what any other command prints or reads, so an `rm` passes when its path starts with any of these: a
variable set somewhere else or with `read` or `printf -v`, the output of `$(...)`, names that reach `xargs`
through a pipe. Nor does it follow `break 2`, another `IFS`, arrays, `${x/a/b}`, `$0`, `set -`, or
a `pushd` without a folder or inside a condition. It takes it that a `cd` works unless an `||`
follows.

In Claude Code the question is its own permission prompt, in auto mode too. Codex has no such
prompt, and a session that skips permissions would not stop for it: there the command is
blocked, and the person runs it in a terminal of their own if it has to run.

Other commands that lose work or reach too far, and pass: `rsync --delete`, `mv` over something or to `/dev/null`,
`git rm -rf`, `git checkout -- *`, `git gc --prune=now`, `git reflog expire`, a git alias that forces a push,
`docker rm -f $(docker ps -aq)`, `tmux kill-server`, `kill` of a process group (`kill 0`, `kill -- -123`), a link made with GNU's `ln -t`, and a command in text that another one runs (`su -c`, `echo ... | bash`).
Two more pass on purpose: `GIT_CONFIG_NOSYSTEM`, because the hooks are in the global config, and `repokit janitor --apply`,
which deletes only what it proved merged.

It does not stop an agent from reading a secret, and it is a guardrail, not a sandbox: a script
can still do any of this. When a person approves the exact command in Claude Code, it runs with
`REPOKIT_GUARD=off` right in front of it, not at the start of a longer line, and
that shows the person one more prompt, with the rule it goes past. In Codex and in a session that skips permissions nobody
would see that prompt, so it does not count there: the agent would approve itself. A person who wants a whole session without the
guard starts the agent with `REPOKIT_GUARD=off` in its environment.
