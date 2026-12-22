# Agent guidance through the CLI

Wip serves its ordinary-write and tracker-setup guidance through the grouped Toolsmith asset command. Native skills remain supported and still include ordinary write policy; they link to tracker setup instead of loading its recipe and credential rules for every write.

## Read policy without opening a store

```sh
wip plumbing toolsmith asset agent-write-guidance.md
wip plumbing toolsmith asset agent-tracker-setup-guidance.md
```

These commands work outside a repository. They do not attach a clone, open a Dispatch, create a store, render generated files, or contact a tracker. The first command returns ordinary write guidance. Read the second only before configuring or changing a tracker backend, target, project, narration level, Matter binding, or credential setup. Finishing a Matter with an existing binding does not require tracker setup.

The command also reads other asset-relative names through the existing resolver; it is not restricted to these two policy files. Absolute names, traversal segments, and backslash-separated paths are rejected. There is no separate listing mode: `wip manifest --json` enumerates shipped assets.

Human stdout is the exact resolved asset bytes, without a version header or an added newline. Use `wip version` for binary identity. For provenance and machine-readable content:

```sh
wip plumbing toolsmith asset agent-write-guidance.md --json
wip plumbing toolsmith asset agent-write-guidance.md --verbose
```

JSON contains `path`, `link`, `resolved_from`, `sha256`, and `content`. `link` is `override`, `shipped`, or `embedded`; `resolved_from` is a filesystem path or `embedded`. Verbose diagnostics go to stderr. Missing assets return `not-found.asset` with exit 1; missing or extra arguments return exit 2.

This follows C8.6 in Toolsmith v0.1.0: the reserved group admits `asset <name>` and `shape <shape>`, not a new `guidance` member. Wip has no shape documents, so no shape group is invented. The earlier design's `plumbing guidance write` and `plumbing guidance tracker-setup` spellings never shipped and have no compatibility aliases. Existing domain commands are unchanged. A tool migrating a shipped flat asset/shape spelling must follow C8.6's hidden deprecated-command rule instead.

## The policy separates inspection from lifecycle work

- Inspection through nonmutating commands does not require refresh or Dispatch bookkeeping. Refresh itself remains a mutation, even when rendering content for reading.
- An isolated finding request does not authorize starting, selecting, or finishing work. The start/select/work/finish cadence applies when carrying authorized work through its lifecycle.
- Tracker bindings remain provenance, not proof of tracker state. Outbox approval and flushing still require the user's current-turn request. Ordinary writes retain these boundaries even though setup is deferred.
- If refresh would violate a user's selection restriction, surface the conflict before mutating. There is no new no-selection flag.
- Reconcile an uncertain write before repeating it. Finding append still appends; this change adds no duplicate suppression.

The generated content-read path remains unchanged. No policy-loading receipt, new approval dialog, or mutation precondition is added to the CLI. Returning the document does not prove that an agent retained or followed it.

## Overrides keep their existing meaning

Both documents resolve through user override, shipped default, then embedded fallback. The existing override path remains `$XDG_CONFIG_HOME/wip/agent-write-guidance.md`, or `~/.config/wip/agent-write-guidance.md` without XDG configuration. The setup document uses `agent-tracker-setup-guidance.md` alongside it.

Overrides replace whole documents; they are not merged. Existing unreadable-override fallback is unchanged. CLI reads resolve at use time, so changing an override takes effect on the next read without reinstalling. Generated skills capture the effective policy when generated; changing an override does not rewrite already installed skill bodies.

An old write-policy or judgment override can still contain tracker setup or the earlier lifecycle wording. This PoC does not rewrite user overrides. A legacy installed full skill may also contain that older text until explicitly regenerated through the existing installer. Drift protections and installed locations remain unchanged.

## Evaluation and rollout remain separate

The local PoC adds the asset reader, splits the policy, and updates the source templates used by all six native generators. It does not automatically edit `AGENTS.md` or `CLAUDE.md`, reinstall skills, remove command tables, or change discovery defaults. The managed-pointer path and fresh-context agent comparisons require their own evaluation and rollout decisions.

The candidate pointer is in the CLI discovery design artifact, not installed by this change. It directs bounded reads to `next`/`status` or `backlog list`/`backlog show`, loads ordinary guidance before mutations or tracker access, and loads setup guidance only for configuration changes. Guidance must be reloaded if its complete text leaves active context or the binary/effective policy changes. Its operational commands use the grouped asset spellings shown above.

## Local checks exercise the public contracts

```sh
nix develop --command go test ./internal/cli -run '^TestToolsmithAsset_' -count=1
nix develop --command go test ./internal/asset ./internal/manifest ./internal/harness/...
nix develop --command make check
```

The asset tests exercise the built binary, fresh no-store environments, embedded/shipped/override precedence, live override changes, exact bytes, JSON provenance, invalid names, and manifest registration. The native generation checks cover all six adapters. These checks do not establish model selection, policy compliance after compaction, or pointer-only write reliability.
