# Releasing

The version lives in the `VERSION` file (SemVer without a leading `v`, e.g. `0.2.0` or `0.2.0-rc.1`), and
`web/package.json` carries the same one. Packages and the app's diagnostics read it from `VERSION`.

1. Make sure `master` is green.
2. Run `make release patch` (or `minor`, `major`; `make release BUMP=0.2.0-rc.1` names an exact version). It fetches
   `origin/master`, counts the next version from its `VERSION`, and commits `release: v0.2.0` with the version stamped
   into `VERSION` and `web/package.json` on a new `release/v0.2.0` branch from `origin/master` (so the release carries
   nothing else). Push the branch, open a pull request with the printed title, and squash-merge it. The `release` type
   keeps it out of the release notes. Bumped from a pre-release, the version is that release when the bumped part is
   zero below it: `0.2.0-rc.1` with `patch` or `minor` releases `0.2.0`. Running it again on the release branch counts
   from `master` again, so `make release minor` after `make release patch` changes the bump; retitle the pull request to
   match.
3. Merging it tags the release: `.github/workflows/tag-release.yml` sees the squash-merged `release: v0.2.0 (#N)` commit
   on `master` and pushes the `v0.2.0` tag as the BorrowedMirror Bot GitHub App (a tag pushed with `GITHUB_TOKEN` would
   not start the release). Don't tag by hand: `release.yml` refuses a tag unless it points at that merged commit, on
   `master`, with `VERSION` holding the same version (`.github/scripts/release-commit.sh` checks both). If the tag push
   failed, run **Tag release** again from the Actions tab.
