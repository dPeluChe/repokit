# Field notes

What repokit got wrong in real repos, and how each case ended. Most of these came back in another shape. This is
history: what it does today is in [RULES](../GUIDES/RULES.md) and [CONFIG](../GUIDES/CONFIG.md). The number is the one
of `repokit feedback show <number>`, on the machine that keeps the whole thread.

## What keeps failing

- **A name is not always written as a path.** Most false alarms of `docs` and `orphans` were a file that something
  does use, by an alias, a package, an attribute or the repo next door. Before a new report, look for the ways that
  language names a file.
- **Judge how the branch ends.** A rule that reads one commit or one file alone blocks work that is right as a whole,
  and then nothing in the branch can fix it.
- **Say what was not looked at.** An `ok` that skipped something reads as a pass. Several notes are only that.
- **Leaving another tool is more than its config.** What stayed behind was in scripts, comments, ignore files and skills.
- **Two rules can ask for opposite things.** Try a new one on a change that another rule asks for.

## Commit, push and gate

| Note | What failed | How it ended |
|---|---|---|
| 7 | A push was stopped by a lint error in a file nobody had committed | 0.2.3 names the uncommitted files. It still checks the folder: a clean copy of the commit would have no `node_modules`. So a broken commit whose fix is not committed can pass, and that line is the warning |
| 9 | A push that only changed config ran every check | On purpose: it proves that the commands of a new config work. For the rest there is `when` |
| 13 | After an edit to `.repokit.yml` a push went out with no check run, and exit 0 | 0.2.4 stops the push until a person reads the commands and runs `repokit trust` |
| 56 | Adopting repokit in a workspace was one switch, read, trust and switch back for each repo | `trust --repos` shows what waits in every repo, in its worktrees and in the branches not merged yet, and one command approves what was shown |
| 57 | The push of the branch that adds `.repokit.yml` stops, and an agent could only leave it there: the message did not say what to read nor where | It names the file, the folder and the command for the person |
| 20 | A token inside a `.zip` was committed, and a database export stayed in git for weeks without a word | 0.2.7 looks inside archives, and `data-files` names each new archive, database or backup |
| 21 | `run` gave only the total time, so nobody could tell which check was slow | 0.2.7 prints the time of each one |
| 30 | The gate ran four slow checks one after another: five minutes instead of one | 0.2.7 has `parallel`. It is not the default: two checks that build in the same folder break each other |
| 32 | `only` blocked files that the branch deletes, because an earlier commit had edited them | 0.2.7 looks at how the branch ends. The first cause given, deleted files, was not the real one |
| 37 | A service that was off gave 102 equal errors, and the cause was hard to see | 0.2.7 says once a message that comes more than three times, with how many |
| 42 | `lowered-bar` blocked the split of a long test file, which is what `file-size` asks for | 0.2.8 pairs what left one file with what is new in another, also for `any`, suppressions and skipped tests. After taking files out with `git commit --amend` it can still name them on commit, as a note: git does not tell a hook that it is an amend. 0.2.8 also said nothing of a deleted test file whose assertions were in another one, and lost the cases of a `test.each`: 0.2.9 names it again |
| 48 | A check that reads the docs never ran on a push of only `.md` files, whatever its `when` said | 0.2.10 runs it when the `when` names docs or is `**`. Not for `web/**`: real configs use it for the code of a folder, and a README there would start its lint |
| 50 | A lint rule turned off was not seen in a config written in one line | 0.2.10 reads every rule of a line. One per line was seen since the start |
| 51 | One more file in the `when` of a check was reported as a weaker check | 0.2.10 leaves out what is plainly wider, and says when it is the `when` that changed. The note on commit no longer promises that the gate will fail: it compares with the main branch |
| Review | A `gitleaks:allow` comment, which nobody had to approve, hid a token from commit, push and gate | 0.2.11 ignores that comment |
| Review | A commit message had the output of a command pasted in it, with a token, and the repo was public | 0.2.11 reads the messages of what a push sends |
| Review | A dependency with "limit" in its name, `mem_limit` and `max_tokens` were a lowered threshold. In six months of real repos, all 28 of these were false alarms | 0.2.11 compares a vague name only in the files that configure checks |
| Review | `git -c color.diff=always commit` hid a secret: what `-c` sets wins over the format that repokit asks git for | 0.2.11 sets its format after what `-c` gives |
| Review | With `git replace`, the scan read a clean commit and the push sent the one with the token | 0.2.11 reads the real commits, with no replacements and no grafts |
| Review | `origin` went from a private repo to a public one, and the push trusted the branches of the first: an old token went out | 0.2.11 asks the repo it pushes to |
| Review | A `pytest` failure lost its reason: the agent read `AssertionError` and nothing more. One in the short format, which import and syntax errors always have, was not read at all, nor a doctest or a strict `xfail` | 0.2.11 gives a failure for every heading, with the test and the reason, also when it does not know the format. A test compares what it reads with the list that `pytest` gives at the end |
| Review | A check that left a server running held the push until somebody stopped it | 0.2.11 waits two seconds for its output and goes on |
| Review | In a main branch the gate printed `ok` for every rule and ended in `PASS`, and it had looked at nothing | 0.2.12 says `skip every rule` and `NOTHING REVIEWED`, and `gate --all` reads the whole repo |
| Review | When one check failed, `run` did not name the ones that passed, so people ran them all again | 0.2.12 names them |
| Review | `npx tsc` in a clone with nothing installed ran a package from the network that is not TypeScript | 0.2.12 tells npm not to install while a check runs there, and `init` writes `--no-install` |
| Review | A new workflow with somebody else's action by its tag, no `permissions:` and pull requests on an own machine gave one note, about the time limit | 0.2.12 has `ci-hardening`. In 239 local repos, 114 had at least one of them |
| Review | `swallowed-errors` missed the ways around it, such as `catch { return }` and `.catch(() => undefined)` | 0.2.12 sees them. `.catch(() => null)` counts only when nobody takes the result: as a value it is an answer |
| Review | The message of a commit with no files was not read for secrets | 0.2.12 reads it in the push and in the gate |
| Issue 68 | `run` and `gate` ran the commands of a clone that nobody had approved, and said so after | 0.2.15 shows them and stops; `--yes` runs them once |
| Issue 69 | A branch could let itself go past `lowered-bar` with an `allow` of its own for `**` until 2099 | 0.2.15 lists each new `allow`, and blocks the ones for every file or for longer than a year. Blocking every new one would leave no way to accept one |
| Issues 70, 77 | A key in an `.svg`, a lockfile or an archive with another name went by with an `ok` | 0.2.15 reads them. `.envrc` is still free to go in: most only load a tool, and the scan reads it |
| Issue 71 | Only the gate said that a line was added to `.gitleaksignore` | 0.2.15 says it in the commit and in the push too |
| 63 | `heavy` did not wait in CI, and a self-hosted runner in the Mac of the team built at the same time as everybody | It waits when `RUNNER_ENVIRONMENT` is `self-hosted`. The other CI has a machine for each job |
| 64 | Agents run `xcodebuild` or `cargo test` by hand, and a Makefile does too: none of them waited, and a project wrote its own script for that | `repokit turn -- <command>` takes the same turn. Low priority is a command in front (`taskpolicy -c utility`), not an option of repokit |
| Issue 81 | Repos that wanted a note to stop a merge wrote their own script next to the gate; only `file-size` could | 0.2.15 has `block` |
| Issue 82 | A new job on a runner that the team does not use passed the gate, and was seen by eye or not at all | 0.2.15 has `ci.runners` |

