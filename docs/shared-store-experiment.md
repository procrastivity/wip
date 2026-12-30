# Bounded shared-store source/effect experiment

The opt-in experiment demonstrates compatible offline starts against the real
store and projectors while the normal CLI remains independent of a companion.
Its extensions below add bounded Laravel transport and explicit CLI pairing.
It is not production sync, a daemon, or permission to use real data.

The [concurrent-edit qualification](concurrent-edit-qualification.md) separates
sequential amendments, independent same-node edits and locator boundaries. Its
dual-backend client cases extend the Server-owned conformance suite rather than
introducing another transport harness or changing conflict policy.

Run the disposable Hybrid/Fluke scenarios from the repository root:

```sh
nix develop --command go test -tags sharedstoreexperiment ./internal/store -run 'SharedStore|IndependentlyOpened' -count=1 -v
```

The implementation is now available in ordinary builds for `plumbing sync`;
the larger disposable-fixture acceptance suites still require that test tag.
`EnableSharedStoreExperiment` explicitly creates seven lab tables and source
immutability triggers. Normal `Open`, schema versions, and migrations do not
create or consult them. The default CLI binary built by the tests has no tag.
Tests use temporary Git checkouts and databases, real CLI subprocesses, ordinary
`writesurface.Start`, native transactions, event stamping, and native projectors.
No provider is approved or flushed by the experiment.

## Original activity and native effects have separate identities

`ExperimentExport(host, correlation)` reads a complete committed command from a
transactional log snapshot. Its companion metadata includes the preceding
subject event ID, the original birth's parent, and pre-command ancestor event
references, derived from immutable history.
Export also records the locally supplied origin for each native event; later
exports cannot relabel it. Incoming claims never establish native provenance.
This is deliberately stronger/more conservative than a lifecycle-only baseline:
intervening content or other subject changes can leave the group unresolved.
Neither the current Transition payload nor its causation names that predecessor.

`ExperimentImport` retains original envelopes, IDs, source times, actor labels,
hosts, group/cause links, baseline evidence, disposition, and per-action effect
mappings. One short writer transaction classifies the whole group and records
all bookkeeping and necessary effects atomically. An exact retry returns the
durable outcome; reusing an already retained foreign source ID with changed data
fails. Native IDs are checked globally against untouched log evidence and the
locally recorded export origin before any coalescing or Repo mapping. A native-ID
collision (including an unverified origin) is retained separately as a conflict,
without reserving source/action IDs needed by a subsequent genuine self-echo.
Exact collision retries are inert. These decisions are inspectable through
`ExperimentActivities`; group-ID-only recheck/acknowledgement addresses canonical
sources, not colliding claims. Previously learned requirements are not repaired
automatically; prospective receiving-boundary preservation is described below.

A missing compatible start gets a fresh local ID and the fixed actor
`system:shared-store-experiment`. An equivalent start maps to the existing native
start, with no second transition. Cascade members can map to different existing
effects while only the missing child gets a new effect. Foreign causes are never
inserted into native event foreign keys. Integration effects cannot be exported
as new original actions. Native append/projection guards and local repeated-start
refusal are unchanged.

`ExperimentActivities` exposes retained source groups and local effect links.
`ExperimentActivitySnapshot` combines native originals and retained sources in a
single transactional snapshot. Original IDs deduplicate self echoes; independent
overlapping starts remain separate activities even when sharing one effect.
Original actors are attribution only. Native integration effects are excluded.
Entire separately retained collision groups are excluded from this combined
work/period view, including their non-native action IDs. They stay inspectable in
`ExperimentActivities` without replacing canonical native or foreign originals.
Ordinary canonical conflict activities remain visible. Even exact echoes cannot
fill unknown local attribution from an incoming claim.
Content IDs are also global: reuse is a retained conflict even when
the existing row belongs to another subject or is tombstoned. Accepted bytes remain
unchanged and unrelated later inbox records can still be processed.

## Historical gate closes can predate declaration backfills

Schema v13 synthesized `gate.declared` events from existing configuration rows.
Those events record the backfill time, not the original declaration time. Older
writers checked the gate name but recorded the subject's kind without requiring
the declaration's scale to match. Portable admission preserves that historical
close only when its payload scale matches the subject and retained declaration
evidence proves all of the following:

- The declaration is an origin `system:migration` event with no exemption snapshot.
- Its gate and scale match the receiver's declaration.
- It comes from the close's publisher and original Repo, mapped in the current
  receiving association to a declaration effect in this receiver Repo.
- The close's original event ID and timestamp both precede the backfill's.

This is source-attested compatibility evidence, not proof of the emitting binary.
A receiver's newer effect clock does not establish historical eligibility.
Missing or incompatible backfill evidence leaves scale disagreement a conflict;
ordinary declarations, other origins, and closes at or after the backfill do not
qualify. New local closes still require declaration-scale equality. Baseline,
Repo, subject-kind, identity and occupied-slot checks remain in force. This
exception does not apply to dismissals or exemption repairs and does not change
cancellation handling. No live conflict is automatically acknowledged or repaired.

`TestSharedStoreHistoricalGateClose` reconstructs dependencies in disposable
stores around the recorded August Step close, later Matter close and September
migration declaration from BDS-338. It retains their recorded envelopes and uses
fixture baselines, rather than claiming an exact replay of the full live store.
The migration regression separately runs the real v12-to-current migration with
both historical close scales and verifies that all projected rows survive.

## Receiving gate requirements preserves proven prior seals

Schema v18 adds local `gate.seal-observed` evidence and portable `gate.adopted`
facts. A newly received requirement preserves work proven sealed before its
receiving boundary. Done alone does not qualify. The original `gate.declared`
payload, including its exemption snapshot, is unchanged; different source scales
or snapshots still conflict rather than merge.

Explicit exchange opt-in starts observations once for each existing Repo, before
history is downloaded. Existing installations reconstruct pre-first-import seals
and later genuinely local seal transitions from retained history using a rolled
back projection replay. Later local finishes, closes, dismissals, and exemption
repairs record only actual transitions into sealed, including descendants sealed
by an enclosing gate close. Native birth or completion is not required. Imported
Done and imported offline snapshots do not themselves establish observations.
Existing declaration snapshots and portable adoption facts also prove prior
seals; current eligibility still requires all previously effective requirements
to be satisfied.

First knowledge is frozen in the same writer transaction as inbox receipt, even
if application is interrupted or the declaration waits for prerequisites. Direct
imports freeze it when retaining the source. Each adoption names the original
declaration ID and full snapshot, the observing store's local event-prefix
boundary, and exact sealed nodes with observation references. The event type
states the justification: sealed before receiving this requirement. References
are retained evidence in that origin's namespace, not foreign clocks or new
execution authority. Import validates declaration correspondence, snapshot, Repo,
and applicable own/enclosing scale; like native declaration snapshots, this is
source-attested evidence, not an independent cryptographic proof of a remote log.

Declarations learned in one command share a pre-activation boundary. Split
receipts preserve the same previously qualifying seals through explicit
exemptions. A sealed descendant can be exempt from a newly enclosing requirement
without exempting its unfinished ancestor or siblings. Declaration activation
and applicable exemptions project atomically. Rebuild reads the recorded facts;
it never recomputes eligibility. Empty adoption snapshots also persist, so
retries, restart, recheck, unpair, and association reset cannot widen them.
Removing a qualifying Step after receipt does not invalidate that frozen fact:
replay resolves its retained identity and scope without reopening the Step.
Incoming adoption claims still require live targets.

Seal observations remain local-only. Adoption facts propagate to fresh hosts,
which cannot manufacture prior seals merely by downloading Done before another
receipt. Both automatic evidence types remain in history and diagnostics but
do not count as reported work or create activity periods.

Already-known declarations are not a new adoption opportunity. No existing
incident is repaired automatically; a pre-policy pending declaration without a
recorded receipt boundary cannot acquire a fresh exemption on recheck. Missing
history that prevents observation reconstruction fails rather than granting an
unproven exemption. Owner-attested original-declaration-boundary repair is
unchanged and does not become receiving-adoption repair.
`wip plumbing gate repair` now takes a set of gates on one node. Gates in the
set do not block each other's repair. The set form does not add repair at the
receiving boundary for gates that arrived by sync before `gate.adopted`
existed.

Disposable coverage, without hosted data or credentials:

```sh
nix develop -c go test -tags sharedstoreexperiment ./internal/store -run '^(TestSharedStoreGateAdoption|TestGateAdoption)' -count=1 -v
```

