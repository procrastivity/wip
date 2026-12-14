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
(CONTRACT.md v1.10). The mechanical half comes from
`go run ./cmd/toolsmith check` in the toolsmith checkout. It audited 14
clauses and reported 2 findings: C3.10 and C6.2. The rest comes from
reading the code, the git history, and the toolsmith playbook's audit
list ("Auditing an existing tool's release kit" in
`assets/playbook/release-and-hygiene.md`).

Every clause that the 2026-09-10 list cited still means the same thing in
v1.10. C4.2, C4.4, C4.6 and C4.7 gained text for component targets (T40,
T45). That text does not apply to wip's tree targets.

Nothing below is urgent. Each item names its clause or T-row, so a
session can pick one up alone. New items start at 15, so the old numbers
1 to 14 keep their meaning in older notes.

---

## In flight

Each of these gaps has a Matter. Do the work in the Matter, not from
this list. The detail below describes `main` at `8516039`. Each Matter's
branch or PR closes its gap.

**Stable kit refresh and the cliff tag anchor (C6.2, T39).** Matter
`stable-kit-refresh`, branch `matter/stable-kit-refresh`.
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

**Unstable track (T41, T47).** Matter `unstable-track`, stacked on
`stable-kit-refresh`. wip has no `contrib/publish-unstable` and no
`.github/workflows/unstable.yml`. The Matter adds the release handoff
(T47) with the track, and the strict `git describe` pair in the
`Makefile` (item 16).

**Release-run watch (T46).** Matter `release-run-watch`, stacked on
`unstable-track`. It ports the skeleton's `contrib/release`, so it also
closes the `contrib/release` half of item 16 and item 19. After the tag
push, `contrib/release` prints the Actions URL and calls
`contrib/promote-stable --wait 1800` at once (`contrib/release:162`). A
failed `release.yml` shows only when the 30-minute asset poll times out.

**Scripted vendorHash re-pin (T44).** Matter `vendor-hash-script`.
`flake.nix:28` pins `vendorHash` by hand, and there is no
`contrib/update-vendor-hash`. PR #115 adds the script, `make deps` and
the `vendor-hash` hook.

---

## Open

**15. The manifest carries no `contractReconciledMinor` (C3.10, T25).**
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

**16. `git describe` uses the loose form (C6.2, T42).**
`Makefile:7` runs `git describe --tags --match 'v[0-9]*' --always --dirty`.
`contrib/release:78` runs the same loose `--match`. An rc tag
(`v1.2.3-rc1`) or a two-part tag (`v1.2`) can reach the stamp. With
`--always`, an untagged build stamps a bare sha. Use
`--match 'v[0-9]*.[0-9]*.[0-9]*' --exclude 'v*[!0-9.]*'` with no
`--always` in each file that runs `git describe`. Then the stamp is `dev`
when there is no tag. The checker accepts both forms, so it reports
nothing here. In flight: `unstable-track` changes the `Makefile`, and
`release-run-watch` changes `contrib/release`.

**17. `release.yml` triggers on `v[0-9]*` (C6.4).**
`.github/workflows/release.yml:12` has `tags: ['v[0-9]*']`. A
hand-pushed `v1.2.3-rc1` then publishes a release. After item 16 lands,
the binaries of that release also stamp an earlier version. Use
`tags: ['v[0-9]+.[0-9]+.[0-9]+']`, as the skeleton does.

**18. The Nix installer steps keep the diagnostics upload.**
No `DeterminateSystems/nix-installer-action` step sets
`diagnostic-endpoint: ""`. There are six such steps:
`.github/workflows/ci.yml:27`, `:37`, `:49`, `:63`,
`.github/workflows/release.yml:29` and
`.github/workflows/sync-integration.yml:84`. The post-job upload can time
out and fail a job whose real work passed. Add the input to each step.

**19. `contrib/release` picks a first tag silently.**
With no release tag, `CURRENT` is empty (`contrib/release:78`), and
`--patch` picks `v0.0.1`. The skeleton's driver refuses and names the
explicit form (`contrib/release v0.0.0`). wip has release tags, so this
bites only in a clone without its tags. Low priority. In flight:
`release-run-watch` ports the skeleton driver, which has the refusal.