## docs

| Note | What failed | How it ended |
|---|---|---|
| 1 | A command that the text says is of another project | Since 0.2.1 a command that is not here is a note, not a failure |
| 19 | It said only that every link was there, not how much it had looked at | 0.2.4 counts links, paths and commands |
| 26, 36 | In a workspace, every note was false: the paths were in the repos cloned inside, or in the root above | 0.2.7 looks in both. A repo cloned beside it does not count: two projects with a `src/index.ts` say nothing about each other |
| 29 | An import path, written without its extension | 0.2.7 tries the extensions for paths written as code. A markdown link still needs it: on GitHub it is a 404 |
| 35 | A Go package with a name in it, as in `job.Classify`, was read as a file | 0.2.7 looks for the package and the name in it |
| 41 | A generated digest that quotes other docs gave 17 broken links | 0.2.8 leaves out what `.gitattributes` calls `linguist-generated` |
| Review | `docs` failed for a study that cites code as it was that day, and named `core/target` in a clone that had not built it | 0.2.12 leaves both out. A link from a study to another doc still counts |

## orphans

| Note | What failed | How it ended |
|---|---|---|
| 14 | A page that Go takes in with `go:embed` | 0.2.4 counts it as used |
| 28 | A folder imported through an alias of one word, `@/types` | 0.2.7 follows it in the closest project, also to its index |
| 34 | A Go package that only tests import | 0.2.7: in use when its name says it is for tests, and with another name it is listed as code that only tests use |
| 40 | A Rust file that a test loads with `#[path]` | 0.2.8: what a test declares is a test. A module inside an inline `mod x { }` is not followed: none in 3,253 real declarations |
| Issue 83 | Of 16 files in the list of a workspace, 3 were dead code and 10 were research notes | 0.2.15 puts the markdown of `docs/` apart, one line for each folder |

