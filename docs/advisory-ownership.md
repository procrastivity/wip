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

## Attention reports

An attention report is the latest cursor state of one location, clone and
worktree. A newer report from the same worktree replaces only that row.
Reports contain worktree names, not absolute paths. Two writes send a report:

- a cursor move: `next --set`, `next --clear`, and the cursor clear that
  `clone prune` does;
- a bare `wip plumbing refresh` that opens a new dispatch. With no cursor row
  in this worktree, it sets the cursor to the unfinished Matter whose locator
  is the worktree's name, if one exists. With a cursor, it re-sends that
  cursor's report at the next revision. A cursor cleared with `next --clear`
  stays cleared. `refresh <locator>` never changes attention.

`status` gives each row a class when it reads; nothing stores the class. The
first rule that matches wins:

| Class | Rule | Default `status` |
|---|---|---|
| `here` | this worktree | the `Here:` line |
| `ended` | cursor cleared, or target sealed, canceled or removed | hidden, counted |
| `unresolved` | target unknown to this store | hidden, counted |
| `gone` | a worktree of this location that git no longer has | a warning |
| `stale` | report more than 7 days old | hidden, counted |
| `awaiting-gates` | target Done, not sealed | shown, with its pending gates |
| `active` | target planned or in progress | shown |

Report age comes from the report's own time: the ULID time of the report
event's subject, which a synced copy keeps. The 7-day age-out is computed at
read time, so a newer report resets the age and the row shows again. Each
dispatch-opening refresh re-sends the report, so long-running work does not
age out. Receipt time (`received_at` in JSON) is when the change arrived
here, not evidence of online presence; a no-change sync does not refresh it.

Each top-level in-progress line names who attends it: this worktree, `active`
or `awaiting-gates` rows whose target is that node or a descendant, and open
Matter dispatches (`dispatch start`) on this host. With none, the line says
`nobody attending`. A row on such a line leaves the `Reported attention` block.
The footer counts the hidden rows, for example
`… 1 ended attention report — wip status --full`. Two warnings name a fix: a
live worktree whose cursor is on finished work, and a deleted worktree whose
cursor is on unfinished work. `status --full` lists every row with its class, state and
age; `--json` keeps every row with `class`, `reported_at` and `age_seconds`,
and adds `attending` to each in-progress node.

```
local repo 01M9GVS4R5N5WVWX9K6A7XTHSF
  Here: main → delta
  warning: widget-gone: worktree deleted with unfinished work (gamma) — wip plumbing clone prune

in progress:
  alpha                    matter · widget-step
  beta                     matter · beta
  gamma                    matter · nobody attending
  delta                    matter · cursor · main (here)
  alpha · step-01          step
```

Repo-scoped `status` checks the rows of this location against
`git worktree list` and treats a deleted worktree as `gone`. It writes
nothing; when git cannot answer, no row is gone. Host-wide `status` does not
run git. `wip plumbing clone prune` records the deletion: in one commit it
detaches each linked worktree of this clone that git no longer has and clears
its cursor. It never detaches the main worktree, refuses when git cannot
answer, and does nothing on a second run; `--dry-run` writes nothing. The
detach stays local, because tier rows never travel. The cleared report
travels, so a peer sees the row as `ended`. `wip doctor` reports
`advisory.prunable-worktree` for each worktree that prune would change.
`wip init` in a git worktree that reuses a detached name re-attaches the same
row.

After prune, an `ended` row of a detached worktree leaves the default view
and its footer. `--full` marks it `detached`. An `ended` row whose worktree
git lost before prune ran shows `worktree deleted` instead:

```
  Reported attention (not live activity):
    main @ laptop [de77af24] · here · reported → delta · just now
    widget-step @ laptop [de77af24] · active · reported → alpha · step-01 · just now
    beta @ laptop [de77af24] · active · reported → beta · just now
    widget-gone @ laptop [de77af24] · ended · cleared · detached · just now
```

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
Older binaries refuse the migrated store. Schema v19 (worktree detach) is
forward-only in the same way. **Replacing the binary alone is not
rollback.** Before recovery, preserve newly authored history and referenced
blob sidecars; restore a coherent store/sidecar set rather than discarding new
work to open an older database.

A deliberate sole-successor move/restore preserves location identity. A fresh
empty database (including a fresh Orb store) gets a new identity. Raw concurrent
copies of a live store duplicate identity and reporter revisions: they are
**not safe forks**. Full live-store fork tooling is deferred; this feature
does not require hardware enrollment or online location registration.
