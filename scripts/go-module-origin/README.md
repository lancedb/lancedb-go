# Static Go module origin

This directory generates and publishes the per-target lancedb-go companion
modules from exact public `lancedb-c` release archives. The root module stays
`github.com/lancedb/lancedb-go`; companion modules are ordinary Go modules
served from a static origin, not Git tags and not committed payloads.

## Public layout

```text
lancedb-go/artifacts/<target>                                  # go-import HTML
modules/go.lancedb.io/lancedb-go/artifacts/<target>/@v/list
modules/go.lancedb.io/lancedb-go/artifacts/<target>/@v/<version>.info
modules/go.lancedb.io/lancedb-go/artifacts/<target>/@v/<version>.mod
modules/go.lancedb.io/lancedb-go/artifacts/<target>/@v/<version>.zip
```

The discovery object contains the three-field go-import metadata
`<module> mod https://go.lancedb.io/modules`. The query string is ignored by
the static object; no Worker is required. Targets are `linux-amd64`,
`linux-arm64`, `darwin-arm64`, `windows-amd64` and `windows-arm64`.

## Companion module contract

Each module is data-only. It contains exactly `go.mod`, `artifact.go`,
`LICENSE` and `<library>.zst`:

- Package name `artifact`; import path
  `go.lancedb.io/lancedb-go/artifacts/<target>`.
- `artifact.Payload []byte` is the zstd-compressed native library for the
  target. Importing the module embeds data; it does not link, load or execute
  native code.
- Metadata constants: `Target`, `LibraryName`, `CompressedSize`,
  `CompressedSHA256`, `UncompressedSize`, `UncompressedSHA256`, `UpstreamRepo`,
  `UpstreamCommit`, `HeaderSHA256`.
- `go 1.21.0`, matching the root module; no requirements.
- The consumer selects the module with per-target build-constrained files
  (`//go:build linux && amd64` and so on). The companion module itself carries
  no build tags, so the selection lives in the loader, not in the module.

Native payloads and companion tags never enter Git. The module version is
immutable: a native byte change, including a new `lancedb-c` release, requires a
new artifact version; published bytes are never replaced.

## Versioning

One artifact version is shared by all five modules and identifies the exact
`lancedb-c` release the payloads were packaged from: artifact version
`v0.1.0-preview.5` packages `lancedb-c v0.1.0-preview.5`. A Go-only root release
reuses the existing immutable artifact versions; a new `lancedb-c` release
produces a new artifact version with the same number.

## Identity file

`<version>.identity.json` pins the release and records the reviewed candidate
bytes:

- `version`, `time`, `module_prefix`, `base_url`, `go_version`;
- `source_repo`, `source_release`, `source_commit`, `source_tag_object`,
  `source_tag_type`, `download_base_url`;
- `header_sha256`, `license_sha256`;
- `manifest_sha256` and, per target, the archive name/checksum, the exact
  library path/checksum, the candidate `artifact.go`/`go.mod`/`LICENSE`/payload
  checksums, and the module zip and go.mod h1 values.

`fetch-release.py` refuses an archive whose published `.sha256` or internal
`SHA256SUMS` disagrees with the identity; it also requires the tag to peel to
`source_commit`, the archive manifest to name the same commit/target/version,
and the header and license hashes to match. Nothing is published from an
unrecorded candidate.

## Local generation

```sh
export PATH="$HOME/.local/go1.21.13/bin:$PATH"   # Go 1.21 for the module floor
IDENTITY=scripts/go-module-origin/v0.1.0-preview.5.identity.json \
WORK_DIR=/tmp/lancedb-go-origin \
  scripts/go-module-origin/generate-candidates.sh
```

The command downloads only the five exact archives (bounded, retried), verifies
them, builds the candidate modules, assembles the origin tree and records the
candidate identity. `WORK_DIR`, `CANDIDATES_DIR`, `DOWNLOADS_DIR`, `ORIGIN_DIR`
and `IDENTITY_OUT` control the output locations; nothing is written inside the
checkout. The output is staging data; do not commit payloads or ZIPs.

Verify locally:

```sh
ORIGIN_DIR=/tmp/lancedb-go-origin/origin \
IDENTITY=/tmp/lancedb-go-origin/candidate-identity.json \
  scripts/test-go-module-origin.sh
```

The check runs the real Go module protocol over a file proxy and a local HTTP
discovery server, compares the decompressed payloads with the recorded library
hashes and requires `go 1.21.0` in every generated `go.mod`.

## Release CI

The regular CI workflow stages new companions when the PR adds a release
version to the changelog. It verifies the committed candidate hashes, origin
manifest and Go sums. The ordinary build and test jobs consume those bytes
through a local file proxy. The checksum-database exclusion covers only the
five staged module paths. Both module graphs must match the committed sums.
The stage is retained by Git tree for promotion after squash merge.

## Publisher

```sh
scripts/publish-go-module-origin.sh \
  --manifest "$ORIGIN_DIR/manifest.json" \
  --bucket "$R2_BUCKET" \
  --endpoint "$R2_S3_ENDPOINT" \
  --version "$VERSION"
```

