#!/usr/bin/env bash
set -euo pipefail

base=$(git rev-parse --verify --end-of-options "${1:?base commit required}^{commit}")
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# Read the previous schema as data only. Never run generators from the base ref.
if git cat-file -e "$base:api/proto/service.proto.tmpl" 2>/dev/null; then
  version=$(git show "$base:api/VERSION")
  [[ "$version" =~ ^v[1-9][0-9]*$ ]]
  git show "$base:api/proto/service.proto.tmpl" |
    sed "s/{{[.]Version}}/$version/g" > "$work/service.proto"
else
  git show "$base:api/proto/service.proto" > "$work/service.proto"
fi

protoc -I "$work" -I third_party --descriptor_set_out="$work/base.pb" "$work/service.proto"
KARTG_BASE_DESCRIPTOR="$work/base.pb" go test ./api/proto -run '^TestAPICompatibility$' -count=1
