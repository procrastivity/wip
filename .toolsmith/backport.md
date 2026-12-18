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
(CONTRACT.md v1.10). Toolsmith `main` has moved to `6f8b0a9` since (T48,
T49). Item 27 tracks the kit changes. This file follows T49's item status
lines. The mechanical half comes from
`go run ./cmd/toolsmith check` in the toolsmith checkout. It audited 14
clauses and reported 2 findings: C3.10 and C6.2. The rest comes from
reading the code, the git history, and the toolsmith playbook's audit
list ("Auditing an existing tool's release kit" in
`assets/playbook/release-and-hygiene.md`).

Every clause that the 2026-09-10 list cited still means the same thing in
v1.10. C4.2, C4.4, C4.6 and C4.7 gained text for component targets (T40,
T45). That text does not apply to wip's tree targets.

Nothing below is urgent. Each item names its clause or T-row, so a
session can pick one up alone. Items 1 to 14 keep their old meaning in
older notes. Items 15 to 22 are gaps found on 2026-12-14. Items 16 and
19 landed on 2026-12-15 with items 23 to 26, and the others are open.
Item 27 is new. Each item starts with a `Status:` line,
as toolsmith's T49 asks.

---

## Landed 2026-12-15

Each of these gaps had a Matter, and each PR merged on 2026-12-15. The
detail below describes `main` at `8516039`, before the merges.

**23. Stable kit refresh and the cliff tag anchor (C6.2, T39).**
Status: landed 6849720

Matter `stable-kit-refresh`, branch `matter/stable-kit-refresh`, PR #117.
This item has no backlog entry.
- The checker reports C6.2. `cliff.toml:48` has the unanchored
  `tag_pattern = "v[0-9]*"`. wip has 10 `bin-v*` tags, so the release
  notes span every earlier release. Use the anchored
  `"^v[0-9]+\\.[0-9]+\\.[0-9]+$"`.
- wip has the old stable kit: `contrib/stable-flake.nix.in` and no
  `contrib/lib/binary-flake.sh`. It lacks the forge overrides, the
  `--assets-dir` dry run, and the retried downloads. The stale-branch
  refusal and the tag cleanup belong to `contrib/release`, so they come
  with `release-run-watch`.
- `contrib/promote-stable:225` probes readiness with HEAD
  (`curl -fsSLI`). `contrib/promote-stable:253` and `:279` download with
  plain `curl -fsSL` and no retry window. Port the GET probe and
  `bf_download` from `contrib/lib/binary-flake.sh`.
- `SHELLCHECK_FILES` (`Makefile:15`) omits `contrib/promote-stable`. The
  script passes shellcheck today. The skeleton's list names it and
  `contrib/lib/binary-flake.sh`.

**24. Unstable track (T41, T47).**
Status: landed 26e7aa1; backlog 01M9V1VF0719JNM36NV20GN5CM

Matter `unstable-track`, PR #118, stacked on `stable-kit-refresh` (PR
#117). wip has no `contrib/publish-unstable` and no
`.github/workflows/unstable.yml`. The Matter adds the release handoff
(T47) with the track, and the strict `git describe` pair in the
`Makefile` (item 16).

**25. Release-run watch (T46).**
Status: landed a1124b0; backlog 01M9V1VF7SR8JKV4EG2866T957

Matter `release-run-watch`, PR #119, stacked on `unstable-track` (PR
#118). It ports the skeleton's `contrib/release`, so it also
closes the `contrib/release` half of item 16 and item 19. After the tag
push, `contrib/release` prints the Actions URL and calls
`contrib/promote-stable --wait 1800` at once (`contrib/release:162`). A
failed `release.yml` shows only when the 30-minute asset poll times out.

**26. Scripted vendorHash re-pin (T44).**
Status: landed 990f792; backlog 01M9K6DCSST82TS6WG90Y5J1HV

Matter `vendor-hash-script`, PR #115.
`flake.nix:28` pins `vendorHash` by hand, and there is no
`contrib/update-vendor-hash`. The PR adds the script, `make deps` and
the `vendor-hash` hook.

**16. `git describe` uses the loose form (C6.2, T42).**
Status: landed a1124b0

`Makefile:7` runs `git describe --tags --match 'v[0-9]*' --always --dirty`.
`contrib/release:78` runs the same loose `--match`. An rc tag
(`v1.2.3-rc1`) or a two-part tag (`v1.2`) can reach the stamp. With
`--always`, an untagged build stamps a bare sha. Use
`--match 'v[0-9]*.[0-9]*.[0-9]*' --exclude 'v*[!0-9.]*'` with no
`--always` in each file that runs `git describe`. Then the stamp is `dev`
when there is no tag. The checker accepts both forms, so it reports
nothing here. `unstable-track` fixed the `Makefile` (`26e7aa1`), and
`release-run-watch` fixed `contrib/release` (`a1124b0`).