The publisher validates every manifest key, path, size and SHA-256 before any
network request. Immutable `.info`, `.mod`, `.zip` and discovery objects use
create-only `If-None-Match: *`. A retry verifies any existing bytes, and a
mismatch aborts the release. The publisher merges existing versions into
`@v/list` and updates it with `If-Match` using the exact
quoted ETag returned by R2, with bounded retries. There is no unquoted ETag or
overwrite fallback. `--dry-run` performs the full preflight without writes.

## Protected promotion

`scripts/release.sh` dispatches the publish workflow on `main`. The workflow
locates the release PR for the signed squash commit and selects the retained
artifact from successful CI in this repository. The artifact names the
exact Git tree and whether CI used staged or public companions. CI on the
signed landing provides the candidate when the PR evidence covers different
inputs.

Before publication the job checks the current main commit, the GitHub
artifact digest, the tested tree and the manifest SHA-256 from the committed
identity. The `go-module-origin` GitHub Environment supplies
`R2_ACCESS_KEY_ID`, `R2_SECRET_ACCESS_KEY`, `R2_BUCKET` and
`R2_S3_ENDPOINT` only to the publish and lock-probe steps. PR CI and public
verification use no R2 credentials.

The five indefinite R2 Bucket Locks cover
`modules/go.lancedb.io/lancedb-go/artifacts/<target>/@v/v`. The publisher creates
`.info`, `.mod` and `.zip` first, merges `@v/list`, then writes discovery.
The live lock probe and public verification must pass before the root tag.
[Release authorization and retry](../../RELEASING.md#publish-the-reviewed-release)

### Lock probe

`scripts/verify-origin-locks.sh` uses the smallest retained `.info` object of
the exact version being published. It reads the object back and byte-compares
it with the staged bytes, then:

1. PUTs the identical reviewed bytes with no create-only precondition and
   requires HTTP 409 with the `ObjectLockedByBucketPolicy` code, retaining the
   actual denial response in the publication log;
2. DELETEs the object and requires the same exact denial;
3. reads the object back a final time and byte-compares it with the staged
   bytes.

A transport failure, an access-denied response (403), any other status and any
other error code are not accepted as proof. After an unexpected overwrite or
delete result the probe performs an authoritative readback: a missing object
(HTTP 404 with `NoSuchKey`) is immediately re-created from the exact staged
bytes with `If-None-Match: *` and the readback is verified, and the run fails
reporting the actual outcome. An unreadable response is never treated as "not
found" and readback hashes only a fully received current object, so a failed
GET cannot reuse a previous temp file. Credentials reach curl through a
mode-0600 netrc file, never through argv, and are never printed.

The object path is URI-encoded for the request (`@v` becomes `%40v`) because
curl signs the path exactly as sent, while AWS CLI and R2 canonicalize the
encoded form. The signed-path fixture runs the real probe against a local
SigV4 verifier with fixed test credentials and also performs an AWS CLI GET
against the same verifier, so a raw-path regression fails with
`SignatureDoesNotMatch`.

### Public verification

`scripts/verify-origin-public.sh` runs after publication without credentials.
It runs `go mod download` from a dedicated temporary probe module with fresh
`GOMODCACHE`/`GOCACHE` per attempt, `GOENV=off`, `GOWORK=off` and the
repository's `go.mod`/`go.sum` out of scope. For every module it checks the
discovery HTML, resolves the exact version through
`https://proxy.golang.org` with `GOSUMDB=sum.golang.org` enabled, requires
`Version`, `Sum` and `GoModSum` to equal the manifest exactly, byte-compares
the payload inside the public zip with the staged payload, and then resolves
the same version through `GOPROXY=direct` to exercise the discovery path and
sumdb. Each target has one monotonic, fractional deadline; every discovery
curl and every proxy/direct `go mod download` gets only the remaining time,
retry sleeps are clipped to the remaining budget, and a failed target does not
consume another target's budget. curl and go run under `timeout` with a
one-second TERM-to-KILL grace for the immediate command; a timeout is reported
as exit 124 or 137. This is not a general detached-descendant guarantee. The
script refuses to verify the public origin with the checksum database
disabled.

## PR checks

`.github/workflows/go-module-origin-checks.yml` runs the generator unit tests,
shell/Python syntax checks, an end-to-end fixture build (a synthetic release
repository, archive set, candidate modules and origin tree), the local
protocol/discovery verification and consumer cross-compiles, and the publisher
and lock-probe fixtures against a local S3 mock: exact denial success, plus
negative cases for transport failure, a non-lock 403, an accepted overwrite,
an accepted delete, a delete that removes the object but loses the response, a
failed GET with identical bytes, and a missing object. A focused deadline
fixture holds a discovery request and a proxy request on a loopback server and
requires the verifier to fail at its own per-target budget while still
attempting the later target. It also measures a slow but successful discovery
stage reducing the proxy stage's remaining budget, and a retry sleep clipped to
the budget. The signed-path fixture runs the real lock probe against a local
SigV4 verifier and compares it with the proven AWS CLI path. The suite also
exercises the public-verification refusal path. It never accesses R2.
