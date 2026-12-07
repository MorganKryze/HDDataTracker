# Releasing a version

A version of HDDataTracker is a `vX.Y.Z` tag on `main`. The tag starts the [release](../.github/workflows/release.yml) workflow, which publishes the GitHub Release: notes taken from the [CHANGELOG](../CHANGELOG.md), one binary per platform, their `SHA256SUMS` and a provenance attestation.

## Two numbers

- **HDDataTracker** follows SemVer. The binary carries its version, stamped at build with `-ldflags "-X main.version=X.Y.Z"` (without the `v`). A binary installed with `go install` prints its module's version; a local build, the version Go infers from the commit.
- **The connector contract** has its own version, `MAJOR.MINOR`, in `contract.Version` and at the top of [docs/contract.md](contract.md). A connector declares the version it speaks in the `contract` field of its answer to `describe`: the Go template takes `contract.Version`, the Python template the `CONTRACT` constant. The core accepts any minor of its major version and refuses another major version, naming both.

`hddatatracker version` prints both: `hddatatracker 0.1.0 (contract 1.0)`.

The two numbers move together in one direction only:

| Contract change | HDDataTracker version |
| --- | --- |
| none | depends on the other changes |
| minor (`1.0` to `1.1`): optional fields added | at least a minor |
| major (`1.x` to `2.0`): incompatible | a major (a minor while HDDataTracker is 0.x) |

Each CHANGELOG section starts with the contract the version speaks, for example `Connector contract: 1.0.` A contract change is also dated in the history of [docs/contract.md](contract.md#history).

## Pick the number

- **Patch** (`0.1.1`): fixes only, nothing new in the command line or the contract.
- **Minor** (`0.2.0`): a command, an option, an optional contract field. While the major version is 0, a minor may also break the command line's usage; the CHANGELOG then says so at the top of the section.
- **Major** (`1.0.0`, then `2.0.0`): an incompatible change from 1.0 on.
- **Pre-release** (`0.2.0-rc.1`): the GitHub Release is marked as a pre-release and takes the notes of the `0.2.0` section.

## Steps

Example for 0.1.0.

1. Prepare the CHANGELOG in a pull request to `main`. The content of `## [Unreleased]` becomes the version's section, dated on the release day, and an empty `## [Unreleased]` section stays above it. Update the links at the foot of the file:

   ```markdown
   ## [Unreleased]

   ## [0.1.0] - 2026-12-10

   Connector contract: 1.0.

   ### Added

   - ...

   [Unreleased]: https://github.com/MorganKryze/HDDataTracker/compare/v0.1.0...HEAD
   [0.1.0]: https://github.com/MorganKryze/HDDataTracker/releases/tag/v0.1.0
   ```

   Links to the documentation stay absolute (`https://github.com/MorganKryze/HDDataTracker/blob/main/...`): a GitHub Release does not resolve a relative link.

   For later versions, the version's link compares with the previous tag: `[0.2.0]: https://github.com/MorganKryze/HDDataTracker/compare/v0.1.0...v0.2.0`.

2. Once the pull request is merged, move to an up to date `main` and check the version:

   ```sh
   git switch main && git pull --ff-only
   make release-check VERSION=0.1.0
   ```

   `release-check` refuses a branch other than `main`, a modified working tree, a tag that already exists, a version without a section in the CHANGELOG. It then runs the CI gate (`lint`, `test`, `vuln`, `check-templates`), builds `dist/` and checks that the binary for the machine prints `hddatatracker 0.1.0`.

3. Create the annotated tag and push it:

   ```sh
   git tag -a v0.1.0 -m "v0.1.0"
   git push origin v0.1.0
   ```

4. Follow the workflow, then check what was published:

   ```sh
   gh run watch "$(gh run list --workflow release --limit 1 --json databaseId --jq '.[0].databaseId')"
   gh release view v0.1.0
   gh release download v0.1.0 --dir /tmp/hddatatracker-v0.1.0
   cd /tmp/hddatatracker-v0.1.0 && shasum -a 256 -c SHA256SUMS
   gh attestation verify hddatatracker-linux-amd64 --repo MorganKryze/HDDataTracker
   ```

## If the workflow fails

- **Before publishing** (`build` job): nothing is published. Delete the tag, fix on `main` through a pull request, then start again at step 2:

  ```sh
  git push --delete origin v0.1.0 && git tag -d v0.1.0
  ```

- **While publishing** (`publish` job): `gh release create` may leave a draft. Delete it (`gh release delete v0.1.0`) then rerun the job from the Actions tab; the tag does not move.
- **Once the release is published**: never move or reuse the tag. Fix on `main` and publish a patch, `0.1.1`.

## What a tag publishes

| File | Content |
| --- | --- |
| `hddatatracker-darwin-amd64`, `hddatatracker-darwin-arm64` | macOS, Intel and Apple Silicon |
| `hddatatracker-linux-amd64`, `hddatatracker-linux-arm64` | Linux, static binary |
| `SHA256SUMS` | SHA-256 sum of each binary |

Each file, `SHA256SUMS` included, carries a provenance attestation that ties it to the workflow and the commit that produced it. Windows is not published: the connector runner relies on Unix process groups.

`make dist VERSION=X.Y.Z` reproduces the same binaries locally, in `dist/`.