**19. `contrib/release` picks a first tag silently.**
Status: landed a1124b0

With no release tag, `CURRENT` is empty (`contrib/release:78`), and
`--patch` picks `v0.0.1`. The skeleton's driver refuses and names the
explicit form (`contrib/release v0.0.0`). wip has release tags, so this
bites only in a clone without its tags. `release-run-watch` ported the
skeleton driver, which has the refusal.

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
  the new C6.2 strict-pair form here (item 16).
- v1.9: C6.5 (T43), service and container images. Read item 20 here.
- v1.10: C4.6 (T45), components added in a later release.

Follow toolsmith's `assets/playbook/reconcile.md`. Record the verdicts in
a `docs/<matter>/decisions.md`. Then add `contractReconciledMinor` with
the minor you read, and update the manifest and digest assertions that
pin the output. Do not set the integer before the review record exists.

**17. `release.yml` triggers on `v[0-9]*` (C6.4).**
Status: open

`.github/workflows/release.yml:12` has `tags: ['v[0-9]*']`. A
hand-pushed `v1.2.3-rc1` then publishes a release. Since item 16 landed,
the binaries of that release also stamp an earlier version. Use
`tags: ['v[0-9]+.[0-9]+.[0-9]+']`, as the skeleton does.

**18. The Nix installer steps keep the diagnostics upload.**
Status: open

No `DeterminateSystems/nix-installer-action` step sets
`diagnostic-endpoint: ""`. There are six such steps:
`.github/workflows/ci.yml:27`, `:37`, `:49`, `:63`,
`.github/workflows/release.yml:29` and
`.github/workflows/sync-integration.yml:84`. The post-job upload can time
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

**28. The race target times out on the runner.**
Status: open; PR #121 fixes it. Mark it landed with that PR's merge commit.

wip's first Unstable run (run 49669085985, 2026-12-15) failed in
`make race`: `internal/store` hit go test's default 10-minute timeout.
Each store test migrated a new store, about 1s under `-race`, and the
253 tests ran one at a time: about 30 minutes on a GitHub runner. No
test found a data race. PR #120 raised the timeouts as a stopgap.

Matter `race-speedup`, PR #121, runs the store tests in parallel and
gives store-backed tests a copy of one migrated template store
(`internal/testenv`, `internal/store/storetest`). On the runner, the two
slowest packages under `make race` now take 251s (`internal/cli`) and
180s (`internal/store`) (run 49831656968). The `Makefile` race target
and the unstable job's `timeout-minutes` are back to the skeleton
values, so a re-render keeps nothing for this item. Toolsmith keeps its
skeleton defaults (backlog `01M9Y2YPN8PSD64JZP4TGJ6Z41`).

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

## Resolved since the 2026-09-10 audit

**1. README.md (C7.5).**
Status: landed 6f7a61b

`6f7a61b` added it.

**2. `make hooks` commit-msg stage (C6.6).**
Status: landed 9a8089d

`9a8089d`. `Makefile:51` installs both hook types.

**3. Unpinned GitHub Actions (C6.5).**
Status: landed 4b44e5a

`4b44e5a`. All 14 `uses:` lines in the three workflows carry a SHA.

**4. No `manifest_digest` (C3.4).**
Status: landed ab573a6

`ab573a6`.

**5. No contract version (C3.6).**
Status: landed ab573a6

`ab573a6`.

**6. Four copies of `install.go`.**
Status: landed 1a0eb9d

`1a0eb9d` moved the bodies to `internal/harness/install.go` and removed
the stale-check wrappers.

**7. Six-state drift vocabulary (C4.5).**
Status: landed 1a0eb9d

`1a0eb9d`.

**8. Untracked `docs/install-target-devin.md`.**
Status: landed ce8225a

The owner deleted it. `ce8225a` records the decision
(`docs/contract-backport/decisions.md` §1.4). The file is absent from the
main checkout today.

**9. `.wip/` ignore posture (C6.8).**
Status: landed bacb469

`bacb469` moved it to `.gitignore:7` with the reason. The owner's clone
still has a redundant `.wip/` line in `.git/info/exclude`.

**10. `OutputSchema` undecided (C3.7).**
Status: landed ab573a6

`ab573a6` kept it as a reserved slot and said so at
`internal/manifest/verbs.go:23`.

**11. Inline skill description (C4.4, T27).**
Status: landed 844dc8f

`844dc8f` moved it to `assets/templates/skills/description.txt`, with the
`validation.skill-description` check in `internal/harness/description.go`.

**12. No duplicate-name panic (C4.2).**
Status: landed c06b126

`c06b126`.

**14. One refusal for two risks (C4.5, C4.6, C4.7).**
Status: landed 1a0eb9d

`1a0eb9d` ported `harness.Status` and the three refusal codes.

The T37 release installer has no number. `8a95dcd` adopted it
(`docs/release-installer/decisions.md`).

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
