#!/usr/bin/env bash
# Exercise generation without modifying the working tree.
set -euo pipefail
if git grep -nE '/api/v[0-9]+' -- api/proto/service.proto.tmpl '*.go' 'web/src/*.ts' 'web/src/*.tsx'; then
  echo 'Use the generated API prefix instead of a hardcoded route' >&2
  exit 1
fi

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir -p "$work/api/proto" "$work/web/src/api" "$work/scripts"
cp Makefile "$work/"
cp api/proto/service.proto.tmpl "$work/api/proto/"
cp scripts/generate-api.sh "$work/scripts/"
ln -s "$PWD/third_party" "$work/third_party"
cd "$work"

for invalid in '' 1 v0 v01 v1.2 v1/extra $'v1\nv2'; do
  printf '%s\n' "$invalid" > api/VERSION
  if make api-version >/dev/null 2>&1; then
    echo "Unexpectedly accepted API version '$invalid'" >&2
    exit 1
  fi
done

for version in v1 v2 v12; do
  echo "$version" > api/VERSION
  make gen
  grep -Fq "APIVersion = \"$version\"" api/proto/version_gen.go
  grep -Fq "API_VERSION = '$version'" web/src/api/version.ts
  grep -Fq "/api/$version/cartridges" api/proto/service.pb.gw.go
  python3 - "$version" <<'PY'
import json
import sys
from pathlib import Path

version = sys.argv[1]
schema = json.loads(Path("api/proto/kartg.swagger.json").read_text())
assert schema["info"]["version"] == version
paths = schema["paths"]
assert "/health" in paths
assert f"/api/{version}/auth/login" in paths
assert all(path == "/health" or path.startswith(f"/api/{version}/") for path in paths)
PY
done
