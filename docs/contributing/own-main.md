# The main branch of this fork

This repository is a fork. Its `main` branch is our own version of SuperPlane:
the original project and our changes. The original project is the Git remote
`upstream` (`superplanehq/superplane`).

## Rules

1. Changes go one way, from the original project to us. Never push to
   `upstream`. Never open a pull request on the original project.
2. Take in the changes of the original project. Before you start new work,
   run `git fetch upstream main` and look for new commits with
   `git log --oneline refs/heads/main..upstream/main`. If there are new
   commits, merge them first.
3. Merge. Do not rebase `main`, and do not push it with force.
4. Keep the behavior of both sides in a conflict. If both sides solve the same
   problem, prefer the solution of the original project and keep our additions.
   This makes the next merge easier.
5. Make each change on its own branch. Move it to `main` when the tests pass.

## How to take in the changes

1. Make sure that no agent is at work and that there are no open changes.
2. Merge `upstream/main` on a separate branch in a separate Git worktree. The
   app reloads each change in the main checkout, so a conflict there stops it.
3. Run the build, the tests, and the repository checks on the merged version.
4. Make a backup of the database.
5. Move `main` to the merged version. Run `make dev.up`, `make dev.setup`, and
   `make dev.server`.
6. Reset the built-in automations that the installation settings show as
   changed.
7. Push `main` to `origin`, which is our fork.

If there are no conflicts, `make update` does the backup, the merge, and the
restart. It does not run the tests, and it does not push.
