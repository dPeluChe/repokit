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
- Takes flowkit out of `lefthook.yml` and keeps the project's own jobs. If none is left, it
  removes the file and lefthook's stubs. What git does not have a copy of goes to
  `.git/repokit/flowkit/`.
- Removes `.gitleaks-baseline.json` when it is empty and only docs name it.
- Turns a workspace root with a `lock-root` job into `only`. `WORKSPACE_INDEX=1` is no longer
  needed: the files on the list can be committed and the rest cannot.

It leaves the `preship config` block where it is. The preship skill takes the commands from
`.repokit.yml` and only the rest, such as `merge_policy`, from the block.