## Leaving flowkit

| Note | What failed | How it ended |
|---|---|---|
| 2 | An empty `.gitleaks-baseline.json` stayed behind | 0.2.1 removes it |
| 8 | The commands lived in two places, `.repokit.yml` and the preship config, and could drift | 0.2.3 says which one counts and what to take out |
| 16 | The file size limit was not carried over | 0.2.4 always writes it, also when it is the default |
| 17, 24 | Scripts and skills that still called flowkit: a skill said PASS with no lint run, and `make setup` broke | 0.2.4 names every file with a flowkit command, and 0.2.7 names apart the scripts that fail without it |
| 18 | A changelog check that still needed flowkit | No rule for it: few projects keep fragments. [FROM_FLOWKIT](../GUIDES/FROM_FLOWKIT.md) has a check to copy |
| 23 | Git ignored the new `.repokit.yml`, because `.gitignore` ignored everything | 0.2.7 adds the exception |
| 25 | It left a comment about a job that was gone, and ate blank lines | 0.2.7 edits `lefthook.yml` by lines, and prints the comments it takes out |
| 27 | A root ended with two lists of allowed paths | 0.2.7 removes the old one, or says who still reads it |
| 31 | lefthook says to unset `core.hooksPath`, which turns the hooks off for the whole machine | The text is lefthook's. Since 0.2.7 `clean` and the guard say not to follow it |
| 33 | In a workspace root the commands were not carried over, and the gate ran nothing | 0.2.7 carries them |
| 43 | It proposed `tsc -b --noEmit` for a `tsconfig.json` with `references` and code of its own: it always fails there | 0.2.10 keeps it for the ones that only point to others. Of 39 real ones with `references`, 14 were of the first kind |
| 44 | A `package.json` with only a build was "no known project" | 0.2.10 proposes the build, and says that there is no linter |
| 46 | In a worktree, `clean` did not see a skill that git ignores, and its `flowkit gate` kept passing with nothing run | 0.2.10 looks in the main clone too, and says that the pull request cannot change it |

## Guard and janitor

