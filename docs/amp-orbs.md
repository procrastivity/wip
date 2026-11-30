# Wip connections in Amp Orbs

Amp authentication is an explicit named-connection provider. It does not change
ordinary offline Wip use, require Amp for password connections, pair projects,
upload work during login, or start a background sync loop. It requires a Wip
Cloud deployment with Amp authentication enabled and a matching audience.
The bootstrap command described below is included starting with Wip v0.3.3.

## What gets configured on the Amp side

There is no Wip OAuth application to register in Amp, no personal Amp API key to
copy, and no Wip token to store in Amp Secrets. Runtime Orbs already have Amp's
rotated workload identity. Wip privately runs:

```sh
amp orb id-token --audience "$WIP_AMP_AUDIENCE"
```

You do **not** need to run that command yourself: it prints a credential. Wip
captures it in memory and sends it only to the selected Wip origin. Do not enable
shell tracing, paste proofs into threads, or save them in setup scripts/snapshots.
See [Amp's official OIDC documentation](https://ampcode.com/docs/orbs/handling-secrets#oidc).

In Amp's personal environment-variable settings, set these **non-secret** values
to reuse your deployment across projects. Project/workspace values also work;
personal values take precedence. Installation hooks are still per primary project.

| Variable | Value |
| --- | --- |
| `WIP_SERVER` | The trusted HTTPS Wip deployment origin, without a path |
| `WIP_AMP_AUDIENCE` | Exactly the deployment's server-side `AMP_OIDC_AUDIENCE` |

`sync bootstrap` reads these variables as defaults for **new** pairings. Other
commands below pass them explicitly. Consumer projects follow the latest published
release using the lifecycle hooks below; no personal version variable is needed
during shared setup. The audience is a public identifier, not a password and
not an access grant. Wip still requires an explicitly approved account association.
This release grants the linked Wip account's existing permissions account-wide;
Amp project/repository configuration is not an authorization filter.

For a new deployment, use its trusted HTTPS origin plus `/identity/amp` as the
audience. With `WIP_SERVER` set to that origin, derive the client example value:

```sh
export WIP_AMP_AUDIENCE="${WIP_SERVER%/}/identity/amp"
```

Configure Cloud's `AMP_OIDC_AUDIENCE` to that exact value. The URI identifies the
recipient; it does not need to serve an endpoint. Use distinct origins/audiences
for production and staging, and keep each stable when branches change. This is
a naming convention, not automatic configuration or an HTTPS-only audience
restriction. An existing configured audience remains valid; changing it requires
coordinating server configuration and named client connections.

## Install the binary, without authenticating during project setup

Consumer projects check GitHub's latest published release during setup and on
each activation/resume. They do not poll while the Orb runs continuously. Install
the released binary using curl, not Nix or a source build. The updater resolves
one release tag and uses that exact tag for both installer and binary, avoiding
a race if a new release appears during installation.

Save this executable Bash script as `.agents/update-wip` in the primary repository:

```bash
#!/usr/bin/env bash
set -euo pipefail

mkdir -p "$HOME/.cache/wip"
exec 9>"$HOME/.cache/wip/orb-update.lock"
flock -n 9 || exit 0
release_url="$(curl --proto '=https' --tlsv1.2 -fsS --connect-timeout 5 --max-time 10 \
  -o /dev/null -w '%{redirect_url}' https://github.com/procrastivity/wip/releases/latest)"
case "$release_url" in
  https://github.com/procrastivity/wip/releases/tag/?*) version="${release_url#https://github.com/procrastivity/wip/releases/tag/}" ;;
  *) printf 'Could not resolve the latest Wip release.\n' >&2; exit 1 ;;
esac
installed="$("$HOME/.local/bin/wip" version 2>/dev/null || true)"
if [[ "$installed" == "wip version $version ("* ]]; then
  printf 'Wip %s is current.\n' "$version"
  exit 0
fi

installer="$(mktemp)"
trap 'rm -f "$installer"' EXIT
curl --proto '=https' --tlsv1.2 -fsSL --connect-timeout 5 --max-time 10 \
  "https://raw.githubusercontent.com/procrastivity/wip/$version/scripts/install.sh" \
  -o "$installer"
timeout 40s env WIP_VERSION="$version" WIP_INSTALL_DIR="$HOME/.local/bin" sh "$installer"
"$HOME/.local/bin/wip" version
```

From `.agents/setup`, invoke it with a total timeout and keep failure nonblocking:

```sh
if ! timeout 60s .agents/update-wip; then
  printf 'warning: Wip update unavailable; keeping any existing binary\n' >&2
fi
export PATH="$HOME/.local/bin:$PATH"
```

Mark the updater executable (`chmod +x .agents/update-wip`). An already-current
binary skips installer and binary downloads. A nonblocking lock prevents parallel
updates, and failures warn without replacing a usable installation. The
installer verifies same-release SHA256 checksums and replaces the binary
atomically. Checksums do not independently authenticate a compromised publisher.
Following latest trusts future Wip releases; projects requiring reviewed upgrades
can instead deliberately pin both installer and binary to the same release.

Persist `$HOME/.local/bin` on PATH using the project's existing shell setup and
repair it during resume, after Amp applies the thread environment. Do not rely
solely on shell-profile changes made in shared setup snapshots.
For development of a version that is not yet released, build the exact checkout
with `go build -o "$HOME/.local/bin/wip" ./cmd/wip` instead. Wip's own
`.agents/setup` builds and installs its checked-out
source instead. Binary installation is separate from `wip install`, which
projects harness skills.

Do not authenticate in project setup/pre-setup: Amp's setup proofs lack the user
and thread claims required by Wip. Installation may run there; personal account
linking/login belongs in a running thread. No Wip credential cache should enter
a shared setup snapshot. Only the primary repository's lifecycle hooks run;
additional repositories do not need their own Wip installation hooks.
See [Amp's lifecycle documentation](https://ampcode.com/docs/orbs/customizing).

## Configure a new Amp project

Configure the hooks once on the **primary** project, preserving existing setup
and resume behavior. Either commit `.agents/update-wip`, the setup invocation
above and the resume integration below, or use the project's **Orb → Pre-setup
Script** setting to install Wip and generate the updater/resume files. Generated
files should be excluded with `.git/info/exclude`; do not overwrite tracked hooks.
If the project already has a pre-setup script, extend it rather than replacing it.

Reuse the personal deployment variables above and the existing approved Amp/Wip
account association. Additional repositories need no lifecycle hooks. Setup only
installs; runtime resume authenticates and runs the explicitly selected best-effort
pairing/sync policy. A new Orb does not need browser approval again unless the
association has been revoked. Initial linking still requires the browser flow below.

Amp refreshes project snapshots when base-branch hooks or project pre-setup settings
change. This prepares future Orbs; it does not update an existing Orb's checkout.

## First runtime: explicitly link and log in

Inside the running Orb, with the values above set:

```sh
wip plumbing sync login --connection orb --auth amp \
  --server "$WIP_SERVER" --audience "$WIP_AMP_AUDIENCE" --link
```

Wip prints a trusted-origin approval URL and comparison code to stderr and waits.
Open it in **your own trusted browser**, not an agent-controlled sign-in session.
Sign in to Wip, verify your email if required, confirm your password, compare the
code and both identities, and explicitly approve account-wide access. Sign-in or
password confirmation alone does not approve. Denial, expiry or interruption does
not enable the local connection; approval followed by a lost reply may have
created the server association, so retry login without `--link` before requesting
another approval. Ordinary online commands never initiate linking automatically.

Wip verifies `/api/me` before pinning the connection's Wip account. A saved name's
origin/account cannot be silently replaced. Each Amp registry entry stores provider,
audience, account, local login generation and logged-out state, **not** an Amp
proof, Wip access token or refresh token. Login revokes its verification token.

## Later threads and renewal

An already approved Amp user needs no new browser consent per project/thread.
In a new Orb with no saved connection, run the same login command **without**
`--link`. Use the same trusted origin and audience. Do not unconditionally run
login in resume: that would undo an intentional local logout. The bootstrap below
logs in only when the selected name has **no saved entry**. A resumed Orb with an
enabled saved connection needs no login; its next online operation mints fresh
runtime identity.

```sh
wip plumbing sync connections --json
wip plumbing sync repos --connection orb --json
```

Connections/status/bindings and ordinary local work remain offline; configured
authentication is not a claim that access is currently valid. Pairing remains
the only project-sync opt-in. Either select stable IDs and explicitly pair/run,
or opt into the unattended unique-match policy below. Logging in alone never
pairs or syncs.

Each online invocation gets a temporary Wip token. During a long operation,
JSON and blob requests renew before the token's deadline (30-second margin),
rechecking the immutable account and local connection generation. Tokens live
only in that process. Missing Amp, incompatible servers, denied/revoked access,
redirects and account mismatch fail closed: no password/account fallback and no
automatic replay of an administrative write after a 401 or lost response. Use
the existing operation's retry/reconciliation behavior for unknown outcomes.

## Best-effort initialization and sync on activation/wake

After account-wide browser approval, add this to the **primary** repository's
`.agents/resume`, preserving its existing work and failure status. Run from the
primary repository root. If an existing hook can exit early, integrate this so
that it still runs (for example, with an EXIT trap that preserves that status):

```sh
export PATH="$HOME/.local/bin:$PATH"
mkdir -p "$HOME/.cache/wip"
if ! timeout 60s .agents/update-wip >> "$HOME/.cache/wip/orb-update.log" 2>&1; then
  printf 'warning: Wip update unavailable; keeping any existing binary (see ~/.cache/wip/orb-update.log)\n' >&2
fi
if [ -n "${WIP_SERVER:-}" ] && [ -n "${WIP_AMP_AUDIENCE:-}" ]; then
  if ! "$HOME/.local/bin/wip" plumbing sync bootstrap >> "$HOME/.cache/wip/orb-bootstrap.log" 2>&1; then
    printf 'warning: Wip bootstrap unavailable; continuing Orb startup (see ~/.cache/wip/orb-bootstrap.log)\n' >&2
  fi
fi
```

That invocation is an explicit opt-in to automatic pairing of unique matches
across **all accessible organizations** on the selected Wip account, not an
organization allowlist or repository attestation from Amp. It uses named
connection `orb` by default; pass `--connection amp-preview` to reuse a different
existing name. It never rewrites configured connection/route definitions.
Ordinary `wip init` and its existing scoped onboarding policy are unchanged.

With no directory arguments, bootstrap processes the current directory first,
then Git checkouts immediately under `../repos/`, including paths with spaces
and linked worktrees (`.git` files). Explicit directory arguments replace that
inventory. For each checkout it:

1. Runs the same local initialization as `wip init`, independently of network
   availability. The usual identity remote is `origin`; it does not guess another
   remote or change an already-adopted identity.
2. Retains paused bindings and connection-forget holds without contacting Cloud.
   An active existing binding gets one pass at its retained server/account,
   regardless of changed bootstrap defaults; its connection's logout still wins.
3. For an unpaired remote-bearing Repo, obtains the named Amp connection only if
   its entry is absent, without `--link`. Existing provider/audience/account
   choices and logged-out entries are never replaced automatically.
4. Completes paginated discovery across the account. Exactly one normalized
   remote match is paired and gets one sync pass. No match, multiple matches or
   partial lookup leaves it local with a warning. No server Repo is created.
5. Warns and continues after a checkout's init/login/pair/sync failure. Pairing
   survives a failed first pass, so the next activation retries transfer against
   the same destination, not discovery or creation. Pending creation must be
   reconciled interactively, never replaced by another destination.

Per-checkout warnings are reported in stderr and the JSON result array and do
not make bootstrap exit nonzero. Invocation/storage/lock errors can exit nonzero;
the hook's wrapper still lets Orb startup continue. `--json` produces the same
per-checkout results without interleaving progress. Concurrent bootstrap calls
for the same credential location skip while an earlier invocation holds its OS
lock; a crashed process releases the lock automatically.

Keep the hook foreground. Amp stops waiting after ten seconds but leaves it
running. Login, discovery and pairing each have 30-second contexts; each pass
defaults to two minutes, configurable with `sync.onboarding.sync_timeout`.
These are separate bounds, not a ten-second completion guarantee. Wip's own
resume hook writes progress and results to `~/.cache/wip/orb-bootstrap.log` and
does not run bootstrap unless both deployment variables are set.

Consumer hooks update before bootstrap and still attempt bootstrap if the update
fails. Logs are `~/.cache/wip/orb-update.log` and
`~/.cache/wip/orb-bootstrap.log`. The update is bounded to 60 seconds separately
from bootstrap. This explicitly selected latest-release check is the exception to
keeping software installation in setup; no interactive linking belongs in resume.
No personal-global lifecycle hook is enabled by this integration.

## Update an existing Orb

An Orb with the current hooks checks for updates automatically when activated or
resumed. To update only its binary now, run from the primary repository root:

```sh
timeout 60s .agents/update-wip
"$HOME/.local/bin/wip" version
```

This does not pull Git changes, initialize projects or sync Wip data. To explicitly
attempt initialization, unique-match pairing and one sync pass afterward:

```sh
"$HOME/.local/bin/wip" plumbing sync bootstrap
```

Waking an old Orb runs its existing hooks; it does not pull new hooks from Git.
If the updater is missing or still pinned, integrate the current hooks into that
Orb while preserving local work and existing lifecycle behavior. Do not blindly
pull over an in-progress checkout or rerun the entire project setup just to update
Wip. Updating the binary alone does not install future update/resume hooks.

## Local logout versus account-wide revocation

```sh
wip plumbing sync logout --connection orb
```

Amp logout is offline and disables that named connection's automatic renewal,
including later requests from an already-running pass. It keeps its account pin,
local work and pairing. A new explicit login creates a new local generation, so
an old pass cannot resume merely because the name was logged in again. There is
no persisted temporary token for logout to revoke. Already-admitted requests can
finish; outstanding process-memory credentials expire within the server's
five-minute lifetime. This is not account unlinking or Amp account logout.

To stop **all** Orbs using the association and invalidate outstanding derived
tokens, use the trusted Wip browser page at
`$WIP_SERVER/account/connections/amp` and revoke the association. Renewals then
fail. Re-enabling it requires a new request and explicit browser approval.
Existing password/token connection logout still revokes its saved Wip token.

## Verification boundary

CLI tests use a fake Amp executable, never real proofs. The real-stack acceptance
test uses the existing disposable Laravel/PostgreSQL fixture, an isolated
synthetic signing-key cache and real signature/policy verification. A test proxy
shortens advertised token deadlines to exercise renewal across JSON and blob
transport without changing production lifetime. This is not a live-Amp canary,
release, deployment or confirmation that project repository attestation exists.
