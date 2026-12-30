---
title: Local database snapshot
---

# Local database snapshot

A local dump lets you create a new SuperPlane environment without owner
setup, organization setup, or GitHub connection.

Complete those steps once in the UI. Then save a dump of `superplane_dev`.
Restore that dump when you start a new local environment.

Use this path when a script or agent creates local environments.

`make db.snapshot` and `make db.restore` use this worktree's Compose stack.
Postgres in that stack is `db:5432`. `PUBLIC_API_PORT` in `.env` is the UI
port.

## Save a dump

1. Complete owner, organization, GitHub, and workspace setup in the UI.
2. Run `make db.snapshot`. SuperPlane writes the database to
   `.local/superplane_dev.dump` and the uploaded files to
   `.local/superplane_dev.blobs.tar.gz`.
3. Run `make db.snapshot` again after later setup changes you want to keep.
   SuperPlane keeps the last seven snapshots in `.local/snapshots/`.
4. Do not commit `.local/`. The dump is local only and can contain
   credentials.

## Restore a dump

If the new environment is a different worktree, copy
`.local/superplane_dev.dump` and `.local/superplane_dev.blobs.tar.gz` into
that worktree first.

1. Run `make db.restore`. SuperPlane loads the dump, puts back the uploaded
   files, and applies pending migrations.
2. If `make dev.server` is already running, restart it.

To restore an older snapshot, name its dump file:

```sh
make db.restore DUMP_PATH=.local/snapshots/superplane_dev-20260131T120000Z.dump
```

Restore replaces `superplane_dev` only. It does not change `superplane_test`.
If the dump is damaged, restore stops and `superplane_dev` keeps its data.
Files that are newer than the snapshot stay on the disk.

## Limits

The snapshot includes uploaded files only when they are on the local disk
(`BLOB_STORAGE_PROVIDER=filesystem`). It does not include runner logs of
active runs. GitHub App credentials can live in the dump (`installation_github_apps`) or in `.env`.
Environment values win.

## Multiple local instances

Run `make db.snapshot` and `make db.restore` in the worktree that serves the
UI you use. See [Running Multiple Local Instances](multi-instance-dev.md).