| Note | What failed | How it ended |
|---|---|---|
| 10 | `git branch -D` is blocked also for a branch the agent has just made | On purpose: the guard cannot know that nobody needs it. The message says that `git switch --detach` needs no branch, and `repokit doctor` proves that a failing check stops a push |
| 38 | `janitor` said that a branch had commits nowhere else, and they had gone in with the pull request of a branch built on it | 0.2.7 looks at the commits of the merged pull request. They have to be in the clone |
| 39 | `kill -0`, which only asks if a process is there, was blocked | 0.2.8 lets it pass with one target. A second option or target still blocks |
| 52 | `gh pr close --delete-branch` passed, and it deletes a branch that nobody merged | 0.2.11 stops it, as `git push --delete` |
| 53 | A branch whose work went in through several other pull requests looked as if nothing had landed | 0.2.11 says how many of its titles are in the main branch. It stays in Decide: a title proves nothing |
| 54 | Nothing looked at the merged branches left on GitHub | 0.2.11 lists them with the command. `--apply` still deletes only in the clone |
| #58 | In a workspace of five repos, `janitor` saw the branches and none of the disk: 2.9 GB in one build folder, 741 MB in Docker, 558 MB in the temporary folder of an agent | It lists the three with their size and the command, and `--repos` adds up a workspace. A volume with a hash for a name comes from a container with no named volume, and it says which one |
| Report | A squash or a rebased copy of a branch was in the main branch, and `janitor` said "commits in no PR and not in main" | It compares the files of the branch with the ones of each commit in the main branch. When that commit is older than the branch it proves nothing: it was the branch that took the files of main. In 423 branches of real repos, none was older. In 27 the branch also had files back as they were: those stay with the person, with the name of one |
| 60 | Folders in `.claude/worktrees` that git had forgotten were in no list | It lists them with their size. Only an empty one comes with the command: git cannot tell what was changed in the others |
| Issues 72, 73, 75, 76 | A review of the guard found forms that got past it: a syntax error at the end, another `HOME`, `$(...)` at the end of a path, a link made in the same command | 0.2.15 reads them. Over 106,000 real commands of agents it stops or asks in 73 more, and 58 of those are an agent running `repokit trust`, as `repokit prompt` told them to: now the person sees the question |
| Issue 92 | `git push --del`, `rm --rec` and other options cut short did what the guard stops when they are whole | 0.2.15 reads every long option of git and `rm` as they do, and the ones of `env` and `ln` that matter here |
| Issue 93 | Where nobody is asked (Codex, a session that skips permissions), the block itself told the agent how to go past it, and the next try passed | In 0.2.15 `REPOKIT_GUARD=off` in front of a command counts only where a person sees the question |

## doctor, update, help and feedback