## Explicit reconsideration is separate from delivery

`ExperimentRecheck(group)` evaluates the immutable retained group under the same
short writer reservation as classification, effects, mappings, current decision,
and decision history. Redelivery still returns the stored outcome. Already
integrated groups always reuse their mappings, even after later local work.

A child-only start can remain pending until a separate supported ancestor start
arrives. Source ancestor references resolve through retained source-to-local
mappings, not clocks or current InProgress alone. A delayed child also admits
later ancestor lifecycle commands from the same source when every intervening
portable event has a retained original linked to the preceding mapped event,
and those source commands follow the child's command in that source's monotonic
ID stream. This does not compare clocks or IDs across hosts. Receiver-local
edits, another origin's progress, and observations already stale when the child
was written remain conflicts. Missing correspondence stays pending; unsupported
content and policy conflicts cannot be forced through.

### A delayed start does not override another publisher's cancellation

BDS-337 retains the existing conflict when a delayed child's ancestor
observation predates an independently published Matter cancellation. The
same-publisher exception in BDS-336 does not establish ordering across
publishers or source Repos. A mapped predecessor proves which history the
cancellation observed; it does not prove that the other publisher authorized
the delayed child. Sorting their event IDs or timestamps cannot supply that
proof. No evaluator relaxation or automatic resolution is needed for this case.

For the historical `daemon-operation-parity-continuation/step-04` incident:

| Evidence | Original identity |
| --- | --- |
| Matter | `01M49F92K2656DXSV5SSXWMEPT` |
| Child start | `01M4VE7GKVQQ488NNPXE1S6EYK` |
| Child publisher | `477acf29-682b-438e-b4d5-0324e66dce13` |
| Child source Repo | `01KYTK9YMZVCHR3MJS9RKTGYRT` |
| Observed Matter event | `01M4VE7GJCV3JYZS6FNC1CZWC0` |
| Cancellation | `01M90PX3R0AVMC5PEA2A2ZM0TG` |
| Cancellation publisher | `eab84881-85f3-4550-9b49-91db66d51030` |
| Cancellation source Repo | `01M90PKBJ5WD6JACMT7EF80QM5` |
| Accepted cancellation effect | `01M9QVV8AES74YK5YDE48FJRVT` |

The intended outcome is **retain-conflict** for that start, with its 33
dependent groups still pending: one workplan, 31 findings and one finish.
The Matter stays Canceled and the affected child stays Planned. Those waiting
groups acquire no local effects or content; they are not silently discarded,
acknowledged, marked integrated or reissued under new identities. This policy
does not cancel descendants automatically or prohibit a different child command
that actually observed the accepted cancellation. It governs the retained
delayed observation, not all work beneath a Canceled Matter.

The December 14 disposable check used a copy of the pre-upgrade backup
(`ef9f154b1fd602d6b9523c95e79671dbd685e80962c4a118b7d8dd2944786e15`),
on main including PR #107. It matched all 34 original decision/source objects
against the retained December 13 evidence before rechecking them twice through
the built CLI. Opening this older backup first ran main's ordinary migrations
(schema versions, store metadata, event-type registry and worktree projection);
that step preserved events, sources, mappings, decisions and node state. After
that open-time baseline, both recheck passes left all 52 logical tables
identical, including raw source strings, source-to-effect mappings, decisions,
cancellation payload, events, acknowledgments and cursors. This is retained-input
evaluation on a copied receiver, not historical delivery reconstruction or a
fresh live count. No live sync, recheck, acknowledgment or repair ran.

`TestSharedStoreDelayedStartAgainstCrossPublisherCancellation` creates
independent child and cancellation histories on disposable stores and checks
both cross-publisher ID orderings, including a same-publisher ancestor finding
before the independent cancellation. It checks the start plus all 33 waits,
unchanged sources and effects on redelivery and repeat recheck, preserved
cancellation correspondence, and Planned descendants after projection rebuild.
The existing same-publisher recovery tests remain the positive control.

`ExperimentDecisionHistory` records changed outcomes or relevant evidence only:
the prior disposition, complete new decision/reason, native subject-event and
ancestor mapping references, and evaluation time. Clock changes and unchanged
checks add nothing; unrelated subject activity adds nothing. Meaningful evidence
changes are retained even if the disposition/reason remains the same.

`ExperimentAcknowledge(group)` retains the local statement "retained; not applied
here" separately for a conflict. Repeating it returns the original record. It
changes no source, decision, mapping, lifecycle, content, or dependency rule and
is never a shared resolution.

## Opt-in source-time activity and per-origin periods

The opt-in `readsurface.PreviewExperimentActivity` returns the combined activities
and source-reported periods. `Event.OccurredAt` and `Event.Actor` remain original
attribution. `ReceivedAt`, `LastRecordedEvaluationAt`, effect `RecordedAt`, and
any acknowledgement are separate local synchronization diagnostics. The last
recorded evaluation is the last *meaningful* decision/evidence change, not the
last unchanged check; it is not a last-seen or liveness timestamp.

Display order is reported time, origin, then original ID. Each known origin has
its own idle-gap grouping, with a split at gaps **greater than or equal to** the
threshold. Unknown origins remain unknown and get no inferred period. Discounted
superseded/reaped dispatch closes remain visible as activities but cannot create,
extend, or bridge a period. Integration, recheck, and acknowledgement records do
not count as work. This does not feed cross-origin events into native `Derive`.
Bounds are reported observations, not reliable duration or cross-host causality.

The follow-up tests print real preview JSON and before/after decision history:

```sh
nix develop --command go test -tags sharedstoreexperiment ./internal/store -run SharedStoreFollowup -count=1 -v
```

At 30 minutes, real Fluke work at 09:00 and 10:00 remains two periods despite a
09:30 integration effect; 29m59.999s remains one period and 30m splits. A Hybrid
start at 2026-12-01 09:00 imported on December 2 at 15:00 produces only day-one
reported work, while retaining both clocks. A real pending child example has
native event counts **9 -> 11 -> 12** (ancestor arrival then explicit recheck),
and decision history **pending -> integrated**. If ancestor effects already exist
but their correspondence is missing, counts are **11 -> 11 -> 12** instead.

The CLI-output parity test always compares ordinary human/JSON Session and status
before/after successful and failed lab operations. For comparison with a captured
first-experiment executable, additionally set `WIP_LAB_BASELINE_BINARY` to its path
in the Nix test environment; no such executable is a checked-in dependency.

## The necessary shared-core changes are small, but real

- `store.go`: SQLite `BEGIN IMMEDIATE` reserves the writer before transactional
  reads across independent handles/processes. `Commit` refreshes the persisted
  ID floor within that reservation. `NewID` advances the logical floor if the
  clock/handle is behind instead of waiting indefinitely for wall time.
- `project.go`: Rebuild reads its event snapshot inside its write transaction,
  not before acquiring the writer reservation.
- `envelope_test.go`: a default-build regression test opens two handles with
  asymmetric clocks. It fails on baseline `06ac992` with the monotonic-append
  constraint and passes with these changes.

There is no Open-to-Close lock and no lock held over tracker network calls.
Existing 5-second SQLite contention handling is unchanged. This does not move
every verb's pre-transaction checks into its transaction, coordinate arbitrary
concurrent maintenance/schema changes, or make a Store handle's external NewID
calls safe for arbitrary concurrent goroutines.

## Observable results

| Scenario | Checked result |
| --- | --- |
| Two same-baseline starts, exchanged in both directions | Both original activities retained; one native start per store; one native tracker candidate per store. |
| Missing-effect receipt | Exactly one fresh local transition; source ID/time kept separately; integration effect cannot be re-exported. |
| Different Steps under common Planned ancestors | Two common ancestor effects coalesced; each missing Step added; complete source group retained. |
| Retry and reopen | Same stored decision/effect mappings; no new transition or candidate. |
| Done, pause/resume, differing policy | Conflict without reopening or equating current InProgress with the old start. |
| Missing baseline/dependency, incomplete child evidence | Pending with no partial ancestor effects. |
| Competing create-once Brief | Explicit unsupported-family conflict retains incoming inline payload; accepted local bytes unchanged. |
| Injected failure on last cascade ledger row | Earlier ledger, native events, projections, and tracker candidates roll back together; reopen/retry succeeds. |
| Independent processes | Three companion imports and three ordinary CLI starts race one target; exactly one native start remains. |
| Companion absent or failed | Default CLI init/create works without one; create after failed import and pause/resume with an open companion handle work; repeated local start refuses. |
| Rebuild | Maintained nodes, content and outbox rows equal rebuilt rows in affected scenarios. |
| Foreign role provenance | Retained as source evidence; local effect uses fixed system actor; unspawned local role remains refused. |

