#!/usr/bin/env bash
# Exercise the detector on real Git diffs without touching the source checkout.
set -euo pipefail

detector="$(cd "$(dirname "$0")/.." && pwd)/detect-pandaria-release-targets.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cd "$work"
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
git init -q
git config user.name Test
git config user.email test@example.com
mkdir dockerfiles

check() {
  local description=$1 expected=$2 from=${3:-HEAD^} actual
  if [[ "$from" == HEAD^ ]]; then
    git add config.yaml lock.yaml dockerfiles
    git commit -qm "$description"
  fi
  actual=$("$detector" "$from" HEAD | sort)
  if [[ "$actual" != "$expected" ]]; then
    printf 'FAIL %s\nexpected [%s]\ngot [%s]\n' "$description" "$expected" "$actual" >&2
    exit 1
  fi
  echo "ok - $description"
}

# Keep the lock and generated Dockerfile in sync for every simulated update.
pin() {
  local minor=$1 build=$2 repo=$3 revision file="dockerfiles/Dockerfile.$1" branch="release/v$1"
  revision=$(printf '%s' "$4" | git hash-object --stdin)
  if [[ "$build" == dev ]]; then
    file+=-dev
    branch="dev/v$minor"
  fi
  if [[ "$repo" == pandaria ]] && ! grep -qs '^ENV PANDARIA_BRANCH=' "$file"; then
    yq -i ".chart-versions.\"$minor\".$build.pandaria-branch = \"$branch\"" config.yaml
    echo "ENV PANDARIA_BRANCH=$branch" >> "$file"
  fi
  yq -i ".chart-versions.\"$minor\".upstream-refs.$build.$repo.commit = \"$revision\"" lock.yaml
  echo "# $repo $revision" >> "$file"
}

echo 'chart-versions: {}' > config.yaml
echo 'copy-script-hash: first' > lock.yaml
pin 2.16 prod charts charts1
pin 2.16 dev charts charts2
pin 2.17 dev charts charts2
git add .
git commit -qm baseline

pin 2.16 prod pandaria prod1
pin 2.16 dev pandaria dev1
check 'first Pandaria refs' '2.16 dev'
pin 2.16 prod pandaria prod2
check 'prod Pandaria change' '2.16 prod'
pin 2.16 prod charts charts3
check 'prod charts change' '2.16 prod'
pin 2.16 dev pandaria dev2
check 'dev Pandaria change' '2.16 dev'
pin 2.16 prod pandaria prod3
pin 2.16 dev pandaria dev3
check 'prod takes precedence' '2.16 prod'
pin 2.16 prod partner partner1
pin 2.16 dev partner partner1
check 'shared repository change' '2.16 dev'
yq -i '.generated-at = "2026-12-21T00:00:00Z"' lock.yaml
check 'timestamp only' ''
pin 2.17 dev charts charts4
check 'upstream-only line' ''
pin 2.18 dev charts charts4
pin 2.18 dev pandaria dev4
check 'Pandaria dev-only line' '2.18 dev'
yq -i '.copy-script-hash = "second"' lock.yaml
check 'copy script affects every enabled line' $'2.16 dev\n2.18 dev'
check 'first push without a previous revision' $'2.16 dev\n2.18 dev' 0000000000000000000000000000000000000000
yq -i 'del(.chart-versions."2.18".dev.pandaria-branch)' config.yaml
echo '# upstream only' > dockerfiles/Dockerfile.2.18-dev
check 'disabled catalog with a stale lock entry' ''
