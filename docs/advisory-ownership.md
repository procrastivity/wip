# Advisory Matter ownership

Ownership coordinates responsibility for a whole Matter and its descendants.
It is separate from lifecycle, dispatch execution and worktree attention. It is
not a Cloud lock: offline work and ordinary edits/sync remain available, and
older clients do not enforce it. There is no heartbeat or automatic expiry.

## Explicit actions

The new plumbing commands return JSON (also without `--json`):

```sh
wip plumbing dispatch location                 # inspect this store's location
wip plumbing dispatch location 'laptop'        # change only its display label
wip plumbing dispatch ownership MATTER         # claims, history, warnings
wip plumbing dispatch start MATTER             # take/reuse ownership, open dispatch
wip plumbing dispatch takeover MATTER --observed CLAIM1,CLAIM2
wip plumbing dispatch start MATTER --takeover CLAIM1,CLAIM2
wip plumbing dispatch release CLAIM
wip plumbing dispatch close --dispatch DISPATCH
wip plumbing dispatch close --dispatch DISPATCH --release
```

Start does not change lifecycle. A known different owner—even you at another
location—requires explicit takeover of the exact currently observed claim set.
If that set changes before the write, inspect again before retrying. Rejected
starts leave neither a new claim nor an open dispatch. Same-store starts reuse
one personal claim but still obey local Matter execution contention.

Ordinary completion, failure, reaping and dispatch close retain ownership.
`close --dispatch ... --release` names that dispatch's **original** claim; it
cannot release a successor, even if the cursor has moved. A repeated stale
release also cannot release a successor. Plain `dispatch close` still closes
the neutral refresh bracket, never inferring ownership from the cursor.

Two independent offline claims are both retained. Takeover supersedes exactly
the observed claims, not unseen late arrivals or concurrent resolutions. The
result may still be competing claims. Delivery order and timestamps do not
elect a winner. Existing dispatches warn and continue after competition,
release or takeover; nothing remotely pauses or discards their work.

## People, locations and attention

One continuing database is one location, with a stable opaque identity and a
persisted, initially hostname-derived label. Agents and worktrees using the
same database share it. Labels may duplicate; identity suffixes disambiguate.
Aliases and resettable per-Repo Cloud origins are not locations. Existing
database-path selection is unchanged.

Locally authored claims can be released offline before pairing. Across
locations, direct release requires retained authenticated attribution to the
same account on the same service. Another participant can explicitly take
over and then release their replacement claim, but cannot directly release
someone else's claim. Unverified names, labels or copied location IDs grant
no release permission. Account re-pairing does not reattribute old claims.
Cloud participation/admin policies are unchanged; client advisory checks do
not protect against malicious authorized writers.

`status` separates ownership from `Here` (this worktree's cursor) and plural
`Reported attention`. Each report identifies its location/clone/worktree;
moves and clears replace only that reporter's state. Ended, removed and
unresolved targets remain inspectable, not active. Receipt time in JSON is
when that change arrived, not evidence of online presence. A no-change sync
does not refresh it. Reports contain worktree names, not absolute paths.

## Exchange and recovery

Ownership, location labels and attention use existing exchange, with separate
portable command subjects so an older client can retain unknown facts without
stranding later ordinary lifecycle/content changes. Original source bytes and
authenticated receipts remain inspectable; upgrading can reconsider retained
coordination facts offline. An origin-reset alternate receipt is retained as
diagnostic evidence, not a rewritten original or a new ownership vote.

The existing local work-transfer archive is a content/lifecycle transfer, not
a full-store ownership/receipt backup. It does not carry these coordination
facts or confer authenticated personal attribution. Use ordinary exchange for
coordination and a full retained-store backup for sole-successor recovery.

Schema v17 is forward-only and uses the existing pre-migration backup path.
Older binaries refuse the migrated store. **Replacing the binary alone is not
rollback.** Before recovery, preserve newly authored history and referenced
blob sidecars; restore a coherent store/sidecar set rather than discarding new
work to open an older database.

A deliberate sole-successor move/restore preserves location identity. A fresh
empty database (including a fresh Orb store) gets a new identity. Raw concurrent
copies of a live store duplicate identity and reporter revisions: they are
**not safe forks**. Full live-store fork tooling is deferred; this feature
does not require hardware enrollment or online location registration.