## Limits remain explicit

Host labels are trusted fixture input, not authenticated origin credentials or
commit-time host capture. Pairing comes from closed-store copies with identical
Repo/node/tier identities; no existing-store adoption or foreign Clone/path
mapping is implemented. The input is a complete group from the exporter, not an
adversarial network protocol. No all-family dependency or structural merge is
claimed. Pending/conflict decisions are durable but this lab has no resolution
or automatic re-evaluation; explicit rechecks do not silently run on retries.
The original lab tables are not a general migration/upgrade contract for earlier
experiment databases. The CLI extension defines its own version-1 pairing state
below, without changing ordinary store migrations.

The inline content conflict preserves source bytes. Spilled content
(`blob_ref` set, `bytes` absent) is a portable member too, but it never
projects a row whose bytes cannot be served: the classifier checks the
store-owned sidecar blob against the payload's recorded `byte_len`/`sha256`
and the group pends — atomically, with the full `ContentWritten` payload
retained as inspectable evidence — until verified bytes are installed.
Blob transport itself is the sync-content work's seam, not this importer's.

Source-time reporting is demonstrated only in the opt-in preview, not integrated
into Session/status. Native Session still sees the fresh local effect timestamp;
logical ID-floor advancement is not wall-clock correction. Host clock disagreement
and future reports are preserved, not corrected or used to authorize integration.
No follow-up change to default read surfaces or additional shared-core change was
needed beyond the first experiment's transaction/ID-floor/rebuild changes above.

Tracker candidate identity includes the **local event ID**. The two offline
starts produce different candidate keys even after lifecycle coalescing. This
experiment prevents another equivalent-import candidate on one host; it does
not provide cross-host once-only delivery or change existing approval/flush.

Linux subprocess checks establish this bounded write/import coordination, not
universal concurrency, crash-at-every-instruction recovery, Darwin behavior,
remote liveness or remote agent supervision. The separate bounded integration
below now exercises actual Laravel/REST exchange; earlier no-transport/identical
Repo fixture limitations describe the original experiment, not that extension.

## Bounded Laravel integration extension

Run against the matching `wip-cloud` integration checkout, with Composer
dependencies installed, PHP 8.5+ and PostgreSQL 17/client tools available:

```sh
WIP_CLOUD_PATH=/absolute/path/to/wip-cloud nix develop --command \
  go test -tags sharedstoreexperiment ./internal/store -run TestLaravelExchange -count=1 -v -timeout=3m
```

The Linux harness needs peer authentication on `/var/run/postgresql` as `$USER`
with create/drop database permission. It creates/removes only fresh
`wip_exchange_*` databases and temporary Git checkouts/stores, starts/stops real
PHP HTTP processes, and uses test-only fake/array mail. It sets its own app key,
DB settings and unused cache paths, overriding inherited DB URLs/config caches.
Cross-language cases explicitly skip when `WIP_CLOUD_PATH` is absent; a helper
case also skips in the parent and runs in fresh recovery subprocesses. No real
Hybrid/Fluke data, provider, mail, Cloud resource, or production database is used.

`BindExchange` explicitly associates a native Repo with the full server
`/api/organizations/{org}/repos/{repo}` endpoint and persists a per-store UUID
installation identity. Bindings cannot silently change. Two separately executed
ordinary `wip init` commands keep different native Repo/Clone IDs and paths;
neither binding nor server remote metadata changes Git configuration. Only the
business identities in an explicit seed are shared, not copied Repo lookup rows.

`ExchangePass` is the original explicit Go API, not a daemon. Its low-level
caller supplies committed original group IDs and an in-memory Sanctum token with
`foundation` ability. The version-1 envelope contains original native Repo,
installation and group IDs plus exact source JSON. The authenticated uploader and
server receipt time remain separate. Export snapshots are durable before HTTP,
so retries do not change earlier source evidence as correspondence grows. This
API does not persist tokens; the CLI keeps credentials outside the store.
HTTP happens outside every local writer transaction; redirects
are refused rather than forwarding bearer credentials.

The embedded `ExperimentSource` carries its own optional `Version` schema
marker beside that envelope version: absent is the legacy version-1 shape every
pre-marker export already used, so stored envelopes and captured retries stay
readable, and exports stamp the current version explicitly. Receivers accept
only versions they can interpret; anything else is retained whole as an
inspectable conflict naming the rejected version — an apply-time outcome that
never rejects receipt, loses cursor/feed progress, or blocks later records.
Cloud validates only the marker's type and stores source bytes verbatim;
compatibility is always the receiver's decision.

When an observed baseline was a generated local effect, export retains that
observation as `NativeBaseline` (or ancestor `NativeEvent`) and supplies its
portable original source identity as `Baseline`/`Event`. Incoming original source
is immutable. `ExperimentImportBound` maps only the generated effect's Repo to
the chosen native Repo and resolves portable baseline correspondence. It never
rewrites retained source events or native Repo/Clone/path rows. New Matter object
IDs and content IDs remain shared business identities; incompatible
identities, occupied addresses and competing create-once bytes are not merged.

Each downloaded committed page and its cursor commit together into the durable
inbox before classification. A failure during receipt rolls both back. A failure
during application leaves the cursor/inbox intact; `ApplyExchangeInbox` can finish
without a network connection after process restart. The inbox `applied` flag means
handed to the importer, including durable pending/conflict outcomes, not that a
business effect necessarily happened. Effects and source decisions commit together;
a process failing before the inbox mark safely retries the saved decision. Once
the incoming batch is classified, pending groups and recoverable historical
conflicts get one normal recheck, not an unbounded scheduler. Recovery includes
exact native originals verified against recorded export-host provenance, and
ancestor-admission conflicts, including older child starts rejected after the
same source's later ancestor lifecycle progress arrived first. Rechecking uses
the same historical chain proof as first admission; it never force-applies a
held start or finish. Native matching also verifies the
action's historical parent, predecessor and ancestor observations using retained
captures or immutable history. Equivalent original aliases remain valid; raw
integration effects cannot replace original references. Current lifecycle and
tombstones do not invalidate verified historical originals. Recovery never
forces application: genuine divergent history still conflicts, and other settled
conflicts still require an explicit recheck. Redelivery itself still returns the
previous decision.

Tests first exchange supported seeded overlapping starts through real HTTP, then
exercise Matter/inline Brief creation, reverse-order dependencies, retained
conflicts, lost responses after server commit, PHP restart, fresh Go-process
offline recovery, post-effect/pre-inbox-mark failure, 100+3 committed pages,
tenant/credential/origin revocation and ordinary CLI/server-unavailable controls.
Existing tagged/race and ordinary CLI suites remain controls. This extends only
fresh-fixture Matter birth and inline create-once Brief integration; it does not
enable generalized families, blob transfer, generalized existing-history
adoption, a default daemon or any production synchronization activation.

## Explicit pairing and one-pass CLI extension

The ordinary built binary now exposes these deliberately experimental commands
under `wip plumbing sync`. None runs at startup or changes ordinary local command
ownership.

```sh
wip plumbing sync login --server https://your-laravel-origin --email you@example.com
wip plumbing sync repos --json
wip plumbing sync bindings --json
wip plumbing sync pair --org <organization-id> --server-repo <server-repo-id> --dry-run
wip plumbing sync pair --org <organization-id> --server-repo <server-repo-id>
wip plumbing sync status
wip plumbing sync run --dry-run
wip plumbing sync run
wip plumbing sync activity
wip plumbing sync recheck [group-id]
wip plumbing sync ack <canonical-conflict-group-id>
wip plumbing sync unpair
wip plumbing sync logout
```

Use `--repo <native-id-or-label>` instead of the current clone when needed. Pairing
requires explicit stable destination IDs and revalidates access with Laravel.
Discovery follows all organization/Repo pages, never remote/title matching.
Explicit `pair` uses an existing destination from the foundation API. The optional
init onboarding extension below also offers creation with retained retry identity.

### Local binding inventory and scripted passes

`wip plumbing sync bindings --json` is an offline inventory of **current retained
local pairings in the selected store**, not online server discovery (`sync repos`)
or connection discovery (`sync connections`). It returns the same inventory inside
and outside known clones. Paused bindings are included; never-paired Repos and
retired association archives are omitted. It neither resumes nor exchanges work.

