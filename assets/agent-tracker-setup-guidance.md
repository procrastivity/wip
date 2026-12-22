# Wip tracker setup guidance

Read `wip plumbing toolsmith asset agent-write-guidance.md` before making configuration changes. This setup guidance does not authorize tracker access, approval, or flushing queued work.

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
`wip plumbing outbox flush`, under the write guidance's current-turn approval rule.

The sequence describes initial setup, not resetting existing settings on every change.
