# Concurrent edits and amendments

BDS-306 qualifies existing client behavior; it does not introduce a merge rule.
The Server-owned `TestClientConcurrentAmendmentConformance` journey runs the
same real-client assertions through both disposable backend adapters. Each
client has an independent HOME and store; no live store is an input.

## Expected outcomes before qualification

These expectations follow the current write surface and portable classifiers.
They are not a claim that independent conflicting histories converge.

| History | Expected application and retained state |
| --- | --- |
| A replaces a Step; B receives it, then removes the replacement | Both amendments integrate in causal order. The old and replacement identities remain tombstoned, with their original titles and source evidence. A third empty client reconstructs both tombstones. |
| A replaces a Step while B independently removes that same Step | Each writer keeps its accepted local amendment and retains the other's group as conflict, with no partial effects. A fresh client integrates the first published amendment and conflicts the other. Reversing independent publication order changes the fresh client's accepted history; it does not reverse either writer's causal history. |
| A and B independently create a workplan on the same Matter | Each keeps its own exact bytes and retains the other claim as conflict. A fresh client keeps the first published workplan. No last-writer-wins overwrite or content merge is implied. |
| A and B independently append findings against an accepted shared baseline | Both segments integrate with their original identities and exact, distinct bytes. This append-only case differs from create-once workplans. |
| Each writer appends a finding after its own competing workplan | The local finding remains accepted. The other finding waits as pending because its workplan predecessor did not integrate. A fresh client retains only the first publisher's plan and dependent finding, plus the rival plan conflict and finding wait. Do not reorder those commands to manufacture independent appends. |
| A and B independently create different Matters at the same locator | Each keeps its own identity; importing the occupied Repo address conflicts without merging nodes. A fresh client accepts the first published identity and retains the other claim as conflict. |
| A repeats a Matter locator sequentially in one Repo | The normal write surface rejects it before committing, with `validation.locator-collision`. The same locator in a different Repo remains valid. |
| An amendment arrives before its birth/baseline | It waits as pending, then integrates after dependencies arrive and recheck succeeds. Existing `TestSharedStoreStepAmendmentPending` covers this; missing evidence is not independent competition. |

For the independent cases, replay must preserve the accepted nodes/content and
the conflict evidence, with no new effects or duplicate original exports. The
fresh client's expected state is specified independently, not inferred from
agreement between writers. Publisher, group, source Repo and exact source
strings must survive the feed and all three clients' receipts.

## Sequential proof does not order independent edits

PR #107 (BDS-336) already qualifies delayed starts across proven later
same-publisher ancestor findings, gate closures and exemption repairs, including
negative provenance and competing-history controls. PR #108 (BDS-337) retains
cross-publisher cancellation and its dependent waits. PR #109 (BDS-338) admits
only historical gate closes proven to precede same-publisher migration
declarations, while keeping new-close validation strict. Those cases remain in
their existing tests; this qualification does not duplicate them or relax their
boundaries. Terminal cancellation is not an amendment merge mechanism.

The existing Server-owned lifecycle journey covers independent node families,
sequential start/pause/resume/finish/cancel, reorder/remove, lost acknowledgment,
later cross-client edits and third-store reconstruction. It is not evidence of
same-node concurrent amendment convergence.

## Locator atomicity remains a separate policy boundary

`CreateMatter` checks Repo/locator before entering `Commit`. The live
`nodes_locator` index covers `(matter, locator)`, which cannot enforce
Repo-scoped uniqueness between roots because each root is its own Matter.
Portable admission separately checks occupied addresses in the receiver Repo;
`TestSharedStorePortableMatterLocatorScope` already proves atomic rollback of a
group containing two colliding root births. That import check does not prove
atomicity of concurrent local commands or direct event projection.

Do not add a uniqueness migration on the strength of sequential rejection.
Before changing runtime semantics, decide how to represent two already accepted
offline root identities at one address, whether and how users resolve the
retained conflict, and how replay/rebuild handles existing duplicate roots.
Likewise, converging independently accepted replace/remove or workplan claims
requires an explicit resolution policy. This qualification preserves current
offline writes and retained conflicts; it does not choose a new winner rule,
rename identities, acknowledge conflicts or repair live data.

## Disposable qualification evidence

On December 14, 2026, the unchanged runtime at Wip `5b7f68a9` passed both
independent publication orders through Server `b5633e6b` and Cloud `f8848875`.
The shared journey ran with Go's race detector. All four API/client case
records per backend passed, including exact source receipts, explicit
three-store outcomes and inert replay; both evidence scans reported no leaked
secrets. The combined fixture retains three conflicts and one dependent wait
per store, without queued uploads. This is expected retention, not failed sync
or convergence of independent accepted histories.

Wip's `make check` and the existing tagged amendment, locator-scope,
same-publisher recovery, cross-publisher cancellation and historical gate-close
tests also passed. The ordinary CLI locator test now exercises identical
locators in two Repos sharing one local database.

The Server-owned `scripts/qualify-conformance.py` includes the amendment journey
alongside the existing lifecycle, priority and deterministic-overlap cases. It
uses the existing adapters and their generated disposable state, not a new
sync engine. Set its existing `WIP_CLIENT_REPO`, `WIP_CLOUD_PATH`,
`WIP_CONFORMANCE_BASE` and PostgreSQL connection variables as documented by the
script. A focused run selects `^TestClientConcurrentAmendmentConformance$` in
`contract/fixtures/internal/clientjourneys` with either target descriptor.

These selected cases do not exhaust every pair of amendments or prove atomic
uniqueness for simultaneous native commands. That limitation and the policy
decisions above remain explicit; no runtime migration, live repair or Hybrid
deployment is required by this documentation/test-only change.