The JSON contract is an object with a `bindings` array, sorted by `local_repo`
(ascending local Repo ID). Each entry always contains these five fields:

```json
{"bindings":[{"local_repo":"LOCAL_REPO_ID","active":true,"connection":"work","account":"42","endpoint":"https://work.example.invalid/api/organizations/1/repos/2"}]}
```

`local_repo`, `connection`, `account`, and `endpoint` are strings; `active` is a
boolean. Paused entries have `active: false`. Legacy pairings without retained
connection/account metadata use empty strings, not inferred config or credential
values. No bindings returns `{"bindings":[]}`, never `null`. Consumers should
tolerate additional fields. There are no credentials, tokens, work payloads,
installation IDs, or transfer/convergence claims in this response. Destination
metadata itself may still be sensitive.

Normal `WIP_DB_PATH`/data-home store selection applies; separate custom stores
require separate invocations. Opening a missing/older store can create/migrate
the ordinary local database, but this command never enables sync tables, creates
an installation, reads credentials, evaluates routes, or contacts a server.
`--repo`, `--connection`, and `--server` are rejected here: the inventory is always
the whole selected store, and each entry describes its retained destination.
Without `--json`, the same object is pretty-printed.

The included `scripts/sync-mapped.sh` uses this inventory directly. It needs Bash,
`jq`, and a preview WIP binary with the bindings command (`WIP_BIN` may select an
executable path). It defaults to `--list`; `--dry-run` performs offline passes and
`--run` explicitly exchanges work. Unlike the older host-wide status workaround,
it needs no temporary directory, checkout switching, or per-Repo status calls.
Its TSV output includes active and paused retained bindings only; unpaired and
retired entries are no longer rows, and `skipped` counts paused bindings.
Each pass retains its own destination; failures are reported by Repo ID and do
not prevent later passes. Exit codes: 0 for success (including empty inventory),
1 for any failed pass, 2 for usage or inventory errors.

```bash
bash scripts/sync-mapped.sh --list
bash scripts/sync-mapped.sh --dry-run
# Only when you choose to exchange data:
bash scripts/sync-mapped.sh --run
```

This Bash loop requires `jq`, explicitly runs one pass for each **active** binding,
continues after individual failures, and exits nonzero if any pass failed. It
does not change directory, so relative store/config overrides keep their meaning.
Run inventory first to review destinations before choosing to exchange data:

```bash
set -euo pipefail
bindings=$(wip plumbing sync bindings --json)
ids=$(jq -r '.bindings[] | select(.active) | .local_repo' <<< "$bindings")
failed=0
while IFS= read -r id; do
  [[ -n $id ]] || continue
  # No global destination override: each Repo retains its own connection/account.
  if wip plumbing sync run --repo "$id" --json >/dev/null; then
    printf 'OK: %s\n' "$id" >&2
  else
    printf 'FAILED: %s (not retried)\n' "$id" >&2
    failed=1
  fi
done <<< "$ids"
exit "$failed"
```

Add `--dry-run` to `sync run` for offline local inspection rather than exchange;
that does not validate remote health or credentials. An empty inventory succeeds
without running any passes. A failure obtaining/parsing inventory stops the script
before any passes; per-Repo errors remain on stderr. For failures, inspect
`wip plumbing sync status --repo ID --json` before explicitly retrying. A successful
pass still has the experimental work-family/history limits described here.

### Opt-in foreground watch

Run `wip plumbing sync watch` in the current initialized clone, choose a retained
Repo with `--repo ID`, or use `--all` to watch every active binding in the selected
store without a checkout. The first catch-up starts immediately. The default
`--interval 60s` waits **after the entire cycle completes**; cycles never overlap
inside one watcher or accumulate a backlog. `--repo-timeout 2m` bounds each Repo,
including authentication and catch-up, in both single-Repo and all-binding mode.
Both durations must be positive. All-binding mode rejects destination overrides
(`--repo`, `--server`, `--connection`), just like `run --all`.

Each cycle rereads retained bindings and uses the existing upload/receive/apply
path, including ownership and attention facts. New bindings join later cycles;
paused bindings stay paused, forgotten bindings disappear, and reset generations
prevent late results being applied or attributed to a new association. No pairing,
login prompts, enrollment, daemon, SSE, automatic idle shutdown or timer changes
occur. Ordinary offline commands and one-off sync remain independent.

Failed Repos retry independently with exponential jittered backoff, capped at
5 minutes (or the configured interval if longer). Eligibility is checked on cycle
boundaries, so a retry can wait up to one additional cycle and its pass duration.
A new association clears its old retry state. Authentication/access refusals are
labeled **action required**; inspect login, membership and binding state rather
than expecting a transport retry to repair them. Local credential changes are
read on the next eligible attempt. A successful pass resets backoff and reports
recovery; other selected Repos continue on their ordinary cadence.

Human output reports each Repo's outcome, observed sent/received/applied deltas,
queued/waiting/conflict counts and failure reason. As with `run --all`, concurrent
processes can contribute to observed deltas; these are not throughput metrics.
`--json` emits newline-delimited records: `type: "cycle"`, a process-local `cycle`
number and the existing all-binding summary fields; the final `type: "stopped"`
record gives the cancellation reason. Output is a stream, not one JSON document.
No persistent health history or remote-presence/convergence claim is invented.
Use offline `status` and `dispatch ownership` for coordination details.

Ctrl+C or SIGTERM cancels in-flight work and exits successfully after reporting
stoppage. Already committed progress remains retryable on restart; no final
successful network flush is promised. Store/output errors still fail the process.
Manual sync and other watchers may coexist under existing exchange safeguards;
there is no process-lifetime store lock or singleton requirement.

**Active polling can keep Laravel Cloud compute awake.** Incoming requests reset
its scale-to-zero inactivity timeout, including quiet polls. Sixty seconds is
not an inexpensive-idle promise or an end-to-end delivery SLA: source upload and
destination receive each need their own pass, plus actual execution and retries.
Stop the explicit watch when you do not want its traffic. The separately opt-in
12-hour unattended timer below is independent; watch neither installs nor changes
it. Sync remains best-effort exchange, not backup.

### Opt-in scheduled one-shot sync

`wip plumbing sync run --all --json` processes the retained bindings in the
selected store in Repo ID order, without a checkout. Active bindings get one
two-way exchange, including progress-bounded follow-up fetch/application for
newly exposed blob prerequisites. Paused bindings are reported as skipped;
unpaired/forgotten Repos are not selected. Each Repo retains its connection,
account and endpoint pins. `--repo`, `--server` and `--connection` cannot override
an all-bindings run. There is no discovery, enrollment, login prompt or browser
consent, and ordinary local writes remain offline. Existing single-Repo runs
remain available without the sweep's deadline.

Each active Repo has a **2 minute** deadline, including authentication, upload,
download and catch-up; change it with `--repo-timeout 5m` (positive durations,
`--all` only). Failures/timeouts do not stop later Repos. SIGINT/SIGTERM cancels
the current attempt and skips remaining attempts, preserving durable retry
state. Final status inspection has a separate maximum 2 second allowance per
attempt. A scheduler can additionally bound total runtime. There is no new
transfer quota or blanket lock on manual sync or local edits.

Size the example's total runtime cap for the number of active bindings: every
Repo may use its whole deadline. A hard total cap can leave later Repo IDs
unattempted; the command reports cancellation/skips rather than claiming they
synced. Wip itself imposes no total sweep deadline or per-sweep target quota.

Both human (pretty JSON) and `--json` output include `attempted`, `skipped`,
`failed`, `canceled`, and a `repos` array (empty when there are no bindings).
Each row includes destination metadata, `outcome`, optional `reason`, observed
`sent`/`received`/`applied` count deltas and `remaining` lifecycle counters from
offline status. `sent` counts newly acknowledged outgoing groups, not HTTP
requests; concurrent manual work can contribute to observed deltas. Counters
are not throughput measurements. `remaining: null` means current status was
not inspected (skipped binding), could not be inspected, or could not be
attributed to the attempted association, not that nothing remains. A binding
explicitly replaced before its turn is refreshed and labeled with its current
destination. Replacement during an attempt fails that attempt without reporting
the replacement's remaining state or subtracting counters across associations.
Authentication never resumes a concurrent pause; only explicit pairing resumes
exchange. Inspect `sync status --repo ID` for individual retained reasons.
Waiting (including unavailable bytes) and conflicts are visible states, not
transport failures or forced resolutions. A zero exit
does **not** promise convergence or capture concurrent writes after this pass.
Attempted failures or cancellation return nonzero after writing the summary to
stdout; diagnostics go to stderr. Empty selection succeeds explicitly.
`--all --dry-run` inventories active Repos without credentials or HTTP and
reports them skipped rather than claiming an exchange.

