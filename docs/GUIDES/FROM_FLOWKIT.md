# Leaving flowkit

repokit and flowkit can live together, so there is no rush and no order between repos. In a repo
that still has flowkit, repokit checks secrets, `.env` files and signatures, and prints no notes.

1. **The machine, once:** install repokit, then `repokit install --agents`. In Claude Code the
   guard takes the place of flowkit's two; `settings.json.before-repokit` is the copy.
2. **Which repos are left:** `repokit repos ~/code`.
3. **Each repo, in a branch:** tell its agent "run `repokit prompt .` and do what it says", or do it
   by hand: `repokit clean` shows the changes, `repokit clean --apply` makes
   them. Then `repokit run`, commit and open the PR. It is the last PR about hooks: from here on,
   nothing in the repo follows a version.
4. **The machine, at the end:** when no repo needs lefthook from the global hooks,
   `repokit clean --machine`, and again with `--apply`.

What `clean` does in a repo:

- Writes `.repokit.yml` from the `## preship config` block in `CLAUDE.md` or `AGENTS.md`
  (`required_proofs` become checks with `when`, `loc_limit` becomes `limits.file_lines`), from
  `.floor-guard-allow`, or from the repo's scripts.
- Takes flowkit out of `lefthook.yml`, with the comments about it, which it names, and keeps the project's own jobs. If none is left, it
  removes the file and lefthook's stubs. What git does not have a copy of goes to
  `.git/repokit/flowkit/`.
- Removes `.gitleaks-baseline.json` when it is empty and only docs name it.
- Turns a workspace root with a `lock-root` job into `only`. `WORKSPACE_INDEX=1` is no longer
  needed: the files on the list can be committed and the rest cannot. It removes `.workspace-allowed`, unless
  something else reads it: then it names what does, because the two lists say the same. It does not look in files that git
  ignores, except the ones of agents and the hooks of git.
- Adds `!.repokit.yml` to a `.gitignore` that ignores everything except a list.
- Names the scripts that run a flowkit command or name lefthook: change them in the same PR, because they can fail once
  the hooks are out. Apart, the docs that name a command, also the skills in `.claude/` that git ignores.

On a branch that still has `lefthook.yml`, lefthook can say to run
`git config --unset-all --global core.hooksPath`. Do not: it turns off the hooks of every repo that is still on
flowkit. Step 4 does it.

What to use in place of each command:

| flowkit | Now |
|---|---|
| `gate` | `repokit gate`. Change it first: without the commands of the preship config, `flowkit gate` passes and runs none of them |
| `ci` | The [workflow in CONFIG.md](CONFIG.md), to copy: repokit writes none |
| `floor-guard` | The rule `lowered-bar` of `repokit gate` |
| `loc-health` | The rule `file-size`, only for files that grow in a commit or a branch. Nothing lists the long files that were already there |
| `hooks`, `upgrade` | Nothing in the repo: `repokit install` and `repokit update`, once per machine. For `hooks --verify`, `repokit doctor` |
| `unhook` | `repokit clean --apply`, which takes flowkit out of the repo |
| `harness` | `repokit install --agents` |
| `check`, `prune` | `repokit skills` says which skills an agent cannot load; it removes no links |
| `workspace`, `workspace-health` | [`only`](CONFIG.md) in `.repokit.yml` keeps other files out of the root. Nothing starts or audits a workspace |
| `docs-health` | `repokit docs`. It does not look for docs that git ignores |
| `lint-health` | `--canary` is `repokit doctor --lint`. Nothing audits the `eslint-disable` and the rules turned off that were already there; `lowered-bar` stops a new one without a reason, and a rule turned off |
| `changelog --branch` | A check of the project, below. repokit has no rule for it: few projects keep fragments |
| `janitor` | `repokit janitor`. `--apply` also deletes the branches that are already in the main branch. It lists the merged branches left on GitHub and never deletes them. It takes no `--base`. It shows the size of Docker and build folders, not the free disk |
| `screen-map`, `design-health`, `seo-live`, `ios-compare` and every `-scan` | Nothing in repokit. flowkit is frozen, but these still work where it is installed |

A check that asks for a changelog fragment, or for a commit that says `Changelog: none`:

```yaml
checks:
  changelog:
    when: "{cmd,internal}/**"   # what your users notice
    run: |
      git diff --name-only --diff-filter=A origin/main...HEAD -- changelog.d | grep -q . ||
      git log --format=%B origin/main..HEAD | grep -q '^Changelog: none' ||
      { echo 'commit a file in changelog.d/, or a message with the line "Changelog: none"'; exit 1; }
```

It leaves the `preship config` block where it is. The preship skill takes the commands from
`.repokit.yml` and only the rest, such as `merge_policy`, from the block.
