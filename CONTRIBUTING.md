# Contributing

Building the provider, pointing Terraform at a local build with
`dev_overrides`, regenerating docs, and running the unit and acceptance
suites are all covered in the [README](README.md). This file covers the
conventions that are not visible from the code: changelog entries and how a
release is cut.

## Changelog

Every user-visible change carries its own entry under `## [Unreleased]` in
[CHANGELOG.md](CHANGELOG.md), added in the same pull request that makes the
change — a new resource, data source, action, or attribute, a bug fix, a
behavior change, or a new nerdctl version floor. Internal refactors,
test-only changes, and CI plumbing do not need one.

Entries follow [Keep a Changelog](https://keepachangelog.com/en/1.1.0/):
group them under `### Added`, `### Changed`, `### Deprecated`,
`### Removed`, `### Fixed`, or `### Security`. Write them for someone
deciding whether to upgrade rather than for someone reading the diff — name
the resource or attribute, say what it does, and note any nerdctl version it
requires.

Writing entries as the work lands is what keeps the release itself
mechanical: by the time you cut a release the section is already written,
and promoting it is a heading rename.

## Versioning

Semantic versioning, still pre-1.0: breaking changes bump the minor version
(`0.7.0` → `0.8.0`), backward-compatible changes bump the patch. The
Terraform Registry takes the provider version from the tag, so tags are
`vX.Y.Z` — the leading `v` matters, and the Release workflow only triggers
on `v*`.

## Cutting a release

Releases are tagged on `main`, never on a release branch. The Release
workflow ([.github/workflows/release.yml](.github/workflows/release.yml))
runs no tests of its own — it builds and signs whatever commit the tag
points at. `main` is the only branch that has been through both the Tests
and Acceptance workflows, so tagging a commit that is not on `main` ships a
build that CI never verified.

### 1. Check that `main` is green

Both Tests and Acceptance must be passing on the commit you intend to tag.
Acceptance runs the real `TF_ACC` suite against containerd in four cells
(rootless and rootful, each against the pinned nerdctl floor and the latest
release), and it only runs on `main` pushes and pull requests. A red
`latest` cell alongside a green pinned cell means nerdctl changed upstream
rather than that this provider regressed — that is a judgment call to make
deliberately, not a cell to wave through.

### 2. Open a changelog PR

Rename `## [Unreleased]` to the version being cut, add a fresh empty
`## [Unreleased]` above it, and update the link references at the bottom of
the file:

```diff
 ## [Unreleased]
 
+## [0.8.0] - 2026-08-04
+
 ### Added
 
 - Plural data sources `nerdctl_containers`, `nerdctl_images`, ...
```

```diff
-[Unreleased]: https://github.com/kmaris/terraform-provider-nerdctl/compare/v0.7.0...HEAD
+[Unreleased]: https://github.com/kmaris/terraform-provider-nerdctl/compare/v0.8.0...HEAD
+[0.8.0]: https://github.com/kmaris/terraform-provider-nerdctl/compare/v0.7.0...v0.8.0
 [0.7.0]: https://github.com/kmaris/terraform-provider-nerdctl/compare/v0.5.0...v0.7.0
```

The PR touches no Go code, so its own CI run is a formality — but merging it
is what puts the release commit on `main`, which is the whole point. Merge
it last, after everything else intended for the release has landed.

### 3. Tag the merged commit

```sh
git checkout main && git pull
git tag -a v0.8.0 -m 'v0.8.0'
git push origin v0.8.0
```

Signing the tag is optional: the Registry verifies the GPG-signed
`SHA256SUMS` that goreleaser produces, not the tag itself.

### 4. Watch the Release workflow

goreleaser builds the multi-platform zips, signs `SHA256SUMS` with the
release GPG key, and attaches the registry manifest to a new GitHub release.
Once the repository is published on the Terraform Registry, tagged releases
are ingested automatically from there.

### 5. Paste the release notes

goreleaser runs with `changelog: disable: true` in
[.goreleaser.yml](.goreleaser.yml) — the CHANGELOG is the source of truth,
so the generated GitHub release body is empty. Edit the release and paste in
the section you promoted in step 2.

### If the release fails

If goreleaser failed before publishing the GitHub release, delete the tag
locally and on the remote (`git tag -d v0.8.0`,
`git push --delete origin v0.8.0`), fix the problem on `main`, and re-tag.

Once a release has been published and ingested by the Registry, that version
number is spent — fix forward with a patch release instead. `v0.4.2` was
exactly this: a release whose only change was making the previous release's
signing work.

## Release prerequisites

The Release workflow needs, on the repository:

- `GPG_PRIVATE_KEY` (secret) — ASCII-armored private signing key.
- `PASSPHRASE` (secret) — its passphrase.
- `GPG_FINGERPRINT` (variable, not a secret) — the fingerprint goreleaser
  signs with. It is passed explicitly because the key ring can hold more
  than one key.

Publishing on the Terraform Registry additionally requires the public half
of that key to be registered with the Registry account.