The following Linux examples are **opt-in templates only**: Wip does not install
or enable them. Replace every `/home/YOU` path with the same OS user's actual
absolute paths, and `HOSTNAME` with the existing store's host directory (or use
your custom store path). Review `sync bindings --json` first. Keep the store and
its sidecar files together; use the existing credential/config directory, not a new
empty one. Services do not inherit an interactive shell's PATH or environment.
Use an installed binary (a Nix wrapper where needed). Password connections need
an existing saved login; Amp connections work only where the established
workload-identity environment is actually available. A timer cannot manufacture
Amp identity. Never put tokens/passwords into a unit or crontab. Local logout
and account revocation remain effective and produce a failed attempt.

Example `~/.config/systemd/user/wip-sync.service`:

```ini
[Unit]
Description=One-shot sync of retained Wip bindings

[Service]
Type=oneshot
WorkingDirectory=/home/YOU
Environment=HOME=/home/YOU
Environment=XDG_CONFIG_HOME=/home/YOU/.config
Environment=WIP_DB_PATH=/home/YOU/.local/share/wip/HOSTNAME/wip.db
Environment=PATH=/home/YOU/.local/bin:/usr/local/bin:/usr/bin:/bin
ExecStart=/home/YOU/.local/bin/wip plumbing sync run --all --repo-timeout 2m --json
TimeoutStartSec=30min
TimeoutStopSec=10s
```

Example `~/.config/systemd/user/wip-sync.timer`:

```ini
[Unit]
Description=Sync Wip twelve hours after the previous pass finishes

[Timer]
OnStartupSec=5min
OnUnitInactiveSec=12h
Unit=wip-sync.service

[Install]
WantedBy=timers.target
```

The same systemd oneshot service cannot overlap itself; another activation while
it is running does not enqueue another sweep. Completion-relative timing avoids
backlogs. The user manager must be running; this does not enable lingering or
wake a powered-off host. On startup, catch up once, not once per missed interval.
These are not installation/activation instructions; choose that separately.

The completion-relative clock pauses during suspend, so resume does not itself
trigger an immediate pass. If catching missed wallclock ticks once on wake/start
is more important, **replace** `OnStartupSec` and `OnUnitInactiveSec` with
`OnCalendar=*-*-* 00,12:00:00` and `Persistent=true`. That alternative runs at
midnight/noon in the host timezone, coalesces missed ticks rather than replaying
them all, and keeps the same service non-overlap. Do not combine the schedules:
that would add wakeups. Neither example wakes a sleeping machine to run work.

Alternatively, a crontab example (using util-linux `flock` and GNU `timeout`):

```cron
SHELL=/bin/sh
HOME=/home/YOU
PATH=/home/YOU/.local/bin:/usr/local/bin:/usr/bin:/bin
XDG_CONFIG_HOME=/home/YOU/.config
WIP_DB_PATH=/home/YOU/.local/share/wip/HOSTNAME/wip.db
0 */12 * * * /usr/bin/flock -n -E 75 /home/YOU/.local/state/wip-sync.lock /usr/bin/timeout --signal=TERM --kill-after=10s 30m /home/YOU/.local/bin/wip plumbing sync run --all --repo-timeout 2m --json; rc=$?; if [ "$rc" -eq 75 ]; then echo 'Wip sync skipped: previous scheduled run still active' >&2; fi; exit "$rc"
```

Create the lock's parent directory privately before choosing to use this
example. Overlap exits 75 and explicitly reports a skip, never a successful
sync. Use **one** scheduler, not both. These scheduler locks do not forbid
independent manual runs. Cron times use the host's configured timezone; no
process runs while it is off/asleep and missed ticks are not replayed.

Twelve hours is a configurable cost-conscious starting schedule, **not a runtime
restriction**. Independently scheduled source and destination hosts may need
roughly 24 hours plus work/network time to propagate a change, even when healthy.
Offline/failed/paused hosts can take indefinitely; use a manual run when changing
hosts. Short scheduled processes do not prove same-process token renewal past
real expiry. Automatic sync is not a backup or historical blob-repair tool, and
does not establish the durability of a deployed Cloud's blob storage.

Login uses Laravel's session/CSRF, verified-account login, password confirmation
and Sanctum token issuance. A terminal prompt hides the password; automation may
use `--password-file` pointing to an owner-private regular file (0600, no symlink).
Password/token values are not accepted as arguments or printed. The password is
not saved. One saved login is kept under the OS user config directory at
`wip/sync/credentials.json`, mode 0600 in a private 0700 directory, outside the
current checkout. Existing directory symlink ancestors and the checkout root
are resolved before checking containment, including missing directory suffixes;
the destination is rechecked before saving. A config symlink resolving outside
the checkout remains supported. Log out before replacing a login. Credentials
stay out of SQLite, source JSON, binding rows, Git and Repo metadata. Use HTTPS for nonlocal servers;
plain HTTP is used only by the disposable loopback tests. Redirects are refused
for both session authentication and bearer exchange. Logout revokes the saved
token and removes its file; an already-revoked token (HTTP 401) can also be
forgotten. A network failure does not pretend revocation succeeded.

**History scope is project-wide for supported originals.** Pairing inventories
existing command groups and pins their maximum correlation ID as the recorded
boundary, which is retained pairing evidence rather than an export exclusion.
Every unsynced original group with a portable unit is eligible regardless of
age; groups without one stay local and inspectable, and dependency findings
report the prior event's own command group and whether that event itself is
portable in the same scan. Applying pairing commits installation, immutable
destination, active flag, boundary and local version together before
origin-registration HTTP. A lost registration response can be retried with
that same identity/boundary. Normal native Repo IDs, local clone/path
associations and Git configuration are unchanged. Lookup deliberately avoids
ordinary opportunistic remote adoption.

`RunExchange` selects complete original commands in that Repo, not
caller-supplied IDs. It captures every eligible exact envelope before HTTP,
then uploads in local command order in sequential batches targeting at most
50 groups and 1 MiB of encoded JSON per request. These are transport targets,
not work limits: a larger individual envelope travels alone, unchanged. Required
blobs for all members reach the server before their batch is posted. After the
server accepts an atomic batch, one short binding-fenced local transaction
records an acknowledgement for each member. A failed or uncertain batch remains
replayable; earlier acknowledged batches remain complete. A lost response
resends the same cached per-group keys/bytes, even if retry batch boundaries
change. Explicit caller-selected `ExchangePass` uploads are unchanged. Concurrent
new local work remains eligible for the next pass. Supported Matter births,
the create-once content writes (Brief, Workplan, body) and starts use the
existing bounded importer; findings appends classify on the same bound-and-
unbound path as the lifecycle matrix and backlog outcomes. A mixed
group crosses only as its portable unit, described below. Generated effects and
unrelated Repo/clone lookup work are never re-exported. Unsupported families
stay usable locally and appear in the unsupported inventory. Required
supported births/content baselines are included in command order when inside the
scope; old or unsupported dependencies are not silently synthesized.

### Portable units for mixed command groups

Eligibility is per member, not per group. `experimentExchangePortable` is the
single predicate: a member qualifies only as a repo-scoped original of an
admitted family — the same bounded slice the bound importer can project — and
`experimentUnitMask` closes that set over in-group causation, so the version-1
envelope's cause chain never dangles outside the unit. A portable member whose
in-group causal ancestor is not portable stays local, not a syncable fact,
and a group with no portable member at all stays out of `PendingUpload`.

`exchangeExport` projects each captured group through `experimentPortableUnit`
before the envelope is sealed. A fully portable group exports unchanged. A
mixed group exports a separately identified *derivative*: `Actions` are
exactly the portable members in command order, `Derivative.Parent` names the
raw command group (its shared correlation/origin event), and all excluded
members remain in the sender's local event log. Their payloads, actor/host
dimensions, baselines and ancestor evidence are **not serialized**, even as
non-applying metadata. The wire stays version 1:
`group_id`, `source_repo_id` and the per-action Repo/causation checks are
unchanged. A group with no portable member is refused even by explicit
`ExchangePass`; explicit invocation is not permission to transmit local-only
source evidence. Pairing remains the only project-sync opt-in.

