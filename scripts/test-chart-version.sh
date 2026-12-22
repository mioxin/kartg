#!/usr/bin/env bash
set -euo pipefail

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cp -R charts/kartg "$work/chart"

check_version() {
  local app=$1 expected=$2 metadata
  bash scripts/set-chart-version.sh "$work/chart" "$app"
  metadata=$(helm show chart "$work/chart")
  grep -Fxq "version: $expected" <<< "$metadata"
  grep -Fxq "appVersion: $app" <<< "$metadata"
  helm lint "$work/chart" -f values.local.yaml
}

check_version v0.2.0 0.2.0
check_version v1.12.34 1.12.34
check_version v0.2.0-12-gabc1234 0.2.0-12-gabc1234
check_version abc1234 0.0.0-gabc1234

for invalid in main v01.2.3 v1.2 v1.2.3-rc.1; do
  if bash scripts/set-chart-version.sh "$work/chart" "$invalid" 2>/dev/null; then
    echo "Unexpectedly accepted $invalid" >&2
    exit 1
  fi
done
