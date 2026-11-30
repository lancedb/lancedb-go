#!/usr/bin/env bash
# Shared release coordinates for authoring, CI and publication.
artifact_prefix=go.lancedb.io/lancedb-go/artifacts
artifact_targets=(darwin-arm64 linux-amd64 linux-arm64 windows-amd64 windows-arm64)
artifact_modules=()
for target in "${artifact_targets[@]}"; do
  artifact_modules+=("$artifact_prefix/$target")
done

release_version() {
  git show "$1:CHANGELOG.md" | awk '/^## v[0-9]/ && !version {version=$2} END {print version}'
}

artifact_version() {
  "${GO:-go}" mod edit -json "$1" | jq -er --arg prefix "$artifact_prefix/" \
    --argjson modules "$(printf '%s\n' "${artifact_modules[@]}" | jq -R . | jq -s .)" '
    [.Require[] | select(.Path | startswith($prefix))] as $pins
    | if ($pins | map(.Path) | sort) == $modules and ($pins | map(.Version) | unique | length) == 1
      then $pins[0].Version else error("expected five companion modules at one version") end'
}

companion_mode() {
  local current_version base_version
  current_version=$(artifact_version "$1") || return
  base_version=$(artifact_version "$2") || return
  if [[ $current_version == "$base_version" ]]; then
    echo public
  else
    echo staged
  fi
}

staged_go_env() {
  local python proxy_url
  python=$(command -v python3 || command -v python)
  proxy_url=$("$python" -c 'import pathlib,sys; print(pathlib.Path(sys.argv[1]).resolve().as_uri())' "$1")
  printf 'GOPROXY=%s,https://proxy.golang.org\nGONOSUMDB=%s\nGOSUMDB=sum.golang.org\n' \
    "$proxy_url" "$(IFS=,; echo "${artifact_modules[*]}")"
}