The legacy `Derivative.Omitted` field stays readable for already received
records and rebuilds, but new exports never populate it. Before returning any
cached export for transmission, `exchangeExport` checks that its actions are
portable and that it contains no excluded raw members. An unsafe legacy
capture fails the sync pass with a diagnostic naming its group; it stays
pending, without an acknowledgement, and its cached bytes are neither sent
nor rewritten. The server may already have committed those exact bytes before
a lost acknowledgement, so a safe retry cannot be manufactured by silently
editing the immutable source. There is no approval or bypass flag; reconciling
or removing previously transmitted legacy data is a separate recovery task.
Safe captured envelopes still retry under the same identities and exact bytes.

Identity mapping is unchanged: shared business IDs stay source IDs, local
effects get fresh native IDs recorded in `experiment_actions.effect`, and
private ledger keys stay scoped to the target Repo. Integration enters only
through `ExperimentImportBound`/`ApplyExchangeInbox` → `experimentImport` →
`experimentEvaluate`, whose savepoint makes the unit atomic on its own — a
conflicting later member rolls back earlier portable effects, and omitted
members cannot leak an effect. `Store.Rebuild` replays the same
`applyEventVersion` folds, so maintained and rebuilt projections agree.
Integration effects carry the fixed `system:shared-store-experiment` actor
and no delivery authority; they are never re-exported as originals.

Covered by `TestSharedStorePortableDerivativeExchange` and
`TestSharedStorePortableDerivativeConflictAtomic` on a stateful fake feed,
and `TestLaravelExchangePortableDerivative` against real Cloud retention and
receiver integration.

Offline `status` separates pending upload, server retention, downloaded/evaluated
inbox entries, integrated groups, waiting groups and conflicts. Evaluation does
not mean a business effect was applied. A successful HTTP pass can still leave
conflicts or unsupported work; it is not a full-store-convergence claim. Both
dry-runs are read-only for sync state: no installation, registration, source
capture, checkpoint or effects. Both previews are offline: `pair --dry-run`
labels the destination as not revalidated until apply, avoiding even server
authentication bookkeeping writes. With explicit `--server` it needs no login.
`run --dry-run` explicitly does not predict unseen remote pages or their
decisions. Opening a store still has the ordinary schema
initialization/migration behavior; previews do not initialize opt-in sync tables.

`activity` scopes native work and retained original observations through the
target-Repo mapping, not by rewriting foreign event Repo IDs. Canonical conflicts
remain visible; collision groups are separate inspectable claims, never period
or canonical-attribution input. Source times are reported observations, not
duration or liveness. Recheck/ack address canonical groups only. `recheck` without
an ID also finishes durable inbox receipt offline after a failed/crashed apply;
it does not need credentials or a server. Both `run` and no-ID `recheck` reconsider
only canonical sources mapped to the selected Repo, never another Repo's waiting
work in the same store (including an unpaired Repo). Acknowledgement never resolves
a conflict, force-applies data, or changes accepted Brief bytes.

`unpair` disables future passes but keeps all work, evidence, outgoing bytes and
cursor state. Pairing the same association resumes it; it cannot silently switch
destinations or reuse a cursor elsewhere. Logout is separate and does not unpair
or erase local data. Local pairing persistence is version 1. Missing CLI tables
are initialized only on apply; an older low-level lab binding can opt in with its
existing endpoint/installation/cursor and a freshly recorded boundary. An
unknown CLI version refuses without rewriting it. No generalized real-history
upgrade/adoption guarantee is claimed.

Run the real built-CLI acceptance against Laravel and disposable PostgreSQL:

```sh
WIP_CLOUD_PATH=/absolute/path/to/wip-cloud nix develop --command \
  go test -tags sharedstoreexperiment ./internal/store -run TestLaravelExplicitSyncCLI -count=1 -v -timeout=3m
nix develop --command go test ./internal/cli ./internal/tiers -run 'TestSyncCredential|TestAdopt_HappyPath' -count=1
```

These tests use actual ordinary auth and CLI subprocesses for pairing, automatic
selection, Matter/Brief creation, offline generated content, independent starts,
canonical Brief conflict/ack/recheck, unpair/resume, lost committed registration
and upload responses, concurrent local writing, server/process restart, importer
failure after durable receipt, offline recovery, and origin/token/membership
revocation. Existing API-level collision/dependency/clock/race regressions remain
additional controls, not a substitute for this CLI path. Protected-file and
redirect controls run without PHP in the ordinary CLI suite. Fixtures use
database-backed sessions so the multi-request authentication flow is real.

No background loop, real-store adoption, all-family sync, blob transfer, provider
delivery, remote execution, Cloud provisioning or deployment is added.

## Automated readiness acceptance

For fast, PHP-independent checks of the ordinary built CLI:

```sh
nix develop --command make test-sync-local
```

Without Nix, use `make test-sync-local` with Go, Git, Make and Python 3 on
Linux or macOS. Python's standard-library POSIX PTY drives the real binary's
terminal password branch; it is test tooling, not a runtime dependency. The
Nix development shell already supplies Python 3. No PTY Go module is added.
Each test uses disposable stores, checkouts and native OS config locations
(`XDG_CONFIG_HOME` on Linux; `HOME/Library/Application Support` on macOS).
No personal credentials or real stores are read.

The fast suite verifies offline previews do not create sync tables, protected
password input and redirect refusal, rejection of config ancestors resolving
inside the checkout, successful login/logout through safe directory aliases,
0600/0700 token-only persistence, credential-file symlink rejection before HTTP,
hidden Unicode password input and terminal restoration after success, rejected
password or HTTP failure, and refusal of nonterminal password input. Terminal
authentication uses dummy loopback HTTP responses, not a substitute for Laravel
auth acceptance. Ctrl-D cancellation is not asserted by this harness.

A second control retains a waiting child in unpaired Repo A and initializes
independent Repo B in the same disposable database. B's actual CLI recheck and
empty-feed HTTP run must not change A's decisions or native effects; naming A's
group while selecting B is rejected. Explicitly selecting A recovers exactly
once after the fake server and credential file are removed. The real Laravel
suite separately exercises this boundary with nonempty feed data.

For designated **real Go↔Laravel integration acceptance**, use:

```sh
WIP_CLOUD_PATH=/absolute/path/to/wip-cloud nix develop --command make test-sync-integration
```

This sets `WIP_EXCHANGE_REQUIRED=1`: absent `WIP_CLOUD_PATH` is a failure, not a
skip. Missing PHP, Composer vendor dependencies, PostgreSQL client tools/socket
or disposable database permissions also fail fixture setup. It executes the full
tagged store/readsurface suites, including the real built-CLI auth, pairing,
exchange, lost-response/restart, dependency, identity and tenancy checks.
Prerequisites remain PHP 8.5+, the integration Laravel source with `composer
install`, PostgreSQL and peer auth at `/var/run/postgresql` as `$USER` with
disposable database create/drop permission. The fixture always selects fresh
databases, test sessions and array mail, never an application's configured DB.

Ordinary optional developer runs without `WIP_CLOUD_PATH` retain their existing
skip behavior; their green result is not cross-language acceptance. Nothing here
changes normal local CLI capabilities or adds a network prerequisite to them.
Run the same fast target natively on each intended client platform; a Darwin
cross-build alone is not execution evidence. This harness does not qualify
real Hybrid/Fluke machines, hosted operation, existing-store adoption, all-family
sync, signal/EOF cancellation or production readiness.

### Joint repository CI

Both repositories carry `.github/workflows/sync-integration.yml`. A push or PR
tests that repository's exact triggering revision against the other repository's
`main`, regardless of the triggering branch name. Matching feature branches
are not required. A missing counterpart `main` or inaccessible repository fails
checkout. Both resolved commit IDs and the required ref are recorded in the job
summary. Go runs on pushes and PRs to `main`; Laravel uses push/PR triggers.
Each job installs PHP 8.5 and locked Composer dependencies, checks the Laravel suite, then
runs `make test-sync-local test-sync-integration` in the Go Nix environment.
Missing Laravel prerequisites fail rather than skip. Existing CI and release
build/lint gates remain; the obsolete full-plan Step 10 acceptance and its private
Model/Workplan bootstrap are retired from Go CI and release checks. No exact-test
skip or `WIP_REBOOT_READ_TOKEN` is needed for ordinary Go checks. Independent
verifier/security and experimental-local regressions remain. The joint jobs do
not deploy, publish releases, or send mail.

