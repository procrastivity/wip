# Wip connections in Amp Orbs

Amp authentication is an explicit named-connection provider. It does not change
ordinary offline Wip use, require Amp for password connections, pair projects,
upload work during login, or start a background sync loop. This feature currently
requires the matching, unreleased Wip Cloud Amp implementation as well as this CLI.
Do not assume a published release or the public preview deployment has it yet.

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

In the Amp project's environment-variable settings, optionally set these
**non-secret** values for convenience:

| Variable | Value |
| --- | --- |
| `WIP_SERVER` | The trusted HTTPS Wip deployment origin, without a path |
| `WIP_AMP_AUDIENCE` | Exactly the deployment's server-side `AMP_OIDC_AUDIENCE` |
| `WIP_RELEASE` | An exact published release tag that includes this feature, once available |

These are examples used by the commands below, not environment variables Wip
automatically reads. The audience is a public identifier, not a password and not
an access grant. Wip still requires an explicitly approved account association.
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

For a consumer project's setup script, pin **both** the installer and binary to
the same reviewed published release. Replace the placeholders before use:

```sh
: "${WIP_RELEASE:?Set an exact published tag containing Amp authentication}"
installer="$(mktemp)"
curl --proto '=https' --tlsv1.2 -fsSL \
  "https://raw.githubusercontent.com/procrastivity/wip/${WIP_RELEASE}/scripts/install.sh" \
  -o "$installer"
WIP_VERSION="$WIP_RELEASE" WIP_INSTALL_DIR="$HOME/.local/bin" sh "$installer"
rm -f "$installer"
export PATH="$HOME/.local/bin:$PATH"
command -v wip
wip version
```

Persist that PATH in the consumer project's normal shell configuration. The
installer verifies same-release SHA256 checksums and replaces the binary
atomically. Checksums do not independently authenticate a compromised publisher.
Update by deliberately changing the pin, not by fetching latest on every resume.
For local development of these unshipped changes, build this exact checkout with
`go build -o "$HOME/.local/bin/wip" ./cmd/wip` instead of pretending a release
already contains them. Binary installation is separate from `wip install`, which
projects harness skills.

Do not authenticate in project setup/pre-setup: Amp's setup proofs lack the user
and thread claims required by Wip. Installation may run there; personal account
linking/login belongs in a running thread. No Wip credential cache should enter
a shared setup snapshot. No consumer setup/resume script is changed by this work.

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
`--link`. Use the same trusted origin and audience. Do not put automatic login in
resume: that would undo an intentional local logout. A resumed Orb with an
enabled saved connection needs no login; its next explicit online operation mints
fresh runtime identity.

```sh
wip plumbing sync connections --json
wip plumbing sync repos --connection orb --json
```

Connections/status/bindings and ordinary local work remain offline; configured
authentication is not a claim that access is currently valid. Pairing remains
the only project-sync opt-in. Select stable IDs from discovery, then explicitly
pair/run using the existing workflow. Logging in alone never pairs or syncs.

Each online invocation gets a temporary Wip token. During a long operation,
JSON and blob requests renew before the token's deadline (30-second margin),
rechecking the immutable account and local connection generation. Tokens live
only in that process. Missing Amp, incompatible servers, denied/revoked access,
redirects and account mismatch fail closed: no password/account fallback and no
automatic replay of an administrative write after a 401 or lost response. Use
the existing operation's retry/reconciliation behavior for unknown outcomes.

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
