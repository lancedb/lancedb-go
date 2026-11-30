# Releasing lancedb-go

One release PR contains the final SDK source, dependency pins and sums, and a
versioned entry at the top of [CHANGELOG.md](CHANGELOG.md). The entry becomes
the GitHub Release notes. Include migration instructions for user-visible
compatibility changes and use absolute links for anything that must resolve
from the GitHub Release page.

The root module `github.com/lancedb/lancedb-go` uses signed `vX.Y.Z` or
`vX.Y.Z-preview.N` tags. The five per-target companion modules at
`go.lancedb.io/lancedb-go/artifacts/<target>` have their own immutable version
matching the `lancedb-c` release they package. Both modules support Go 1.21.

## Prepare and review the release PR

For a native update, start from the official `lancedb-c` Release. Add
`scripts/go-module-origin/<companion-version>.identity.json` with the signed
tag coordinates and the archive, library, header and license checksums. Set
`pkg/internal/native/manifest.go` and the root `go.mod` to the selected release
and update the public C header if the ABI changed. Use the same companion
version for all five targets. For a Go-only release, keep the current published
companions.

Stage the release inputs with Git and run the preparation command with Go
1.21.13, Bash, Python 3, `jq` and `zstd` available. Use a fresh work directory.

```sh
bash scripts/go-module-origin/stage-release.sh prepare vX.Y.Z origin/main "$work_dir"
```

Preparation verifies the official archives for a native update, records the
candidate hashes in the identity and tidies both module graphs through the
local proxy. Add the updated identity and `go.mod` and `go.sum` files to the
same PR. The examples use a local `replace` to exercise the SDK checkout
through its public imports. Native payload files stay in the work directory.
[Origin identity and verification](scripts/go-module-origin/README.md)

CI recognizes the new changelog version. For a native update it stages the
companion modules from the committed identity, verifies the recorded bytes
and checks that both module graphs reproduce the committed sums. The normal
five-platform Go 1.21 no-cgo jobs and the authenticated storage job use the
staged proxy. It serves the new companions locally and continues to verify
public dependencies with `sum.golang.org`. A Go-only release uses the public
companions. Bundled loading, the optional explicit path and the examples run
through the ordinary test jobs.

After independent review and successful CI, squash-merge the release PR using
the reviewed head. Main reuses successful PR CI when the landed tree and the
use of staged or public companions match. CI runs against the landed inputs
when either changes.

## Publish the reviewed release

The maintenance loop owns preview releases. Stable releases require Xuanwo's
authorization. For a native update, confirm the existing approval of the five
indefinite R2 version-prefix locks covers the companion objects. Use the
reviewed, signed release commit at the tip of `main` on the signing host:

```sh
scripts/release.sh vX.Y.Z
```

The command selects a successful CI run for the exact reviewed tree, publishes
the native stage through the `go-module-origin` environment when the companion
version changed, and waits for the lock probe and public companion checks.
It then signs and pushes the root tag, publishes the changelog entry through
GitHub Releases, and resolves the exact root version through the public Go
proxy with sumdb enabled. The resolved origin commit must match the signed tag.
[Publication and version locks](scripts/go-module-origin/README.md#publisher)

CI retains the candidate for 90 days. If it expires before publication,
dispatch the existing `CI` workflow on the reviewed `main` commit with the
same `release` version. CI verifies the committed identity and sums before
restaging it. Re-run `scripts/release.sh` with the same version after a failure.
The command reuses a successful origin operation and resumes from that
reviewed commit as long as it remains in main, even if main has advanced.
An interrupted origin write retries the same bytes with create-only requests
and compares any objects already present.

Published tags and companion versions are append-only. Release a new version
for a correction.