Before enabling these jobs, configure the Actions secret `WIP_SYNC_READ_TOKEN`
in each repository with **read-only Contents access to the counterpart private
repository**. One fine-grained token may cover both repositories, or use separate
tokens scoped to each counterpart. The secret is passed only to the access
check and its checkout action; neither checkout persists credentials, and the
tests receive no checkout token. Missing access fails the job explicitly,
including PRs without secrets.
No token or Actions setting is provisioned by this source change.

The token expires. To replace it, follow `engineering/reference/ci-secrets.md`
in `procrastivity/wip-cloud`. An expired token fails the first step of the job
with `WIP_SYNC_READ_TOKEN is expired or invalid`.

CI uses a disposable PostgreSQL 17 service with a shared local Unix socket,
local trust authentication and a test-only `runner` role. No database TCP port
is published. The fixture still creates/drops fresh `wip_exchange_*` databases;
the PHP suite uses only `laravel_foundation_test`, and mail is array-backed.
This socket setup is CI-only, not a production hosting configuration.

Coordinated feature publication needs both same-named branches, not a merge to
`main`. If a first job starts before its counterpart branch exists, it fails
explicitly; do not suppress the failure or use old `main` as compatibility
evidence. A rerun/dispatch needs its own authorization. Local paired-candidate
acceptance is not an already executed GitHub Actions run. Each run logs its
resolved counterpart revision; this is not an atomic two-repository release.

`main` is the integration branch in both repositories; `preview` has no special
CI routing and need not advance in lockstep. Laravel Cloud's configured deployment
branch and automation are independent and were not changed by this promotion.
A push to its configured branch may deploy independently of CI results. Obtain
explicit authorization before publishing; review Cloud resources and migration
scope before changing the deployment branch or deploying the server.

### Independent named connections and optional remote routes

Standalone commands still need no cloud configuration. Each connection names
one immutable HTTP(S) origin and server-issued account ID; multiple accounts
at the same origin have separate names/tokens. There is no global active login.
For disposable testing, or later against your own deployed server:

```sh
wip plumbing sync login --connection personal --server https://personal.example.invalid --email you@example.test
wip plumbing sync login --connection work --server https://work.example.invalid --email you@employer.example
wip plumbing sync connections
wip plumbing sync repos --connection work
wip plumbing sync pair --connection work --org '<organization-id>' --server-repo '<repo-id>' --dry-run
wip plumbing sync pair --connection work --org '<organization-id>' --server-repo '<repo-id>'
wip plumbing sync run
wip plumbing sync logout --connection work
```

Passwords use the existing hidden terminal prompt or protected `--password-file`,
never flags containing passwords. Login verifies `/api/me` before saving. Logout
revokes only the selected token, preserving the account pin, other logins and
Repo history. Unreachable revocation is an error, not successful logout. Log out
before reauthenticating the same name, and use the same origin/account. A different
identity requires a different name, not silently replacing a bound account.

Optional nonsecret configuration in `$XDG_CONFIG_HOME/wip/config.yaml` (existing
tool-config path) can select the initial connection:

```yaml
sync:
  connections:
    personal:
      server: https://personal.example.invalid
    work:
      server: https://work.example.invalid
  routes:
    - repo: github.com/**
      connection: personal
    - repo: github.com/Employer/**
      connection: work
    - repo: github.com/Employer/PersonalException
      connection: personal
    - repo: "**"
      connection: work
```

Your whole `sync` block replaces the shipped empty block; no deep merge is
implied. No token belongs here. Private credentials remain at the existing OS
config location: `$XDG_CONFIG_HOME/wip/sync/credentials.json` on Linux (default
`~/.config`), `~/Library/Application Support/wip/sync/credentials.json` on macOS.
The version-1 registry contains a `Connections` map whose entries contain
`Server`, `Account` and `Token`; a logged-out entry has no usable token. The
directory is 0700 and files are 0600, outside the checkout after resolving path
ancestors. A short local file lock and atomic replacement protect concurrent
mutations; no lock is held while prompting or doing HTTP.

`wip plumbing sync route` explains the native normalized identity key, matched
rule, connection/origin and saved credential presence offline (not credential
validity). Exact keys outrank the longest trailing `/**` prefix, then explicit
`**`; equally specific winning rules refuse rather than use file order. This
is not general globbing. Hosts are lowercase, paths case-sensitive; host/path
segment boundaries and nondefault ports matter. SSH/HTTPS normalization uses
the existing native identity rules. No implicit catch-all is installed.

Routes read the Repo's already selected/adopted `RemoteURL`, never scrape or
adopt a newly added remote. Remote-less/unadopted Repos need explicit selection,
even with `**`. An explicit initial `--connection` bypasses route selection.
With multiple choices and no route or explicit choice, setup refuses instead
of selecting the last login. Explicit `pair` still needs organization and server
Repo IDs. A routing rule alone never pairs, uploads or changes Git; the separate
opt-in init onboarding policy below can discover and join a matching server Repo.
The existing credential-free `pair --dry-run --server` remains supported.

Existing bindings always win over subsequent route/config/remote edits. They
retain connection/account, endpoint, installation, original history boundary,
cursor and acknowledgements. A conflicting connection/server flag refuses;
missing credentials do not prevent offline status/activity/recheck/dry-runs.
`route` shows a differing or invalid suggestion only as information. Run uses
the bound credentials and verifies the account before transfer, never another
connection as fallback. A work outage or logout does not disable personal sync
or ordinary local work. No automatic sync loop exists. Searching saved connections
is an explicit interactive onboarding action, not background fan-out.

Legacy `{Server,Token}` files are read virtually as `default`, without writes or
HTTP during ordinary commands, listing or previews. Explicit credential mutation
copies that token into the registry without rotation. An explicit online pass
establishes the legacy account at its retained origin and attaches metadata
transactionally without resetting transfer history. Existing raw correspondence
keys remain readable. New private correspondence keys are scoped by target Repo;
original source/native IDs and payloads remain untouched. Independent servers
reusing foreign IDs cannot share decisions, baselines, acknowledgements or
effects. Global native object/content ID reuse stays a conflict, not a merge or
automatic remapping; this is not generalized existing-history adoption.

`make test-sync-local` includes public routing/credential-race controls.
The strict integration target includes `TestLaravelNamedConnections` (two real
Laravel/PostgreSQL servers, shared native store, same-origin accounts, deliberately
repeated foreign IDs, independent logout/revocation/outage and retry/restart)
and `TestLaravelLegacyConnectionMigration` (legacy file/binding/correspondence
compatibility). These are disposable fixtures, not production activation.

### Optional project onboarding through init

`wip init` can be run again in an initialized worktree. It reuses the local
Repo/Clone/Worktree identities without adding duplicate events. Without opt-in
onboarding it remains entirely local. Other local commands never trigger sync.

After signing in with the existing `plumbing sync login --connection office`
command, enable onboarding in your tool config. This is a complete example sync
block; replace the origin, Git remote pattern and organization ID with yours:

```yaml
sync:
  connections:
    office:
      server: https://your-office-server.example
  onboarding:
    on_init: true
    default_join: ask
    sync_timeout: 15m # optional overall init sync budget; default 2m
  routes:
    - repo: github.com/YourTeam/**
      connection: office
      join:
        mode: auto
        organization_id: "your-stable-organization-id"
```

For a new unpaired project, `auto` uses a complete read-only lookup to find
exactly one accessible server Repo with the same normalized selected Git remote
within the configured organization. It revalidates access, pairs and immediately
runs **one real sync pass**, including supported upload/download. It never
creates a server Repo automatically or starts a recurring worker; supported
portable originals sync regardless of age while unsupported work stays local.
Zero or multiple matches require an explicit choice; JSON
or unattended init reports incomplete onboarding rather than prompting.

Use `join: {mode: ask}` (or omit `join`) for prompted joining. In a terminal,
init offers matching projects, browsing existing projects, creating a shared
project in an organization you choose, explicit search across saved connections,
or keeping the project local. A remote-less project can browse manually, but
does not pretend every server Repo matches. A connection is not an organization;
the personal organization is never silently selected. Name/slug and destination
are shown before creation; existing-project selection is confirmed before pairing.
Prompted joining/creation offers first sync separately. Non-terminal or JSON ask
mode does not read input or perform discovery. Missing credentials report a login
instruction; onboarding does not replace logins or create accounts.

