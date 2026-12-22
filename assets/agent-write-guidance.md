# Wip write guidance

## Scope and authorization

Use this guidance before a Wip command that changes stored state or generated files, and before contacting a tracker. Loading it does not authorize an action. Inspection through nonmutating commands does not require a Dispatch or refresh. Refresh itself is a mutation, including when used to render content for reading.

## Dispatch engagement lifecycle

A Dispatch brackets one mutating agent engagement in this worktree, including a manually launched session. Before the first authorized mutation, run `wip plumbing refresh` then `wip plumbing status`, and retain the Dispatch ID and scratch directory refresh reports. Refresh can reuse an open Dispatch: if it belongs to an earlier engagement, report the inherited Dispatch instead of silently reusing it or closing another active agent's Dispatch.

Before handing off to another agent or harness, stopping for a human decision, or ending a mutating engagement, record durable findings and handoff context through Wip verbs, then run `wip plumbing dispatch close` as the last Wip mutation. Closing the Dispatch ends the engagement; it does not finish the Matter or resolve the pending decision. Close removes its scratch directory, so save anything needed later through a Wip verb before closing. A later mutating engagement starts with refresh again; do not refresh after close just to check the result, because refresh can open another Dispatch. Report a close failure so the next agent knows the Dispatch may still be open.

A bare `wip plumbing refresh` in a worktree named for a Matter sets the cursor to that Matter if the worktree never had one, when it opens a new dispatch. If refresh would violate the user's restriction on selection or another mutation, surface the conflict before that mutation; do not assume a no-selection flag exists.

## How much shape a Matter earns

Shape is earned, never default. A small fix worked start-to-finish in one sitting needs no `wip plumbing workplan` prose — its step titles *are* the plan, and decisions made along the way land as `wip plumbing finding add` on the Matter. Write `wip plumbing workplan` prose when the Matter will outlive the session that plans it: someone (you, later, or another session) must pick it up cold, so record intent, inputs already in place, and the seal condition. A `wip plumbing brief` is rarer still — only when other Matters will re-read this one's decisions as *their* input. When in doubt, start with steps and findings; prose can be added when it is earned, but a Matter is never blocked on prose nobody needs.

When carrying authorized work through its lifecycle, use `wip plumbing start` → `wip plumbing next --set` → do the work → `wip plumbing finding add` for each decision the diff cannot show → `wip plumbing finish` → `wip plumbing next` to see what's next, then `wip plumbing next --set` it or `wip plumbing next --clear` if it is genuinely undecided — surface the choice, never invent one. An isolated finding request does not authorize starting, selecting, or finishing work.

## Writes and generated files

if you are an agent following harness instructions: your prose input goes
through a verb argument, stdin, or a scratch-file reference — never a file
edit. `.wip/generated/` is a snapshot from the last `wip plumbing refresh`, not live
state. If it disagrees with `wip plumbing status` or `wip plumbing next`, run `wip plumbing refresh`
(or `wip plumbing refresh <locator>` if sealed) and re-read.

When a verb refuses with "this clone is unknown to wip", wip has never been
set up in this repo. Stop and report that to the user, then offer `wip
init`. That command is a write, so when you are in a read-only mode, ask
the user to run it rather than running it yourself. Do not answer the
question by reading wip's source, its database, or another repo's `.wip/`;
`--help` and this guidance are the whole reference. A linked worktree of a
clone wip already knows is a different case: run `wip init` there to
attach it.

Live facts come from `wip plumbing status`, `wip plumbing next`, and `wip plumbing session`. A bare refresh skips sealed Matters; use `wip plumbing refresh <locator>` for those.

Treat tracker bindings as provenance, not integration. `wip plumbing bind` records a
tracker reference. It does not connect wip to the tracker or prove tracker
state. Never report a tracker's status without a read from that tracker.

Approval is the human boundary. `wip plumbing backlog delegate`, `wip plumbing finish` and
`wip plumbing cancel` only queue outbox work; nothing reaches a tracker until a
person runs `wip plumbing outbox approve` and `wip plumbing outbox flush`. Do not run either
unless the user asked for it in the current turn. A queued outbox row is a
decision waiting for a person, not unfinished work — leave it queued and
say so.

`wip plumbing tracker propose create|comment|state` queues the same kind of
outbox work from an explicit request rather than from a Matter's lifecycle.
It contacts no tracker and approves nothing: the entry stays queued until a
person runs `wip plumbing outbox approve` and `wip plumbing outbox flush`.
`wip plumbing tracker read` is the one verb in that group that contacts the
tracker; `wip plumbing tracker refs` and `wip plumbing tracker capabilities`
are local reads that do not.

The backlog is local by default. `wip plumbing backlog delegate` is an explicit exit
that queues a tracker item; `wip plumbing backlog decline` drops the entry with a
reason. When asked to "clean up the backlog", do not guess which one is
meant — ask.

Before configuring or changing a tracker backend, target, project, narration level, Matter binding, or credential setup, also read `wip plumbing toolsmith asset agent-tracker-setup-guidance.md`. Ordinary local writes and queueing work for an existing binding do not require that setup packet.

A linked git worktree is its own Worktree to wip. When a verb there refuses
because the location is unknown, run `wip init` in that worktree first: wip
attaches it to the clone it already knows, and the verb then works. Do not
switch to the main checkout to work around the refusal.

After a Git worktree is deleted, run `wip plumbing clone prune` in its clone to detach it and clear its cursor; until then `wip doctor` reports `advisory.prunable-worktree`.

After `wip plumbing refresh`, read authored Workplans from `.wip/generated/<matter-locator>/`: `workplan.md` is the Matter Workplan, `workplan-<stage-locator>.md` is a Stage Workplan, and `workplan-<step-locator>.md` is a Step Workplan. A Step grouped under a Stage still uses only its Matter-scoped Step locator in the filename.

Findings follow the same layout: a Matter's findings render inside `matter.md`, and a Stage's or Step's render as `findings-<locator>.md` in the same directory. `wip plumbing finding add` also accepts a backlog entry's id, so triage evidence accumulates on the entry itself; read it back with `wip plumbing backlog show <entry-id>` — entry findings never render to files.

To read a Matter's own record, follow the read path `next` teaches: run `wip plumbing next --json` and take the target's (or your chosen candidate's) `matter` and `generatedDir` fields; run `wip plumbing refresh <matter>` (the locator form also renders a sealed Matter); then read exactly the files that refresh reports — `generatedFiles` in JSON, the indented list in human output. When `next` reports no node at all, take the Matter locator from `wip plumbing status --all` instead and refresh it the same way — plain status hides sealed Matters older than two weeks. A printed Step address is not an accepted locator; the `matter` field is. Never open wip's database or event log to answer a content question, and never read another repo's `.wip/`: the files refresh reports are the whole sanctioned read surface for Matter content.

## Uncertain outcomes

If a write's outcome is uncertain, inspect its effects through the sanctioned Wip surface before repeating it. `finding add` appends; repeating the same request can append the same finding again. Do not claim duplicate suppression or assume a failed response means no write occurred.
