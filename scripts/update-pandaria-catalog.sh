#!/usr/bin/env bash
# Update one Pandaria catalog pin and regenerate its Dockerfile.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

die() {
    echo "Error: $*" >&2
    exit 1
}

usage="Usage: $0 [prod|dev] [minor]  (default: prod, e.g. $0 dev 2.16)"
build=${1-prod}
minor=${2-}
case "$build" in
    -h|--help) echo "$usage"; exit 0 ;;
    prod|dev) ;;
    *) die "$usage" ;;
esac
[[ $# -le 2 ]] || die "$usage"
for tool in git make go yq; do
    command -v "$tool" >/dev/null || die "$tool is required"
done
yq --version | grep -q 'version v4\.' || die "Mike Farah yq v4 is required"

# Infer the minor only when exactly one release line enables this catalog.
if [[ $# -lt 2 ]]; then
    minor=$(yq -r ".chart-versions | to_entries[] | select((.value.$build.pandaria-branch // \"\") != \"\") | .key" config.yaml)
fi
[[ "$minor" =~ ^[0-9]+\.[0-9]+$ ]] || die "Specify one enabled Rancher minor. $usage"
version=".chart-versions.\"$minor\""
pin="$version.upstream-refs.$build.pandaria"
url=$(yq -r '.cluster-repos.pandaria.url // ""' config.yaml)
branch=$(yq -r "$version.$build.pandaria-branch // \"\"" config.yaml)
[[ -n "$url" && -n "$branch" ]] || die "Pandaria is not configured for $minor $build"
[[ "$(yq -r "$pin.branch" lock.yaml)" == "$branch" ]] || die "Expected $branch at $pin.branch in lock.yaml"

ref="refs/heads/$branch"
remote=$(git ls-remote --exit-code --refs -- "$url" "$ref") || die "Cannot resolve $branch in $url"
sha=${remote%%$'\t'*}
[[ "$sha" =~ ^[0-9a-f]{40}$ && "$remote" == "$sha"$'\t'"$ref" ]] || die "Invalid Git response for $branch"
old=$(yq -r "$pin.commit" lock.yaml)
file="Dockerfile.$minor"
if [[ "$build" == dev ]]; then
    file+="-dev"
fi

# Generate in isolation so failed checks cannot overwrite working files.
work=$(mktemp -d "${TMPDIR:-/tmp}/pandaria-catalog.XXXXXXXX")
trap 'rm -rf "$work"' EXIT
cp -R Makefile hack scripts main.go go.mod go.sum vendor internal package config.yaml lock.yaml dockerfiles "$work/"
echo "Pandaria $minor $build ($branch) at $sha"
if [[ "$old" != "$sha" ]]; then
    SHA="$sha" NOW="$(date -u '+%Y-%m-%dT%H:%M:%SZ')" yq -i -I 4 \
        "$pin |= (.commit = strenv(SHA) | .fetched-at = env(NOW))" "$work/lock.yaml"
fi

(
    cd "$work"
    cp lock.yaml expected.lock
    make CI=true TAG=local VERSION=local generate
    cmp -s expected.lock lock.yaml || die "Generation changed other lock metadata. Review make generate first."
    for field in 'git fetch --depth 1 origin ' 'PANDARIA_COMMIT=' '"io.rancher.pandaria.commit"='; do
        grep -Fq "$field$sha" "dockerfiles/$file" || die "Incorrect Pandaria commit for $field in $file"
    done
)
diff -qr -x "$file" dockerfiles "$work/dockerfiles" || die "Other Dockerfiles need regeneration. Review make generate first."
(cd "$work" && go test ./...)

if cmp -s "$work/lock.yaml" lock.yaml && cmp -s "$work/dockerfiles/$file" "dockerfiles/$file"; then
    echo "lock.yaml and $file are up to date."
    exit 0
fi
for target in lock.yaml "dockerfiles/$file"; do
    cmp -s "$work/$target" "$target" || cp "$work/$target" "$target"
done
git --no-pager diff -- lock.yaml "dockerfiles/$file"
