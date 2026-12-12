# Recover a local Wip store

Back up **before** changing or cleaning a store. A `wip.db.bak-*` file is for
immediate migration rollback while the original sibling `blobs/` is intact.
Keeping that file longer does not preserve spilled content. Sync, selected
[offline transfers](local-transfer.md) and Server backups cover different data.

## Capture a frozen store

Stop all writers, including agents, sync and `wip plumbing clean`, until backup
finishes. Use the actual database path, normally under `$XDG_DATA_HOME/wip/<host>`
(`~/.local/share/wip/<host>` by default), or your `WIP_DB_PATH` override. Both
commands require explicit paths. Use trusted private parent directories and new
output names outside the input directory. Example paths:

```sh
wip plumbing recovery backup --source-db /data/wip/host/wip.db --out /backups/before-upgrade
wip plumbing recovery restore --snapshot /backups/before-upgrade --out /recovery/trial
```

Backup copies the database, committed WAL if present and all regular sibling
blob files, including orphans. It checks for changes during capture, checks
SQLite integrity and folds the WAL into a standalone `wip.db` on a private
copy. It checks every `content.blob_ref` against the recorded byte length and
SHA-256. Missing or corrupt spills fail capture. Change detection cannot replace
stopping writers. Allow space for both the raw copy and normalized database.

## Keep or retire the directory as a unit

Retain `wip.db`, `blobs/` when present and `wip-recovery-v1.sha256` together.
Keep a separate protected copy off the original disk. The checksum detects
accidental changes, not malicious replacement. The snapshot is private but
unencrypted. It includes every Repo, local history, bindings and pending work
in this database, not external credentials, checkout files or tool settings.

Never open the retained database as a working store or run cleanup on it.
Live `clean` can reap its own stale orphans without inspecting snapshots.
Snapshots have independent file copies and never expire automatically. When
you no longer need one, delete its whole directory. Keep an older verified
generation until you have tested its replacement. Discard interrupted outputs
and retry with a fresh name; neither command overwrites an existing directory.

## Verify in isolation

Restore checks the copied database and blob set against the retained checksum
before publishing the working `wip.db`. It never installs over the active store.
Point `WIP_DB_PATH` only at the new copy and inspect it offline, for example:

```sh
WIP_DB_PATH=/recovery/trial/wip.db wip status --all
```

Check known work and spilled findings before switching stores. Normal opening
may migrate the working copy. Review restored host paths, bindings and queued
effects before resuming agents, tracker delivery or sync. Do not operate two
copies as the same active host.
