# What other tools teach

Studied on 2026-12-22 to decide what repokit takes next. The work that came out of it is in
[TASK_TODO](../TASK_TODO.md). Ideas only: no code was copied.

## Tools

| Tool | Read at | What it does | What we take |
|---|---|---|---|
| [code-quality](https://github.com/smixs/code-quality) | `0e160ea` | Tells an agent when it weakened the tests instead of fixing the code | Speak at the end of the turn, once per finding and only if the session touched the repo |
| [hk](https://github.com/jdx/hk) | `ed026d8` | Hooks and checks in parallel, installed once per machine | A stop hook that is silent where there is no config, never holds a turn twice and has a deadline; a baseline of old findings matched without line numbers |
| [cc-safety-net](https://github.com/kenryu42/cc-safety-net) | `01dd651` | Stops destructive commands in many agents | Say what to do next for each kind of block; write down the bypasses that are accepted, so nobody argues them twice |
| [probity](https://github.com/nizos/probity) | `a263924` | Rules on each action of the agent, some judged by a model | One adapter per agent, so a rule never reads an agent's own format |
| [agnix](https://github.com/agent-sh/agnix) | `4eb6d63` | Lints CLAUDE.md, AGENTS.md, SKILL.md and hooks | Use it in the skills repo, do not rebuild it |
| [qlty](https://github.com/qltysh/qlty) | README | Runs more than 70 linters | Report only what the change brought. Its license is not open source, so its code was not read |

destructive_command_guard was left out: its license forbids Anthropic's tools from analyzing it.

## Articles

- [Harness engineering, OpenAI](https://openai.com/index/harness-engineering/): a short AGENTS.md of about
  100 lines that works as a map; when a document is not enough, the rule becomes a check; the
  error message tells the agent how to fix it.
- [Engineering the harness, Thoughtworks](https://www.thoughtworks.com/en-us/insights/blog/architecture/engineering-the-harness-a-practical-pattern-for-reliable-coding-agents):
  one line when it passes, detail when it fails; every rule comes from a failure that happened, and
  old rules are removed.

## What our own work shows

Counts over the owner's machine: 5,505 agent transcripts of 60 days, subagents included, and 90
days of commits in 246 repos. They come from patterns, so read them as sizes, not as exact figures.

| Question | Result | Reading |
|---|---|---|
| Turns that edited code and ended with no check after the last edit | 147 of 1,547 (10%) | Real, and small enough for a note. Edits made through the shell are not counted |
| Active repos with a `.repokit.yml` | 2 of 114 | Nothing tells the agent that repokit exists |
| `gh repo delete`, `gh pr merge --admin` | 2 and 2 | Real uses that the guard does not see |
| `gh api` with DELETE | 29 in 8 sessions | Not read one by one. At least two deleted a remote branch, which the guard stops when it is `git push` |
| Paths given to a recursive `rm` | 8,828: 71% in temporary folders, 19% inside the repo or workspace, 6% outside, 3% with a variable nobody can read, 30 a whole repo, its `.git` or the home folder | Asking for the last group costs almost nothing. The 6% outside looked like 9 a day; the finished rule, which leaves out other machines, caches and paths it cannot read, asks about 2 a day |
| `REPOKIT_GUARD=off` written by an agent | 11 | Every sample was a test of repokit itself |
| Dropping or resetting a database | 204 | The samples were throwaway databases |
| `git checkout -- <file>` or `git restore <file>` | 686 in 92 sessions | Normal work |
| Merged changes that left fewer tests | 46 of 5,060 | The samples were refactors: useful to a reviewer, wrong as a block |
| Empty `catch` or `except: pass` added outside tests | 349 in 20 repos | Frequent |
| A strong assertion replaced by a weak one | 10 | The three we read were refactors |
| CLAUDE.md or AGENTS.md over 100 and over 200 lines | 30 and 8 of 104 | Work for a skill, not for a rule |

## Not taken, and why

- **A model that judges each edit** (probity): repokit checks what needs no AI.
- **Linters, complexity, coverage and mutants of our own** (code-quality, qlty): each project already
  chooses its tools and repokit runs them.
- **An MCP server and a dashboard** (hk, cc-safety-net): the terminal already reaches every agent.
- **Blocking database drops or `git checkout -- <file>`**: the counts above say it would stop normal work.
- **A rule for weaker assertions**: too few cases, and the ones we read were fine.
