#!/usr/bin/env bash
# Publish one authorized release from the signed, reviewed main checkout.
set -euo pipefail

version=${1:?usage: scripts/release.sh vX.Y.Z[-preview.N]}
[[ $# == 1 && $version =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]]
cd "$(dirname "${BASH_SOURCE[0]}")/.."
# shellcheck source=scripts/go-module-origin/release-inputs.sh
source scripts/go-module-origin/release-inputs.sh
export GOENV=off GOTOOLCHAIN=local GOWORK=off
unset GOPRIVATE GONOPROXY GONOSUMDB GOINSECURE GOFLAGS
root_module=$(go mod edit -json | jq -er .Module.Path)
repo=${root_module#github.com/}
workflow="repos/$repo/actions/workflows/publish-go-module-origin.yml"
source_commit=$(git rev-parse HEAD)

require_main() {
  local main_ref
  main_ref=$(git ls-remote --exit-code origin refs/heads/main)
  [[ ${main_ref%%$'\t'*} == "$source_commit" ]] || {
    echo "The reviewed release commit $source_commit is no longer the tip of main." >&2
    exit 1
  }
}

git diff --quiet HEAD --
[[ $(release_version HEAD) == "$version" && $(release_version HEAD^1) != "$version" ]] || {
  echo "The main checkout must contain the newly merged release entry for $version." >&2
  exit 1
}

# Resume a successful or still-running publication for this exact source.
# On a failed publication a new dispatch selects the retained CI artifact
# again. The immutable writer recognizes and verifies objects already present.
run_id=$(gh api --paginate --slurp "$workflow/runs?head_sha=$source_commit&event=workflow_dispatch&per_page=100" |
  jq -r --arg sha "$source_commit" '[.[].workflow_runs[] | select(
    .head_sha == $sha and .head_branch == "main" and .event == "workflow_dispatch"
    and .display_title == ("Publish Go origin from " + $sha)
    and (.status != "completed" or .conclusion == "success"))]
    | sort_by(.conclusion != "success") | first | .id // empty')
if [[ -z $run_id ]]; then
  require_main
  run_id=$(jq -nc --arg sha "$source_commit" \
    '{ref:"main", return_run_details:true, inputs:{source:$sha, publish:"true"}}' |
    gh api --method POST "$workflow/dispatches" --input - | jq -er .workflow_run_id)
fi
gh run watch "$run_id" --repo "$repo" --exit-status
# A dispatch from a moved ref can otherwise succeed with all jobs skipped.
gh api "repos/$repo/actions/runs/$run_id" | jq -e --arg sha "$source_commit" '
  .head_sha == $sha and .head_branch == "main" and .conclusion == "success"
  and .display_title == ("Publish Go origin from " + $sha)' >/dev/null

# Once the origin operation has succeeded for this source, an unrelated
# fast-forward of main does not invalidate the signed release.
git fetch --no-tags origin refs/heads/main
git merge-base --is-ancestor "$source_commit" FETCH_HEAD || {
  echo "The reviewed release commit $source_commit is no longer in main." >&2
  exit 1
}
work=$(mktemp -d)
trap 'chmod -R u+w "$work"; rm -rf "$work"' EXIT
tag_ref="refs/tags/$version"
if git ls-remote --exit-code --refs origin "$tag_ref" > "$work/remote-tag"; then
  git fetch --no-tags origin "$tag_ref"
  tag_object=$(git rev-parse FETCH_HEAD)
  [[ $tag_object == "$(cut -f1 "$work/remote-tag")" ]]
  git verify-tag "$tag_object"
  [[ $(git rev-parse "$tag_object^{commit}") == "$source_commit" ]]
else
  result=$?
  [[ $result == 2 ]] || exit "$result"
  if ! git show-ref --verify --quiet "$tag_ref"; then
    git tag -s "$version" "$source_commit" -m "Release $version"
  fi
  git verify-tag "$tag_ref"
  [[ $(git rev-parse "$tag_ref^{commit}") == "$source_commit" ]]
  git push origin "$tag_ref"
fi

flag=--latest
prerelease=false
if [[ $version == *-* ]]; then
  flag=--prerelease
  prerelease=true
fi
release_fields=tagName,isDraft,isPrerelease
if ! release=$(gh release view "$version" --repo "$repo" --json "$release_fields"); then
  git show HEAD:CHANGELOG.md | awk -v version="$version" '
    /^## / { if (capture) exit; capture = ($2 == version); next }
    capture { print }' > "$work/notes.md"
  gh release create "$version" --repo "$repo" --verify-tag "$flag" \
    --title "$version" --notes-file "$work/notes.md"
  release=$(gh release view "$version" --repo "$repo" --json "$release_fields")
fi
jq -e --arg version "$version" --argjson prerelease "$prerelease" '
  .tagName == $version and .isDraft == false and .isPrerelease == $prerelease' \
  <<< "$release" >/dev/null

# Check the public distribution with a new cache and no committed go.sum to
# substitute for sumdb. Re-running after a transient proxy failure resumes here.
(
  cd "$work"
  GOPROXY=https://proxy.golang.org GOSUMDB=sum.golang.org GOMODCACHE="$work/modcache" \
    go mod download -json "$root_module@$version" > root.json
  jq -e --arg version "$version" --arg sha "$source_commit" '
    .Version == $version and .Origin.Hash == $sha and (.Sum | startswith("h1:"))
    and (.GoModSum | startswith("h1:"))' root.json >/dev/null
  jq '{Version, Sum, GoModSum, Origin}' root.json
)
