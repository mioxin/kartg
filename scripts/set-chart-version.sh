#!/usr/bin/env bash
set -euo pipefail

chart=${1:?chart directory required}/Chart.yaml
app=${2:?application version required}
number='(0|[1-9][0-9]*)'
release="^v${number}\\.${number}\\.${number}$"
snapshot="^v${number}\\.${number}\\.${number}-[1-9][0-9]*-g[0-9a-f]+$"

if [[ $app =~ $release || $app =~ $snapshot ]]; then
  version=${app#v}
elif [[ $app =~ ^[0-9a-f]{4,40}$ ]]; then
  # git describe --always returns a bare commit hash without a reachable tag.
  version=0.0.0-g$app
else
  echo "Invalid application version for Helm: $app" >&2
  exit 1
fi

sed -i -e "s/^version:.*/version: $version/" \
       -e "s/^appVersion:.*/appVersion: \"$app\"/" "$chart"
grep -Fxq "version: $version" "$chart"
grep -Fxq "appVersion: \"$app\"" "$chart"
