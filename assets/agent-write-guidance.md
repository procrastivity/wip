## Dispatch engagement lifecycle

A Dispatch brackets one agent engagement in this worktree, including a manually launched session. Start each engagement with `wip plumbing refresh` then `wip plumbing status`, and retain the Dispatch ID and scratch directory refresh reports. Refresh can reuse an open Dispatch: if it belongs to an earlier engagement, report the inherited Dispatch instead of silently reusing it or closing another active agent's Dispatch.

Before handing off to another agent or harness, stopping for a human decision, or ending work, record durable findings and handoff context through Wip verbs, then run `wip plumbing dispatch close` as the last Wip mutation. Closing the Dispatch ends the engagement; it does not finish the Matter or resolve the pending decision. Close removes its scratch directory, so save anything needed later through a Wip verb before closing. A later engagement starts with refresh again; do not refresh after close just to check the result, because refresh can open another Dispatch. Report a close failure so the next agent knows the Dispatch may still be open.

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
`--help` and this skill are the whole reference. A linked worktree of a
clone wip already knows is a different case: run `wip init` there to
attach it.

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

Configuring a tracker takes six commands, in this order:

1. `wip init` attaches the clone to wip.
2. `wip plumbing outbox backend <name>` picks the tracker; the registered names
   are `github`, `gitlab` and `linear`, and an unknown name is refused
   with the list.
3. `wip plumbing outbox target <team-uuid>` is for Linear only; GitHub and GitLab
   read the project from the clone's remote URL and ignore the target.
4. `wip plumbing outbox project <project-uuid>` is optional and Linear-only:
   when set, every issue wip creates is filed in that project. GitHub and
   GitLab ignore it and read the project from the clone's remote URL.
5. `wip plumbing outbox level boundary|narrated` is optional; once a backend is
   set the level defaults to `boundary`, and only `narrated` must be
   chosen on purpose.
6. `wip plumbing bind <locator> <ref>` records which tracker item a Matter's
   boundary writes address.

Credentials come from the tracker CLI or environment already on the host,
never from wip: GitLab reads `WIP_GITLAB_TOKEN`, `GITLAB_TOKEN`, then
glab's own config; GitHub reads `WIP_GITHUB_TOKEN`, `GH_TOKEN`,
`GITHUB_TOKEN`; Linear reads `WIP_LINEAR_TOKEN`, `LINEAR_API_KEY`. None of
these commands contacts the tracker. Writes queue in the outbox and reach
the tracker only after a person runs `wip plumbing outbox approve` and
`wip plumbing outbox flush`, as the approval paragraph above says.

A linked git worktree is its own Worktree to wip. When a verb there refuses
because the location is unknown, run `wip init` in that worktree first: wip
attaches it to the clone it already knows, and the verb then works. Do not
switch to the main checkout to work around the refusal.

After `wip plumbing refresh`, read authored Workplans from `.wip/generated/<matter-locator>/`: `workplan.md` is the Matter Workplan, `workplan-<stage-locator>.md` is a Stage Workplan, and `workplan-<step-locator>.md` is a Step Workplan. A Step grouped under a Stage still uses only its Matter-scoped Step locator in the filename.

Findings follow the same layout: a Matter's findings render inside `matter.md`, and a Stage's or Step's render as `findings-<locator>.md` in the same directory. `wip plumbing finding add` also accepts a backlog entry's id, so triage evidence accumulates on the entry itself; read it back with `wip plumbing backlog show <entry-id>` — entry findings never render to files.

To read a Matter's own record, follow the read path `next` teaches: run `wip plumbing next --json` and take the target's (or your chosen candidate's) `matter` and `generatedDir` fields; run `wip plumbing refresh <matter>` (the locator form also renders a sealed Matter); then read exactly the files that refresh reports — `generatedFiles` in JSON, the indented list in human output. When `next` reports no node at all, take the Matter locator from `wip plumbing status --all` instead and refresh it the same way — plain status hides sealed Matters older than two weeks. A printed Step address is not an accepted locator; the `matter` field is. Never open wip's database or event log to answer a content question, and never read another repo's `.wip/`: the files refresh reports are the whole sanctioned read surface for Matter content.
