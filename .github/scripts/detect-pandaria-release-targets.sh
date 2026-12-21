#!/usr/bin/env bash
# Print one "<minor> <prod|dev>" per changed Pandaria line. Run on the target checkout.
set -euo pipefail

if (( $# != 2 )); then
  echo "Usage: $0 <from_ref> <to_ref>" >&2
  exit 1
fi

from=$1
to=$2
# A branch creation push has no previous revision. Treat all lines as new.
if [[ "$from" =~ ^0+$ ]]; then
  from=$(git hash-object -w -t tree --stdin </dev/null)
else
  git rev-parse --verify "${from}^{commit}" >/dev/null
fi
git rev-parse --verify "${to}^{commit}" >/dev/null

# Reuse upstream's Dockerfile and copy-script-hash detection.
changed=$("$(dirname "$0")/detect-changed-dockerfiles.sh" "$from" "$to")
minors=$(sed -nE 's|^dockerfiles/Dockerfile\.([0-9]+\.[0-9]+)(-dev)?$|\1|p' <<< "$changed" | sort -u)
[[ -n "$minors" ]] || exit 0

before='{}'
if git cat-file -e "$from:lock.yaml" 2>/dev/null; then
  before=$(git show "$from:lock.yaml" | yq -o=json '.chart-versions // {}')
fi
after=$(git show "$to:lock.yaml" | yq -o=json '.chart-versions')
config=$(git show "$to:config.yaml" | yq -o=json '.chart-versions')

# A new pin alone is not a production update. As upstream, prod wins if
# both builds changed. Exclude builds without a locked Pandaria catalog.
jq -Rr --argjson before "$before" --argjson after "$after" --argjson config "$config" '
  def moved($old; $new):
    ($old // "") != "" and ($new // "") != "" and $old != $new;
  . as $minor
  | $before[$minor]."upstream-refs".prod as $old
  | $after[$minor]."upstream-refs" as $refs
  | (if moved($old.charts.commit; $refs.prod.charts.commit)
       or moved($old.pandaria.commit; $refs.prod.pandaria.commit)
     then "prod" else "dev" end) as $build
  | select(($config[$minor][$build]."pandaria-branch" // "") != "")
  | select(($refs[$build].pandaria.commit // "") != "")
  | "\($minor) \($build)"
' <<< "$minors"