Creation keeps its UUID and exact request in a private `create-*.json` record
beside the credential registry before sending HTTP. If the reply is lost, rerun
init in a terminal to resume that same request. The server's existing idempotent
creation contract prevents duplicate Repos on retry. Tokens are not stored in
these records. Unknown outcomes retain the request; validation/creation-conflict
errors allow correcting the request in a subsequent attempt. Pending creation
is reconciled before route selection or cross-connection search, even if routing
rules have changed since the original attempt.

An already paired project retains its destination even after rule changes.
Interactive init offers **Sync now** for an active pairing; repeated unattended
init only reports it and does not run another pass. An inactive association is
not automatically reactivated. Use the existing explicit pairing operation to
resume its same destination if desired.

Offline/incomplete discovery leaves local setup usable and exits successfully
with an onboarding diagnostic. If creation, pairing or a requested pass fails,
init returns nonzero **after preserving and reporting successful local setup**.
Pairing can already be retained when server origin registration fails; retry
`wip plumbing sync run` to register the same installation and exchange work.
There is no rollback of local work or reset of cursors. Discovery/pair requests
are bounded to 30 seconds. Each sync pass requested through init defaults to a
two-minute overall budget, including local preparation and uploads. Set
`sync.onboarding.sync_timeout` to a positive Go duration such as `15m` for a
larger backlog; malformed, zero and negative durations fail the requested pass
without discarding its pairing. The budget starts when the pass starts, not
while waiting for interactive choices. Parent cancellation/earlier deadlines
still apply, and every HTTP request retains its 30-second timeout. These are
cancellation windows, not project/item quotas. An interrupted pass retains
normal retry evidence. The explicit `wip plumbing sync run` alternative has no
added whole-pass deadline and does not use this init-only setting.

`wip init --json` emits one local result, optional `alreadyInitialized`, and an
optional `onboarding` outcome containing state/message and retained binding or
sync inventory when relevant. Prompts and progress never mix with JSON stdout.

### Offline connection forgetting and explicit remote Repo deletion

These are deliberately separate operations. Neither `logout` (token revocation)
nor `unpair` (pause the retained association) is a reset or a remote deletion.

Before resetting valuable work, take a consistent SQLite backup using SQLite's
backup API/tool, or stop all writers and checkpoint before copying. An arbitrary
copy that omits a live WAL is not a reliable backup. Keep any credential/config
backups private; reset diagnostics do not include saved tokens. Back up valuable
cloud-only work separately: deletion does not download it first, and another
machine may never have received it. Delete selected cloud Repos **before**
forgetting when desired; if the server is unavailable, skip deletion and forget
offline immediately. Do not use `migrate:fresh`, delete the local store, or erase
ledger rows as a reset procedure. Restored backups and other machines retain
their own old associations and need separate attention.

```sh
# Offline, even when the server is unavailable or the saved login is missing:
wip plumbing sync connection forget office --dry-run --json
wip plumbing sync connection forget office
# Automation must explicitly confirm; JSON never reads terminal input:
wip plumbing sync connection forget office --yes --json

# Online, owner-authorized, exact stable IDs only:
wip plumbing sync repo delete --connection office --org '<org-id>' --server-repo '<repo-id>' --dry-run --json
wip plumbing sync repo delete --connection office --org '<org-id>' --server-repo '<repo-id>'
```

`connection forget NAME` makes **no HTTP requests**, including token revocation.
It retires every association for that connection in the **selected SQLite DB**,
including inactive associations (legacy unnamed associations belong to `default`).
Native work, IDs, Repo/Clone/worktree identity, Git configuration and original
provenance are preserved. Transport state is retired rather than silently reused
by a later pairing. A newly explicit pairing starts a fresh association and
pairing boundary; forgetting is not existing-history adoption or server cleanup.
The server's old data and issued token remain unchanged: use online deletion or
revocation separately when wanted and possible, **before** forgetting the login.

The preview explicitly names the selected database and **user-global** config
path. `WIP_DB_PATH` selects only one database; unrelated custom stores are not
discovered or rewritten. Removing global credentials/settings can leave those
other stores unable to sync until separately retired or reconfigured. Other
connections, their credentials/routes/pending requests, onboarding policy and
unrelated tool settings are retained.
The token-free preview also inventories the selected saved origin/account,
connection definition, routes and typed pending creation requests (including
their exact creation keys). Unknown, malformed or unreadable creation records
are classified by path and left untouched, without blocking safe store retirement.
Routing cleanup problems are reported without making an offline preview fail.

Before mutation, a 0600 token-free `forget-NAME.json` journal is durably saved
beside the private credential registry. It retains a reset UUID, exact selected
paths and hashes—not tokens—of the prior credential and cleanup inputs. A missing
saved entry is distinct from a saved entry with an empty token. Store retirement
and onboarding holds happen before credential/config/request cleanup. Missing
credentials and malformed unrelated route values do not prevent retirement. If
a whole routing container is malformed, retirement still succeeds but cleanup
returns nonzero, retains its journal and leaves the connection fenced.

Before removing a selected active creation request, cleanup durably publishes
its typed nonsecret diagnostic to a 0600
`retired-create-<resetID>-<repoHash>.json` file beside the registry. These records
survive journal removal; unknown JSON fields are not copied. Retry reuses matching
evidence but refuses to overwrite different evidence, retaining the active request
and journal for recovery. This is diagnostic evidence, not a remote create/delete
receipt or an instruction to send the old request again.

Fix the reported filesystem/config problem, then rerun the **same** forget command
with the original selected DB/config scope. Pending journals block new selected
login, discovery, creation and online pairing/pass operations, not ordinary local
work, offline status or local recovery. Concurrent replacement credentials,
configurations and pending requests are not silently overwritten. If changed
config still contains selected definitions/routes, remove only those selected
settings manually before resuming; unrelated repaired settings remain intact.
Do not delete the journal to bypass recovery. Replaying its reset UUID returns
the original retirement snapshot and cannot retire a newly paired replacement.
Only completed cleanup releases the store's connection barrier and removes the
journal. No lock is held during HTTP or terminal prompts.

Retired and pending-create projects receive a durable **Keep local** onboarding
hold. Unattended/JSON init stays local even when another connection has an `auto`
catch-all route. With onboarding enabled, terminal init offers **Keep local /
Reconnect**; choosing Reconnect explicitly releases the hold before onboarding.
A successful explicit `pair` also releases the hold; a failed pairing does not.
Pairing captures Repo and connection generations before HTTP and checks them in
the store writer transaction, so an in-flight old operation cannot revive a reset.
Creation carries those generations through its POST and subsequent pairing too;
restoring the same login or active request cannot authorize its retired response.

`repo delete` never selects a destination from a slug, route or current binding.
It requires `--connection`, `--org` and `--server-repo`, verifies the exact saved
server/account before preview and revalidates them after confirmation. Its online
owner-authorized `GET /api/organizations/{org}/repos/{repo}/deletion` preview shows
the Repo and retained change/origin counts. Applying uses `DELETE` on that exact
Repo endpoint; only HTTP 204 confirms deletion. It does not remove local work,
bindings, routes or credentials. Collaborators lose that remote Repo and its
server-side exchange data; this is not a local reset or generalized erasure claim.
Preview and confirmation warn that cloud-only work can be lost. A completed
deletion does not erase backups, logs, snapshots or copies on another device.

Without `--yes`, applying either command requires a real terminal and typing
`yes`; decline/EOF performs no destructive action. `--dry-run` never prompts.
Deletion dry-run is **online**; forgetting dry-run is **offline**. JSON results
contain no passwords or tokens. HTTP 404 is always **absent or inaccessible**,
never evidence that this account successfully deleted anything. A lost DELETE
response or ambiguous server failure returns nonzero `remote_outcome_unknown`
and the exact endpoint to retry. Never discover a replacement Repo by slug;
an exact retry that now gets 404 remains unconfirmed, not a success claim.

The PHP-independent `TestSyncConnectionForget`, `TestSyncRepoDelete`,
`TestSyncExplicitPairHold` and `TestSyncForgetPendingJournalBlocksLogin` checks
run under `make test-sync-local`.
They exercise built CLI/PTY confirmation and decline, offline/JSON behavior,
missing/legacy credentials, unrelated preservation, partial cleanup/retry,
replacement refusal, selected-store scope, catch-all holds, owner/auth failures,
pairing/registration failure retries, a completed reset during initial pairing,
and lost responses. These dummy-HTTP checks complement, not replace, actual
Laravel/PostgreSQL authorization, cascade and multi-client integration tests.
