#!/usr/bin/env bash
# Prepare the release sums or verify them from the tested Git tree.
set -euo pipefail

usage() {
  echo "usage: $0 {prepare|check} ROOT_VERSION BASE_REVISION WORK_DIR" >&2
  exit 2
}

[[ $# == 4 ]] || usage
mode=$1
root_version=$2
base=$3
work=$4
repo=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd -P)
cd "$repo"
# shellcheck source=scripts/go-module-origin/release-inputs.sh
source scripts/go-module-origin/release-inputs.sh

case "$mode" in
  prepare)
    git diff --quiet || { echo 'Stage the release inputs before preparing the sums.' >&2; exit 1; }
    revision=$(git write-tree)
    ;;
  check) revision=HEAD ;;
  *) usage ;;
esac

mkdir -p "$work"
work=$(cd "$work" && pwd -P)
source_dir="$work/source"
bundle="$work/bundle"
origin="$bundle/origin"
proxy="$origin/modules"
mkdir "$source_dir" "$bundle"
mkdir -p "$proxy"
git -c core.autocrlf=input -c core.eol=lf archive "$revision" | tar -xf - -C "$source_dir"
git show "$base:go.mod" > "$work/base.mod"

export GOENV=off GOWORK=off GOTOOLCHAIN=local CGO_ENABLED=0 GOSUMDB=sum.golang.org
unset GOPRIVATE GONOPROXY GONOSUMDB GOINSECURE GOFLAGS
export GOPROXY=https://proxy.golang.org
GO=${GO:-go}
root_module=$("$GO" mod edit -json "$source_dir/go.mod" | jq -er .Module.Path)
native_version=$(artifact_version "$source_dir/go.mod")
base_version=$(artifact_version "$work/base.mod")
identity_rel="scripts/go-module-origin/$native_version.identity.json"
identity="$source_dir/$identity_rel"
[[ $(jq -er .version "$identity") == "$native_version" ]]
release_commit=$(jq -er .source_commit "$identity")
release_tag=$(jq -er .source_release "$identity")
for constant in "ReleaseTag = \"$release_tag\"" "ReleaseCommit = \"$release_commit\"" "ReleaseVersion = \"${release_tag#v}\""; do
  grep -Fq "$constant" "$source_dir/pkg/internal/native/manifest.go"
done
[[ $(release_version "$revision") == "$root_version" ]] || {
  echo "The first release in CHANGELOG.md must be $root_version." >&2
  exit 1
}

# A Go-only release uses the existing public companion modules and sums.
if [[ $native_version != "$base_version" ]]; then
  jq -e --arg version "$native_version" '
    .source_repo == "lancedb/lancedb-c" and .source_release == $version
    and (.download_base_url // ("https://github.com/lancedb/lancedb-c/releases/download/" + $version))
        == ("https://github.com/lancedb/lancedb-c/releases/download/" + $version)
  ' "$identity" >/dev/null
  generated="$work/candidate-identity.json"
  IDENTITY="$identity" WORK_DIR="$work/native" ORIGIN_DIR="$origin" \
    CANDIDATES_DIR="$work/native/candidates" IDENTITY_OUT="$generated" \
    scripts/go-module-origin/generate-candidates.sh
  if [[ $mode == prepare ]]; then
    cp "$generated" "$identity"
  fi
  python3 scripts/go-module-origin/verify-candidate-identity.py "$identity" "$work/native/candidates"
  ORIGIN_DIR="$origin" IDENTITY="$identity" scripts/test-go-module-origin.sh
  staged_go_env "$proxy" > "$work/staged.env"
  while IFS= read -r setting; do
    export "$setting"
  done < "$work/staged.env"
fi

(cd "$source_dir" && "$GO" mod tidy -compat=1.21)
(
  cd "$source_dir/examples"
  "$GO" mod edit -json | jq -e --arg root "$root_module" '
    (.Replace | length) == 1 and any(.Replace[];
      .Old.Path == $root and (.Old.Version // "") == "" and (.New.Path == "../" or .New.Path == ".."))' >/dev/null
  if [[ $mode == prepare ]]; then
    for module in "${artifact_modules[@]}"; do
      "$GO" mod edit -droprequire "$module"
    done
  fi
  "$GO" mod tidy -compat=1.21
)
[[ $(artifact_version "$source_dir/examples/go.mod") == "$native_version" ]]

# Require the reviewed native sums in both graphs, even when the companion
# version is already public and the origin itself was reused.
for sums in go.sum examples/go.sum; do
  jq -r --arg version "$native_version" --arg prefix "$artifact_prefix" '
    .targets | to_entries[] | "\($prefix)/\(.key) \($version) \(.value.module_zip_h1)",
      "\($prefix)/\(.key) \($version)/go.mod \(.value.module_gomod_h1)"' "$identity" |
    while IFS= read -r entry; do
      grep -Fxq "$entry" "$source_dir/$sums" || { echo "$sums is missing $entry" >&2; exit 1; }
    done
done

for file in go.mod go.sum examples/go.mod examples/go.sum; do
  if [[ $mode == prepare ]]; then
    cp "$source_dir/$file" "$file"
  else
    cmp "$file" "$source_dir/$file"
  fi
done
if [[ $mode == prepare && $native_version != "$base_version" ]]; then
  cp "$identity" "$identity_rel"
fi

git rev-parse "$revision^{tree}" > "$bundle/source-tree"
printf 'Staged %s at %s with native modules %s\n' "$root_module" "$root_version" "$native_version"