**20. `sync-integration.yml` pulls `postgres:17` by tag (C6.5, T43).**
`.github/workflows/sync-integration.yml:22` names the service image with
no `@sha256:` digest. C6.5's service-image rule reads only `ci.yml` and
`release.yml`, so the checker does not see this file. The reason for the
rule applies here too: a tag is a mutable pointer. Pin the digest, or
record why this third workflow stays outside C6.5.

**21. `WIP_RUNTIME_DIR` has no test-seam comment (C2.6).**
`internal/runlock/runlock.go:62` reads `WIP_RUNTIME_DIR`, a `WIP_*_DIR`
env var. C2.6 says such a var is a test seam only, and its comment says
so. The comment on `Root` (`internal/runlock/runlock.go:60`) does not say
so. The reason is only in `evidence/dogfood/surface-3-decisions.md:79`.
Add one comment line at the read.

**22. CI has no caches (advisory).**
`ci.yml` has no Nix-store cache (`nix-community/cache-nix-action`) and no
Go cache (`actions/cache`). The playbook adds both, SHA-pinned, and saves
them only from pushes to `main`. `release.yml` takes no cache on purpose.
If you add the Nix-store cache, add the five store-optimisation changes
from the playbook in the same change. Without them a restore can break
Nix later.

---

## Resolved since the 2026-09-10 audit

- **1. README.md (C7.5).** `6f7a61b` added it.
- **2. `make hooks` commit-msg stage (C6.6).** `9a8089d`. `Makefile:51`
  installs both hook types.
- **3. Unpinned GitHub Actions (C6.5).** `4b44e5a`. All 14 `uses:` lines
  in the three workflows carry a SHA.
- **4. No `manifest_digest` (C3.4).** `ab573a6`.
- **5. No contract version (C3.6).** `ab573a6`.
- **6. Four copies of `install.go`.** `1a0eb9d` moved the bodies to
  `internal/harness/install.go` and removed the stale-check wrappers.
- **7. Six-state drift vocabulary (C4.5).** `1a0eb9d`.
- **8. Untracked `docs/install-target-devin.md`.** The owner deleted it.
  `ce8225a` records the decision (`docs/contract-backport/decisions.md`
  §1.4). The file is absent from the main checkout today.
- **9. `.wip/` ignore posture (C6.8).** `bacb469` moved it to
  `.gitignore:7` with the reason. The owner's clone still has a
  redundant `.wip/` line in `.git/info/exclude`.
- **10. `OutputSchema` undecided (C3.7).** `ab573a6` kept it as a
  reserved slot and said so at `internal/manifest/verbs.go:23`.
- **11. Inline skill description (C4.4, T27).** `844dc8f` moved it to
  `assets/templates/skills/description.txt`, with the
  `validation.skill-description` check in `internal/harness/description.go`.
- **12. No duplicate-name panic (C4.2).** `c06b126`.
- **14. One refusal for two risks (C4.5, C4.6, C4.7).** `1a0eb9d` ported
  `harness.Status` and the three refusal codes.
- **T37 release installer.** `8a95dcd` adopted it
  (`docs/release-installer/decisions.md`).

---

## Not a defect

Recorded so nobody "fixes" them:

- **Nix stamps the commit, make stamps the tag (C1.7).** `flake.nix:14`
  documents it. A VERSION file would be a second copy of a fact.
- **CHANGELOG.md is absent from the index (C6.3).** Correct.
- **`WIP_*_SKILLS_DIR` env vars (C2.6).** They are test seams, and the
  comment on each `SkillsDirEnv` constant says so.
- **`doctor.findings-present` (C2.5, T26).** This was item 13. Contract
  v1.2 sanctions the form (`internal/verbs/doctor/doctor.go:195`). Do not
  rename it into `validation.*`.
- **No component-target receipt code (T40, T45).** wip has only tree
  targets, so the playbook's pre-T45 receipt item does not apply.
