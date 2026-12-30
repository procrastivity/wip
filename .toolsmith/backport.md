<!-- Moved here from procrastivity/toolsmith `backport/wip.md` (main at 6cbffd5) on 2026-12-14,
     so that each tool keeps its own toolsmith notes. Paths in code spans
     are wip paths unless the text says they are in the toolsmith
     repository, such as its evidence/, DECISIONS.md and assets/. -->

# Back-port punch list — `wip`

Fixes flowing back into `wip` (branch `main`, module
`github.com/procrastivity/wip`) from the toolsmith contract. wip is the
reference implementation, so a gap here is a gap in the fleet's
most-copied source.

Audited 2026-12-14 at `8516039`, against toolsmith `main` at `2c43028`
(CONTRACT.md v1.10). Items 27, 29 and 30 come from later toolsmith
changes. The mechanical half comes from `go run ./cmd/toolsmith check` in
the toolsmith checkout. The rest comes from reading the code, the git
history, and the toolsmith playbook's audit list ("Auditing an existing
tool's release kit" in `assets/playbook/release-and-hygiene.md`).

Every clause that the 2026-09-10 list cited still means the same thing in
v1.10. C4.2, C4.4, C4.6 and C4.7 gained text for component targets (T40,
T45). That text does not apply to wip's tree targets.

Nothing below is urgent. Each item names its clause or T-row, so a
session can pick one up alone. Each item has a `Status:` line, as
toolsmith's T49 asks. Remove an item when its fix lands in wip. The git
history of this file keeps the removed items. Do not use a number again:
the next item is 31.

---

## Open

**15. The manifest carries no `contractReconciledMinor` (C3.10, T25).**
Status: open

The checker reports it. The `Manifest` struct
(`internal/manifest/manifest.go:98`) has no field for it. The last whole
reading pass read v1.3 (`docs/contract-backport/decisions.md`,
`ce8225a`). A delta review read v1.4 and v1.5 and recorded C3.10 as a
gap (`docs/release-installer/decisions.md`, `8a95dcd`). The contract is
now v1.10, so a reading pass owes these rows:

- v1.6: C5.5 (T38), optional project-local assets.
- v1.7: C4.2, C4.4, C4.6 to C4.9 (T40), optional component targets.
- v1.8: C1.1, C6.2, C6.4, C6.5 (T42), GitLab as a second forge. Read
  the new C6.2 strict-pair form here (wip has it since `a1124b0`).
- v1.9: C6.5 (T43), service and container images. Read item 20 here.
- v1.10: C4.6 (T45), components added in a later release.

Follow toolsmith's `assets/playbook/reconcile.md`. Record the verdicts in
a `docs/<matter>/decisions.md`. Then add `contractReconciledMinor` with
the minor you read, and update the manifest and digest assertions that
pin the output. Do not set the integer before the review record exists.

**17. `release.yml` triggers on `v[0-9]*` (C6.4).**
Status: open

`.github/workflows/release.yml:12` has `tags: ['v[0-9]*']`. A
hand-pushed `v1.2.3-rc1` then publishes a release. Since `a1124b0`,
the binaries of that release also stamp an earlier version. Use
`tags: ['v[0-9]+.[0-9]+.[0-9]+']`, as the skeleton does.

**18. The Nix installer steps keep the diagnostics upload.**
Status: open

No `DeterminateSystems/nix-installer-action` step sets
`diagnostic-endpoint: ""`. There are six such steps:
`.github/workflows/ci.yml:27`, `:37`, `:49`, `:63`,
`.github/workflows/release.yml:29` and
`.github/workflows/sync-integration.yml:104`. The post-job upload can time
out and fail a job whose real work passed. Add the input to each step.

**20. `sync-integration.yml` pulls `postgres:17` by tag (C6.5, T43).**
Status: open

`.github/workflows/sync-integration.yml:22` names the service image with
no `@sha256:` digest. C6.5's service-image rule reads only `ci.yml` and
`release.yml`, so the checker does not see this file. The reason for the
rule applies here too: a tag is a mutable pointer. Pin the digest, or
record why this third workflow stays outside C6.5.

**21. `WIP_RUNTIME_DIR` has no test-seam comment (C2.6).**
Status: open

`internal/runlock/runlock.go:62` reads `WIP_RUNTIME_DIR`, a `WIP_*_DIR`
env var. C2.6 says such a var is a test seam only, and its comment says
so. The comment on `Root` (`internal/runlock/runlock.go:60`) does not say
so. The reason is only in `evidence/dogfood/surface-3-decisions.md:79`.
Add one comment line at the read.

