# Design

## Why it exists

flowkit, the tool before this one, pinned a version of the hooks in each repo. About 430 lines
protected the code and 2,500 distributed, versioned, updated and verified those 430. Every fix
needed a PR per repo, so most repos stayed on old versions. repokit keeps the 430 and removes the
need for the rest.

## Decisions

**Config hooks, not `core.hooksPath`.** Since git 2.54 a hook can be declared in the config
(`hook.<name>.command` and `.event`). Those run in every repo, before and next to the repo's own
hooks, also when it sets `core.hooksPath` or uses husky. A global `core.hooksPath` turns off
every repo's own hooks, and flowkit needed a wrapper to call them again.

**No version in the repo.** The risk is that a bad release reaches every machine. The answers:
an update is applied only if its checksum matches and the new binary runs, a project can turn a
rule off, and marking an older GitHub release as "latest" takes every machine back to it. The
checksum comes from the same place as the binary: it catches a broken download, not a stolen
account. Each release also has a provenance that GitHub signs: `gh attestation verify <file> -R dPeluChe/repokit` says
which workflow and commit made it. `repokit update` does not check it: that needs `gh`, or a second copy of Sigstore inside.

**Go, with gitleaks inside.** A hook runs on every commit, so it has to start in milliseconds, and
gitleaks as a library leaves one file to install. gitleaks counts config extensions in a global
variable, so a second config in the same process loses the default rules: each extra config runs
in a process of its own.

**repokit reads the diff, gitleaks only judges the text.** The git reader of gitleaks stops without
an error at any warning git prints, at a color, or at a file marked `binary` in `.gitattributes`.
repokit sets git's output format, reads attributes from an empty tree and counts the lines of each
hunk, so a diff it cannot read is an error and not a clean result.

**A merge is judged by its resolution.** What came from the other branch is already published, and
the person merging cannot fix it. The scan of a merge is `--remerge-diff` on push and, on commit,
what neither parent has. A push is compared only with the remote it goes to: what a private remote
has can still be new to a public one.

**Commands of a clone are not trusted.** The hooks are global and `.repokit.yml` comes with the
repo: without `repokit trust`, cloning a repo and committing in it would run its author's
commands. The mark lives in the clone's own git config, which a repo cannot ship, and it is a hash
of the commands: if a pull changes them, they wait for a new `repokit trust`. Meanwhile a push stops:
it used to go out with a warning, and nobody saw that the lint had not run. `run`, `gate` and `doctor --lint` stop too:
to review the branch of somebody else with the gate was to run their code. `--yes` runs them once. What they start inherits it, for every command of that config and in that clone only,
so that a check can call `repokit run` for another one. There is no question on
the terminal, because an agent can have one and never answer. CI runs them: it is there for that, in a machine of its own. `trust --repos` approves many at once
only with the code of the list that it printed, so what a person read is what is approved. It does not see a
change inside what they call, such as a script in `package.json`.

**Orphans are a list, not a rule.** No reading of names can prove that a file is useless, and a file
deleted by mistake costs more than one that stays. The command shows why each one is there and how to
check it, and the gate compares the repo with how it was at the fork, so it only mentions what the
branch itself left without use. When in doubt a file counts as used: a list with false alarms is a list
nobody reads.

**Feedback is a thread, and it stays on the machine.** `repokit feedback` writes a local file, because
this repo is public and the text comes from private ones. Whoever reports something is usually an agent
whose session ends minutes later, so the answer waits for the next session in that clone, and new feedback
waits for the next session in the repo that keeps the tool or the skill. That notice gives numbers and
never the text, which another repo wrote. Closing one asks for a sentence: a report nobody answers is the
last one that person writes. Teammates on other machines use the issues of the repo.

**Janitor deletes only what it can prove.** A branch merged with a squash looks unmerged to git, so branches
pile up by the hundred, and the guard stops an agent that tries `git branch -D`. `repokit janitor` asks GitHub:
a branch is done when its commits are in the main branch, or in the last commit of a pull request that was
merged into it. Without an answer from GitHub the second does not count. Every doubt goes to the person, with
its reason. `--apply` deletes only those branches, only in this clone, and first writes the line that brings
each one back. A worktree it only names, because its folder can hold files that git does not have. The branches
left on GitHub it only names too, with the same proof: they are not of this clone alone. It does not call one
done while git is in the middle of a rebase or a bisect there, or while it holds changes that `git status` does
not show.

**The same files prove how a branch ended, not what it went through.** A branch is also done when a newer commit of the
main branch has exactly its files, and no file that it changed is back as it was before. What its own commits replaced on
the way goes with it, as in any squash. That includes work it wrote and then covered with the version of somebody else,
when that version reached the main branch later: from the files alone nobody can tell it from a second draft. We accept
it because the branch itself chose its last version, and the line that brings it back is written first.

**What is outside git, janitor only lists.** A volume has no undo, so each one comes with its command and a person runs it.
Docker belongs to a repo when compose started it from a folder of the clone or of its worktrees. The same name from another
folder is a clue and goes in a group of its own: agents start compose from a copy of the repo. What another repo started is
never shown, whatever its name. A volume with a name is a clue at most: its labels have no folder, and two projects with one
name share it, so to use it is not to own it. Something with no project and no container has no owner that anybody can prove, and it says
so. Of what git ignores, only folders that a build makes again are listed: a local database is ignored too. Build cache and
images are shared by every project of the machine, and it does not touch or count them.

**Skills are read, not managed.** `repokit skills` reads the agents' folders and only
`--update` changes something: a fast-forward of the main branch, and links for the skills that came
with it. It never moves a clone from the branch somebody is working on.

**The commit is fast, the gate is complete.** On commit there are rules and notes, in well under a
second. The gate runs everything and shows every problem in one run. It
also looks at what is not committed yet, except new files over 1 MB.

**A pass is remembered for reminders, never to skip a check.** `repokit run` writes down the tree of the
files it ran on, new ones included, so the agent is not asked again after committing the same content. A
push that skipped a check for that reason would save seconds and could lie: file modes, line endings,
filters, submodules and ignored files change what a command reads without changing the tree. The tree is
built with a copy of the index and a temporary object folder, so nothing is written in the repo.

**Reminders only talk.** An agent forgets a rule it read an hour ago, and what it reads at the end of a
turn it still follows. A reminder that repeats itself is ignored, so it speaks once per turn, only after a
change to code, and any error inside it is silence. The names of the checks are shown only in a clone somebody
trusted: they are text from the repo, and the agent would read them as instructions.

**The guard asks, it does not forbid, when the folder is the question.** Agents delete build folders and
temporary files all day, and a guard that stops that gets turned off. So a recursive `rm` is judged by
where it lands: inside the repo or workspace, a temporary folder or a cache it passes, and anywhere else
the person decides. To know where it lands, the guard follows the command as the shell would: folders,
variables, functions. What it cannot know, such as a path that another command prints, passes, and
[RULES.md](../GUIDES/RULES.md) lists those cases. Codex has no question to ask, so there it blocks.

**Linters keep their own debt.** ESLint and golangci-lint already fail on new errors only. A baseline in
repokit would be a second copy of that, matched worse, so `repokit prompt` says how to use theirs.

**The scan fails closed, the guard fails open.** If the secret scan cannot finish, the commit
stops. If the agent guard cannot read a call, the agent keeps working and sees the error: the
hooks are still behind it.