4. The tag runs `.github/workflows/release.yml`, which checks the tag and calls `.github/workflows/release-slsa.yml`.
   That builds the frontend once, then the Windows NSIS installer (cross-compiled on Linux), the Linux AppImages and
   tar.gz archives of the Linux binary for x86_64 and aarch64 (the aarch64 ones on an arm64 runner) and the macOS
   universal DMG with
   `DIVVY_RELEASE_VERSION=<version> go run ./cmd/release package <os>`, signs the update
   artifacts into `update.json` (see [Updates](#updates)), and, as the BorrowedMirror Bot, creates a **draft** release
   named after the tag (`v0.2.0`) with the packages, `update.json`, a CycloneDX SBOM, `THIRD-PARTY-NOTICES.html` and
   `SHA256SUMS.txt`. Its last job attests every asset (see [Provenance](#provenance)) and attaches `divvy.intoto.jsonl`.
   GitHub writes the draft's notes from the pull requests merged since the previous release, grouped by label (see
   [Release notes](#release-notes)).
5. Check the draft (install one package per OS if possible) and publish it. Publishing makes `update.json` visible to
   installed copies. Publishing a stable release also updates the AUR packages (see [AUR](#aur)).

The first release, `v0.1.0`, is the repository's initial commit, `release: v0.1.0`, pushed to `master` and tagged by
hand; a release commit's ` (#N)` is optional, since only a commit on `master` is released.

Pre-releases use a SemVer pre-release suffix (`0.2.0-rc.1`); the workflow marks them as pre-releases automatically. To
discard a run, delete the draft and the tag; a version is tagged once, so release the fix as the next version.

To try the packaging locally, run `make package:<os>` (see [CONTRIBUTING.md](../../CONTRIBUTING.md#everyday-commands));
it writes to `target/go/`.

Nothing is code-signed yet: no Windows Authenticode signature, and the macOS app is signed ad hoc only (no Developer ID,
no notarisation). Users see the usual SmartScreen and Gatekeeper warnings on first launch.

## Provenance

Every release asset carries SLSA Build Level 3 provenance from GitHub's artifact attestations, signed with Sigstore by
the reusable `release-slsa.yml` workflow rather than by the workflow that called it. Check a download with:

```sh
gh attestation verify divvy-0.2.0-linux-x86_64.AppImage --repo BorrowedMirror/divvy \
  --signer-workflow BorrowedMirror/divvy/.github/workflows/release-slsa.yml
```

The same bundle is attached to each release as `divvy.intoto.jsonl`, for verifiers that work offline. Attestations need
the repository to be public (private repositories need GitHub Enterprise Cloud), so the **Attest** job fails while it is
private. Provenance says where and how a file was built; it is not code signing, so it does not quiet SmartScreen or
Gatekeeper.

## Updates

Installed copies update themselves with Wails' updater (`internal/shell/updater.go`). Every release build links in the
updater's public key, and an install accepts only artifacts whose SHA-256 digest is signed with the matching private key
(raw ed25519). The update artifacts are the bare Windows exe, the x86_64 and aarch64 AppImages and the zipped `.app`;
`go run ./cmd/release update-manifest` signs them into `update.json`, whose download URLs point at the release's tag.

Builds without a key (development builds, forks, local packages without `DIVVY_UPDATER_PUBKEY`) never check for updates.
Release builds read `https://github.com/BorrowedMirror/divvy/releases/latest/download/update.json`. GitHub's `latest`
skips drafts and pre-releases, so installs only see a release once it is published, and release-candidate builds update
to the next stable release. The first check runs 30 s after start and then every 24 h while **Settings > General > Check
for updates automatically** (`ui.check_updates`) is on. A found update is downloaded only when the user clicks **Install
and restart**, and its signature is checked against the built-in key first. On Linux only the AppImage installs updates
(the AppImage runtime sets `APPIMAGE`); a copy run any other way belongs to a package manager, such as the AUR's
`divvy-bin`, so the banner announces the update and points at the package manager instead.

### Keys

Generate the key pair once:

```sh
make updater:keygen
```

It prints two lines, `DIVVY_UPDATER_PUBKEY=...` and `DIVVY_UPDATER_PRIVATE_KEY=...`. Store the public key as a
repository variable and the private key as a secret of the `Release` environment; the release fails without them.
Installed builds trust only the key they were built with, so keep the private key safe: losing or rotating it means
users must reinstall by hand to get later updates.

## AUR

Three Arch User Repository packages live in `build/aur/`:

- `divvy` builds the release tag against the system's GTK3 and WebKitGTK. It links in no updater key, so it never checks
  for updates.
- `divvy-bin` installs the release's prebuilt Linux binary (the x86_64 or aarch64 tar.gz) against the same system
  libraries. Run outside an AppImage, the binary announces updates but leaves installing them to pacman (see
  [Updates](#updates)).
- `divvy-git` builds `master` the same way as `divvy`.

The two that build from source also build Divvy's Vulkan layer with `layer/build.sh` before the binary that embeds it, so
they download the pinned Vulkan headers while building.

`.github/workflows/aur.yml` publishes all three when a stable release is published (pre-releases are skipped). It copies
`build/aur/<package>` with its symlinks resolved and sets `pkgver`: the release's version for `divvy` and `divvy-bin`,
with the SHA-256 of their source (the tag's source archive for `divvy`, the x86_64 and aarch64 archives' lines in the
release's `SHA256SUMS.txt` for `divvy-bin`), and for `divvy-git` what its `pkgver()` gives at the tag
(`0.2.0.r0.g<commit>`), so its changes reach the AUR once per release rather than with every commit. It then generates
`.SRCINFO` with `makepkg` in an Arch Linux container and pushes to the AUR in a commit signed with a signing-only subkey
of the maintainer's GPG key. A change for a version the AUR already has bumps `pkgrel`; no change pushes nothing.
Changes under `build/aur/` reach the AUR with the next release, or sooner by running the workflow on the latest
release's tag:

```sh
gh workflow run aur.yml --ref v0.2.0
```

`divvy` and `divvy-git` share `build/aur/divvy.desktop` through a symlink in each directory; after changing it, update
its checksum in both `PKGBUILD`s (`makepkg -g`). To try a package, run `makepkg -si` in a copy of its directory made
with `cp -L`.

## Release notes

There is no changelog file. Each release's notes are GitHub's generated release notes: the pull requests merged since
the previous release, grouped into the categories in `.github/release.yml` by their labels.
`.github/workflows/pr-labels.yml` sets those labels from the pull request's Conventional Commits title whenever it is
opened or edited:

- `type/<type>` from the type (`feat` -> Features, `fix` -> Bug fixes, `revert` -> Reverts, and so on);
- `area/<scope>` from the scope; `area/deps` (Renovate's `build(deps)`) goes under Dependencies;
- `type/breaking-change` for `type!:` or a `BREAKING CHANGE:` footer in the body or a commit.

The same workflow puts each pull request in the milestone of the release it will ship in (created on first use): the
next major for a breaking change, the next minor for `feat`, and the next patch for anything else, counted from the
latest published release (drafts and pre-releases don't count, so nothing gets a milestone until the first stable
release). A `release: vX.Y.Z` pull request goes in `vX.Y.Z`. A milestone set by hand is left alone; one the workflow set
is recomputed when the title changes.

`type/release` pull requests are left out, and anything unlabelled lands under Other changes. Pull requests are
squash-merged, so the title is the commit message; fix a wrong title before merging, or relabel the pull request by hand
before publishing the draft. Commits pushed straight to `master` without a pull request do not appear in the notes.

Revert through a pull request titled `revert: <the reverted title>`, not GitHub's `Revert "..."` title, which commitlint
rejects; name the reverted commit in the body.

The **Draft release** job runs GitHub's generated notes through `go run ./cmd/release notes`. It rewrites each entry as
`**scope:** subject (#PR) (commit), closes #issue by @author`, where the issues are those GitHub links to the pull
request: a closing keyword such as `Fixes #123` in its description, or the Development sidebar. It keeps the categories
players read for in view (Breaking changes, Features, Bug fixes, Performance, Translations and Reverts, the
`highlightCategories` in `cmd/release/notes.go`) and folds the rest (documentation, refactoring, tests, build and CI,
dependencies, other changes) into a collapsed **Everything else** section beneath them. New Contributors and the Full
Changelog link stay as GitHub writes them. It then appends `.github/release-notes-footer.md`, with the version, tag and
repository filled in: which asset to download for each system, what to expect from SmartScreen and Gatekeeper, and how
to verify a download's provenance. Edit that file to change what every release says. To preview the notes for the next
release:

```sh
gh api repos/BorrowedMirror/divvy/releases/generate-notes -f tag_name=v0.2.0 -f target_commitish=master \
  --jq .body > /tmp/generated.md
sed -nE 's|^\* .* in https://.*/pull/([0-9]+)$|\1|p' /tmp/generated.md | sort -un |
  xargs -I{} gh pr view {} --repo BorrowedMirror/divvy --json number,mergeCommit,closingIssuesReferences |
  jq -s . > /tmp/pulls.json
go run ./cmd/release notes -version 0.2.0 -tag v0.2.0 -repository BorrowedMirror/divvy \
  -pulls /tmp/pulls.json < /tmp/generated.md
```

## Secrets and variables

| Name | Kind | Where | Purpose |
| --- | --- | --- | --- |
| `DIVVY_UPDATER_PUBKEY` | variable | repository | updater public key, linked into every package |
| `DIVVY_UPDATER_PRIVATE_KEY` | secret | `Release` environment | signs the update artifacts into `update.json` |
| `AUR_SSH_PRIVATE_KEY` | secret | `AUR` environment | an SSH key on the AUR maintainer's account, which pushes the AUR packages |
| `AUR_GPG_PRIVATE_KEY`, `AUR_GPG_PASSPHRASE` | secrets | `AUR` environment | a signing-only subkey of the maintainer's GPG key and its passphrase, which sign the AUR commits |
| `APP_CLIENT_ID` | variable | `Automation` and `Release` environments | the BorrowedMirror Bot GitHub App, which opens the data-refresh, fixtures and Crowdin pull requests, pushes release tags and creates the draft releases |
| `APP_PRIVATE_KEY` | secret | `Automation` and `Release` environments | that app's private key |
| `CROWDIN_PROJECT_ID`, `CROWDIN_PERSONAL_TOKEN` | secrets | `Automation` environment | translation sync in `crowdin.yml` |

Coverage uploads to Codecov use OIDC, so there is no Codecov token.

The `Release` environment deploys only from `v*` tags and should require a reviewer; only the `Draft release` job of
`release-slsa.yml` uses it, so a release asks for one approval, for the job that signs. The `AUR` environment, which
only `aur.yml` uses, deploys only from `v*` tags too. The `Automation` environment deploys only from `master`. These
rules are enforced once the repository is public (private repositories on GitHub Free cannot enforce them).
