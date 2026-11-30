#!/usr/bin/env bash
set -euo pipefail

stage=${1:?staged artifact directory required}
version=${2:?companion version required}
target=${3:?target required}
# shellcheck source=scripts/go-module-origin/release-inputs.sh
source "$(dirname "${BASH_SOURCE[0]}")/release-inputs.sh"
proxy="$stage/origin/modules"
[[ -f $proxy/$artifact_prefix/$target/@v/$version.zip ]] || {
  echo "Missing staged companion $target@$version" >&2
  exit 1
}
staged_go_env "$proxy" >> "${GITHUB_ENV:?GitHub Actions environment file required}"
