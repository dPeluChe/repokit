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
account.

**Go, with gitleaks inside.** A hook runs on every commit, so it has to start in milliseconds, and
gitleaks as a library leaves one file to install. gitleaks counts config extensions in a global
variable, so a second config in the same process loses the default rules: each extra config runs
in a process of its own.

**Git with its default output.** gitleaks reads the text of `git diff`. With `color.ui = always` or
`diff.noprefix` it finds nothing and says nothing, so repokit sets the format for every git it
starts.

**Commands of a clone are not trusted.** The hooks are global and `.repokit.yml` comes with the
repo: without `repokit trust`, cloning a repo and committing in it would run its author's
commands. The mark lives in the clone's own git config, which a repo cannot ship.

**The commit is fast, the gate is complete.** On commit there are rules and notes, in well under a
second. The gate runs everything and shows every problem in one run. Rules on secrets look at commits;
`lowered-bar` and the checks also see what is not committed yet.

**The scan fails closed, the guard fails open.** If the secret scan cannot finish, the commit
stops. If the agent guard cannot read a call, the agent keeps working and sees the error: the
hooks are still behind it.
