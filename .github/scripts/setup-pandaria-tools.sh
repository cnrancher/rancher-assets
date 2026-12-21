#!/usr/bin/env bash
# The x64 DinD runner may lack the tools used by the lock and release scripts.
set -euo pipefail

if ! command -v make >/dev/null || ! command -v jq >/dev/null; then
  sudo apt-get update
  sudo apt-get install -y make jq
fi

# The scripts use Mike Farah's yq v4 syntax.
if ! yq --version 2>/dev/null | grep -q 'version v4\.'; then
  bin=$(mktemp -d "$RUNNER_TEMP/pandaria-tools.XXXXXXXX")
  curl -fsSL --retry 3 https://github.com/mikefarah/yq/releases/download/v4.44.2/yq_linux_amd64 -o "$bin/yq"
  echo "246b781828353a59fb04ffaada241f78a8f3f25c623047b40306def1f6806e71  $bin/yq" | sha256sum -c -
  chmod +x "$bin/yq"
  echo "$bin" >> "$GITHUB_PATH"
fi
