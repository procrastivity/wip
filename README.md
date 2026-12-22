# wip

wip is a personal, agent-friendly project-management CLI. It tracks real
work — Matters, Stages, Steps — through a verb surface (`wip next`,
`wip plumbing start`, `wip plumbing finish`, …), records every write as an event, and
queues tracker writes in an outbox that only a person approves and
flushes. It is built for a solo developer who works alongside coding
agents: the same verbs serve both, and `wip install` projects the tool
into each detected agent harness as a generated, stamped skill.

Built on the [toolsmith contract](https://github.com/procrastivity/toolsmith)
(`toolsmith/v1` — the manifest declares it): a single static Go binary
that projects itself into agent harnesses as generated, stamped skills.

The Go implementation lives on `main`. The original bash implementation is
preserved on `bash-final`; existing release tags are unchanged.

Explicit Matter dispatches support [advisory ownership](docs/advisory-ownership.md):
offline claims, exact takeover/release, stable store locations and separate
worktree attention. They do not enable a daemon or turn Cloud sync into a lock.

## Install

Install the binary first, then optionally project it into an agent harness.
Neither binary installation nor `wip version` opens or migrates a WIP store.

### GitHub release binary

Install the latest release to `~/.local/bin/wip` — no checkout or Go toolchain
required. The installer supports **Linux amd64** and **macOS arm64** and requires
`curl` plus either `sha256sum` or `shasum`.

```sh
curl -fsSL https://github.com/procrastivity/wip/releases/latest/download/wip-install.sh -o /tmp/wip-install.sh
sh /tmp/wip-install.sh
```

Put the destination on PATH and verify which binary your shell selects:

```sh
export PATH="$HOME/.local/bin:$PATH"
hash -r
command -v wip
wip version
```

Keep the PATH setting in your shell's startup configuration for future sessions.
Re-run the installer to update. Installation replaces an existing `wip` file
**or symlink** with the verified binary; it never follows a development-build
symlink or overwrites its target. No separate symlink removal is needed.

This installs only `wip`. It never changes stores or installs harness skills
automatically.

### Optional: agent harness skills

Once the binary is on PATH, install its generated skills separately:

```sh
wip install                 # project into every detected harness
```

`wip install <harness>` targets one harness; `wip uninstall <harness>`
removes exactly what install wrote; `wip doctor` reports stale or
drifted projections.

Agent write policy is also available through `wip plumbing toolsmith asset
agent-write-guidance.md`. Tracker setup loads separately. See
[agent guidance](docs/agent-guidance.md) for commands, override behavior,
and the boundaries between this local PoC, agent evaluation, and rollout.

### Installation options and verification

**Pin a release.** `WIP_VERSION` selects the binary's release tag. To pin both
the installer and the binary, use the same tag in the download URL and the
environment. For example, [v0.3.1](https://github.com/procrastivity/wip/releases/tag/v0.3.1)
publishes both:

```sh
curl -fsSL https://github.com/procrastivity/wip/releases/download/v0.3.1/wip-install.sh -o /tmp/wip-install.sh
WIP_VERSION=v0.3.1 sh /tmp/wip-install.sh
```

**Choose a destination.** Set `WIP_INSTALL_DIR` to override `~/.local/bin`.
For a disposable trial without replacing your daily binary:

```sh
install_dir=$(mktemp -d)
WIP_INSTALL_DIR="$install_dir" WIP_VERSION=v0.3.1 sh /tmp/wip-install.sh
"$install_dir/wip" version
```

`WIP_BASE_URL` selects another trusted GitHub repository with the same release
asset layout. Windows and other architectures are not published by this pipeline.

**Download verification.** You can inspect `/tmp/wip-install.sh` before running
it. The installer downloads the selected binary and `SHA256SUMS` from the same
release and checks the binary before replacing the destination. The script and
checksum file are trusted GitHub/HTTPS inputs: the checksum detects transfer
corruption, not a compromised release or installer.

**Nix alternative.** Install the same release binary with Nix, then use
the same optional harness step above:

```sh
nix profile install github:procrastivity/wip/stable
```

`stable` names the latest release. To pin one release, use its
`bin-vX.Y.Z` tag, for example
`nix profile install github:procrastivity/wip/bin-v0.3.1`. Both hold a
generated flake that installs the release's prebuilt binary (Linux amd64,
macOS arm64), so Nix compiles nothing. `contrib/promote-stable` writes
them after each release. The `vX.Y.Z` tags build from source, and
`github:procrastivity/wip/main` builds unreleased work.

To follow `main` between releases, install the newest unstable build (a
prebuilt binary, not a release):
`nix profile install 'github:procrastivity/wip?ref=unstable'`. Only the
newest 10 unstable builds stay downloadable, so pin `stable` or a
`bin-vX.Y.Z` tag when a pin must last. Unstable builds run daily, after
each successful release, and by hand from the Unstable workflow in the
Actions tab or with `contrib/release --unstable` (which watches the run;
`--force-unstable` builds even when `main` did not change). They build
current `main` only when it changed since the last unstable build.

## Register a Cloud account

From a checkout containing the helper, use Python 3 and curl in your WSL/Ubuntu
terminal. This script is separate from the installed `wip` binary:

```sh
python3 scripts/register-account.py https://your-wip-server.example.com
```

The endpoint is the only argument. The helper prompts for account details and
a hidden password, then waits for a verification link from your inbox or, for
log-only mail, the application's logs. Paste the link at its hidden prompt;
enter `resend` to request another or `login` to recover an expired session.
If the account already exists or an earlier attempt was interrupted, choose
`existing` at startup instead of registering again. HTTP is available with an
explicit warning for disposable local testing; use trusted HTTPS for real accounts.

After verification, optional CLI login prompts for the password again and saves
a normal named connection. Separate names such as `preview` and `work` can stay
logged in concurrently; existing connection names are never overwritten by this
helper. It does not pair projects or synchronize work.

Cookies and responses use a private temporary directory (0700, files 0600).
Passwords and signed links are not command arguments. The helper attempts session
logout and removes temporary files on completion, errors, Ctrl+C and SIGTERM;
forced termination/power loss cannot guarantee cleanup. Durable CLI credentials
are separate and remain managed by `wip`. No mail or server settings are changed.

Run the helper's terminal/HTTP regression checks with `make test-registration`.

For secret-free runtime Orb authentication, see [Wip connections in Amp Orbs](docs/amp-orbs.md)
for the named Amp provider, trusted-browser approval, renewal and logout. This
currently requires the matching unreleased Wip Cloud implementation.

## Recover a local store

Stop writers and cleanup, then use `wip plumbing recovery backup` to retain
the complete local database and its spilled content together. Use
`wip plumbing recovery restore` to verify and recover into a new directory.
See [backup, retention and restore](docs/local-recovery.md) before relying on
a copy. Automatic migration backups contain only the database.

## Transfer work offline

Use `wip export` and `wip import` to move selected Matter snapshots and backlog
entries, including planned entries and their linked Matters, between explicit
local store copies. No Cloud account or checkout is required. Inspect and review
plans before applying; preserve both host originals and their sibling blobs.
Import never starts transport, but supported imported work follows the target
project's existing pairing on the next ordinary sync. See the
[offline transfer workflow and coverage](docs/local-transfer.md).

## Develop

```
direnv allow      # or: nix develop
make check        # lint + test
make hooks        # pre-commit, both stages
```

### Tests without loopback TCP

Some workstation intrusion-detection tools flag tests that open loopback TCP
ports, and then block real localhost connections for a period. When that
happens, set `WIP_TEST_SKIP_TCP=1` for local runs:

```
WIP_TEST_SKIP_TCP=1 make check
```

- The variable skips the tests that open a loopback TCP listener: 18 sync and
  transfer tests in `internal/cli`. With `-tags sharedstoreexperiment`, it
  also skips 92 tests in `internal/store`.
- Tests that use in-memory transports open no TCP port, so they always run.
- CI does not set the variable, so CI still runs every test.

When a new test needs a TCP listener, call `testenv.SkipIfNoTCP(t)`
(`internal/testenv`) before it listens or dials. When a shared fixture opens
the listener, call it once in the fixture.

### Amp orbs

Project orbs install the locked Nix development shell from `.agents/setup`.

Orb files are disposable. GitHub commits and Linear roadmap
state are the recovery anchors. If dogfooding needs a legacy WIP store, create a
fresh orb-local store; never import, mount, copy, or route to a live store from
another machine.

Version stamps come from `vX.Y.Z` release tags (the Makefile's `git describe` pair);
pushing an annotated `vX.Y.Z` tag is the only human release action.
`contrib/release --major|--minor|--patch|vX.Y.Z` cuts it: it runs the gate,
pushes the tag, then watches the release run with `gh` and stops at once if
the run fails. `--no-watch` skips the watch and polls the release assets
instead (the script does the same when `gh` is missing or not logged in).
CHANGELOG.md is generated per release, never committed.

## Design of record

The design of record lives in a sidecar planning repository (`wip-reboot`:
MODEL.md, one workplan per Matter), deliberately outside this repo.
Decisions worth keeping land here as findings on the Matters that made
them; the code and its comments carry the rest.