| Note | What failed | How it ended |
|---|---|---|
| 3 | `update` put the guard back in an agent where somebody had removed it | 0.2.3 refreshes only the agents that still have it |
| 4 | Going back to 0.2.0 leaves hooks that it does not understand | Not changed: since 0.2.1 it ignores the events it does not know |
| 5 | A skills clone with no remote whose folder is renamed loses its notices | Not changed: it has not happened |
| 6, 12 | `doctor --lint` said nothing about the `.mjs` files that no lint read | 0.2.3 tries them too, and says when the lint reads a file and applies no rule |
| 11 | Every note carried the last block, also when it had nothing to do with it | 0.2.3 attaches it to one note, and not after that command passed |
| 15 | `doctor --lint` said that `.sh` had no lint, with a shellcheck check called `scripts` | It only tries `lint` and the checks that start with `lint-`. 0.2.4 says so |
| 22 | `repokit <command> --help` printed the help of everything | 0.2.7 prints that command only |
| 45 | A lint that ran at the same time as `doctor --lint` failed on its broken files | 0.2.10 makes the checks of repokit wait, and says it when it starts. A copy of the folder would have no `node_modules` |
| 47 | `doctor --lint` said that `.js` had no lint, and the lint had stopped before, at the broken `.ts` | 0.2.10 tries alone each kind that the first try did not name |
| 59 | `doctor --lint` said that `.ts` had no lint, and nothing of the `typecheck` that does stop a broken one | It says so, and does not suggest to rename it. It still fails: most repos have both, and a lint whose globs miss `.ts` would pass |
| 61 | `doctor --lint` printed nothing for `.js`: the only one was in `public/`, written by hand for customers, and no lint read it | It says that it did not try them, with the name of one. It plants nothing there: most of what is in `public/` is a copy or a build |
| 49 | A lint that compiles left its copy of the broken files, ignored by git, and the next lint failed on them | 0.2.10 takes out every file with that name that was not there before |
| 55 | `status` in a repo with no `.repokit.yml` did not say how to start | 0.2.11 names `repokit prompt` |
| Review | One blocked command with a line of 2 MB made `feedback list` fail for good | 0.2.12 reads lines of any length, and cuts what it attaches |
| Review | `update` said that there was no release when GitHub answered with its limit of requests | 0.2.12 says what it answered |
| Review | The new test of `install.sh` passed on one Mac and failed in CI: the `sha256sum` that macOS brings exits with 0 for a line that it cannot read | 0.2.12 compares the checksum itself, and the test also runs with only the tools of the system |
| 62 | Of 39 repos on a Mac, 3 had `heavy: true`: nothing proposed it, and the load went over 70 on 10 cores | `init`, `clean` and `prompt` write it for the commands that compile, and `status` names the ones without it. Test suites that do not compile are left out: most end in seconds and would wait for a build of minutes |
| 65 | In the apps of Xcode `prompt` said "No linter found" beside a `make lint`, wrote the same build twice and put it on push | It reads the Makefile. What compiles never goes on push by itself |
| Issue 85 | `file-size` asked to split the route tree that a router writes | 0.2.15 leaves out generated files, by their name or by what their first lines say |
| Issue 95 | The docs of a workspace name `make check` of its other repos, and a clone of only the root gave a note for each one | 0.2.15 takes commands in `elsewhere` |
| Issue 96 | `doctor` in a clone only to read mixed what fails in the machine with what fails in the repo | 0.2.15 prints them apart |
| Issue 97 | A linter that was not installed looked like a red lint, because `make` hides the 127 | 0.2.15 names the tool. The logs stay in the git folder: git does not see them, and the checks write more than that |
| Issue 98 | `file-size` counted the types that a tool writes from an API, with no mark in their text | 0.2.15 reads `linguist-generated`. There is no `exclude` of our own: GitHub reads that one too |
| Issue 100 | `repokit size` listed `LICENSE`, and each review had to explain it | 0.2.15 knows those texts by their name. Any other file with no extension still counts: `PKGBUILD` and `bin/deploy` are code |
| Issue 101 | "Sin `npm run seed`" in a README gave a missing command | 0.2.15 reads the words right before it |
| Issue 102 | A private repo got the note of public ones about its own runners, and nothing said how to see the other 17 lines of a rule | 0.2.15 asks who sees the repo, and names `--json` |
| Issue 103 | A doc that only `TASK_TODO.md` links was an orphan. The links of `docs/README.md` did count | 0.2.15 follows the links of a list of tasks to docs, and still no name in its text |
| Issue 105 | `ok ci-hardening` read as "every action is pinned" in a repo with `actions/checkout` by a tag | The guide says that it leaves those out, and how to list them |
| Issue 106 | A Convex module that only an e2e script calls, as `"module:function"`, was an orphan | 0.2.15 reads that form |
| Issue 107 | A folder of backups went into `.gitignore` and its files stayed in git. The note did not say why it came back | 0.2.15 says it in the line of the file |
| Note 66 | A list in the `files` of an `allow` failed with a type of Go in the message, and nothing on the machine showed the shape of an entry | 0.2.15 says it in the words of the file, and the gate shows one |
| Note 67 | An API described with schemas had one called `any`, and each `detail: any` blocked the gate | 0.2.15 looks whether the file has its own `any` |
| Note 68 | `file-size` asked to split two long tests. Their setup went to one shared file, and the second copy counted as 5 assertions lost in each | 0.2.15 takes one copy in each test as moved there |
| Issues 74, 78, 79, 80 | A review of the install, the update and the deletes, with no case in a real repo | 0.2.15: provenance in each release, https only, no tag from outside `main`, no write through a link. Left as it was: `janitor --apply` and its window of milliseconds, because git does not delete a branch that somebody has open, which is where a new commit would land |
