# Dev builds

Status: **built in 1.0.9**. A tester installs a test build of any branch on a node by typing its commit hash. Nodes never pull dev builds by themselves.

## Versions

An untagged build gets `NEXT~dev.N.g<sha>`, N commits after the last release tag `vX.Y.Z` (`0.0.1~dev.N.g<sha>` without any tag). NEXT is the higher of `X.Y.(Z+1)` and the top `## [A.B.C]` heading of CHANGELOG.md, so a branch aiming at a minor release (1.1.0 after v1.0.9) builds `1.1.0~dev.N.g<sha>`. The tilde sorts it below that release, so that release installs over it without a downgrade, and above any smaller release made on main in the meantime. Tag builds keep the tag version. A dev build needs at least one commit after the tag: a build of the tagged commit itself is the release version, which the dev publish refuses.

## Hosting

- The debs are assets of one rolling GitHub pre-release with the tag `dev-builds`. The 10 newest builds are kept; the assets of older ones are deleted. Debs are never stored in git.
- `dev/index.json` on the `gh-pages` branch (served at the `[updates]` url) lists the builds, newest first: commit, branch, subject, notes, date, version, and per architecture (arm64, amd64, armhf) the asset URL, size and sha256. Publishing a commit again replaces its entry.
- `dev/index.json.sig` is a binary detached GPG signature of the index, made with the apt signing key. Nodes verify it with `gpgv` and the installed archive keyring.

## Publishing

The owner runs the "Publish dev build" workflow (`.github/workflows/dev-build.yml`) on a branch, with an optional note. It takes the three debs from the passing CI run of that commit (waiting for a running one; a failed one stops the workflow), or builds and tests them itself when no CI run has them (a push to a `try/` branch without a pull request builds none, and debs expire after 7 days). Then `packaging/publish-dev.sh` uploads them, updates and signs the index, and the workflow pushes `gh-pages`. The job summary names the short commit hash to give to testers.

## Node

Settings > Updates has an "Install a dev build" field. The tester types 7 to 40 hex characters of the commit.

- `GET /api/updates/dev?commit=<hex>` looks the hash up in the index (display only): found, not found, or ambiguous.
- `POST /api/updates/dev` with the commit, after the tester confirms, runs the privileged helper operation `update-dev`. The helper itself downloads the index and signature, verifies the signature, picks the deb for the node's architecture, refuses a version that is not newer than the installed one, checks size, sha256, package name and version, and installs it with `apt-get install` of the local file in the same transient upgrade unit as a normal update.