**22. CI has no caches (advisory).**
Status: open

`ci.yml` has no Nix-store cache (`nix-community/cache-nix-action`) and no
Go cache (`actions/cache`). The playbook adds both, SHA-pinned, and saves
them only from pushes to `main`. `release.yml` takes no cache on purpose.
If you add the Nix-store cache, add the five store-optimisation changes
from the playbook in the same change. Without them a restore can break
Nix later.

**27. Port the release branch guard and the remote/default-branch fixes (T48).**
Status: open

wip's kit copies (PRs #117 to #119) are renders of toolsmith `2c43028`.
After that, toolsmith `main` added T48. `contrib/release` now refuses a
release from a branch that is not the remote's default branch, unless you
pass `--allow-branch`. It reads the branch's upstream remote and the
remote's default branch instead of hard-coding `origin` and `main`. It
passes them to `promote-stable` as `--remote` and `--default-branch`.
`publish-unstable` names the default branch in the unstable README. The
diff touches `assets/_forge/github/contrib/release`,
`assets/_forge/github/contrib/publish-unstable` and
`assets/_skeleton/contrib/promote-stable` in the toolsmith repository.
PRs #117 to #119 merged on 2026-12-15. Re-render those three files from
toolsmith `main`. Keep wip's one `--no-follow-tags` comment in `contrib/release`.
Three upstream notes from the reviews belong to toolsmith, not wip. The
explicit `contrib/release vX.Y.Z` form has no ordering or already-on-origin
check, the unstable success text claims a build even when the change gate
skipped it, and `contrib/update-vendor-hash` gives an unclear message when
`nix` is not on PATH.

**29. Use `prev.stdenv.hostPlatform.system` in `overlays.default` (C1.6, T35).**
Status: open

Toolsmith PR #40 (merge `b545b0b`, 2026-12-18) changed the overlay to read
`self.packages.${prev.stdenv.hostPlatform.system}.default`. On nixpkgs
26.05, each evaluation of the old name `prev.system` shows a warning. The
new attribute also exists on the nixos-25.05 channel, so the change is
safe on both channels.
In wip, only `contrib/binary-flake.nix.in` (line 54) has the old line.
wip's `flake.nix` has no `overlays.default`, and item 30 adds it.

**30. Export the Home Manager module (C4.1, ADR-0022).**
Status: open

Toolsmith ADR-0022 (PR #41, merge `a0b1957`) and PR #42 (merge
`5b15277`), both 2026-12-18, make the skeleton flakes export
`homeModules.default`, a Home Manager module. The module adds the package
to `home.packages` and runs `wip install` after `writeBoundary`, so a
Home Manager rollback also rolls back the skills. Its options are under
`programs.wip`: `enable`, `package`, `harnesses` and
`failOnInstallError`. xwf and xmr already ship the same module.

To adopt it, with the paths of the toolsmith repository on the left:

1. Copy the block between `# BEGIN home-module` and `# END home-module`
   from `assets/_skeleton/flake.nix` into `flake.nix` and
   `contrib/binary-flake.nix.in`, after `overlays.default`. Replace
   `toolname` with `wip`.
2. Copy `assets/_skeleton/scripts/home_module_test.go` into `scripts/`.
   It keeps the two blocks equal.
3. Add the "Home Manager" section of `assets/_skeleton/docs/install.md`
   to the install section of `README.md`, which holds wip's install docs.
4. Run `make check` and `nix flake check`.

wip's `flake.nix` has no `// { ... }` attribute set after the
`eachDefaultSystem` call, and no `overlays.default` (T35). Add both as
the skeleton has them, then put the block after the overlay.

---

## Not a defect

Recorded so nobody "fixes" them:

**13. doctor.findings-present conforms (C2.5, T26).**
Status: declined — not a defect: contract v1.2 sanctions <verb>.findings-present

Contract v1.2 sanctions the form (`internal/verbs/doctor/doctor.go:195`).
Do not rename it into `validation.*`.

- **Nix stamps the commit, make stamps the tag (C1.7).** `flake.nix:14`
  documents it. A VERSION file would be a second copy of a fact.
- **CHANGELOG.md is absent from the index (C6.3).** Correct.
- **`WIP_*_SKILLS_DIR` env vars (C2.6).** They are test seams, and the
  comment on each `SkillsDirEnv` constant says so.
- **No component-target receipt code (T40, T45).** wip has only tree
  targets, so the playbook's pre-T45 receipt item does not apply.
