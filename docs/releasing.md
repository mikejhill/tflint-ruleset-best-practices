# Releasing

Releases are automated with [Release Please](https://github.com/googleapis/release-please). Nobody tags by hand.

1. Every push to `main` runs [`release.yml`](../.github/workflows/release.yml). Release Please opens or updates one release PR, `chore: release X.Y.Z`, with the next version and `CHANGELOG.md` entries from the Conventional Commit titles merged since the last release.
2. The release PR gets the same required checks as any PR. Merging it is the release decision.
3. The merge creates the `vX.Y.Z` tag and a draft GitHub release. The same run builds every platform archive from the tag (`make dist`), installs the linux/amd64 archive into a real TFLint and checks the reported version, waits for `main`'s CI run on that commit and stops unless it passed, attests every file, attaches the files to the draft, and publishes it.

The release identity is the owner's GitHub App, configured as the repository variable `RELEASE_APP_CLIENT_ID` and the secret `RELEASE_APP_PRIVATE_KEY` in the `main` environment. The run fails fast if either is missing. A tag ruleset lets only the App create `v*` tags.

## Versioning

- Pre-1.0: `feat` bumps the minor version, `fix` the patch; breaking changes bump the minor.
- A rule that reports more than before is breaking for users who fail CI on findings, so mark it with `!`.
- Force a version with a `Release-As: X.Y.Z` footer on a commit.

## Recovery

If a release run fails after the tag exists, rerun the build from the tag. It never creates a tag or release, and it refuses to replace an attached file with a different one:

```sh
gh workflow run release.yml --ref vX.Y.Z
```

If the release stopped because CI failed for a temporary reason, rerun CI's failed jobs, then the release's. If the commit has no CI run, start one with `gh workflow run ci.yml --ref vX.Y.Z`. Once it passes, start the release from the tag with the command above. The original run on `main` does not accept a CI run on the tag.

The repository requires every action to be pinned to a full commit SHA, and a
tag run uses the workflow file as it was at that tag. Tags whose `release.yml`
still uses tag refs (`v0.1.0`) therefore cannot be rebuilt this way; ship a new
patch release instead.
