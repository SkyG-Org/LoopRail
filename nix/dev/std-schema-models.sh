#!/usr/bin/env bash
# Generates pydantic models from the --std protocol's JSON Schema, as a
# client in Python would, and fails when datamodel-codegen fails or types a
# field as Any whose schema is not an open value, such as answer.values.
# Run it by hand from anywhere in the repo; CI does not. It needs uv, which
# fetches datamodel-code-generator, and jq.
#
#   nix/dev/std-schema-models.sh [schema] [models.py]
#
# The schema is looprail/looprail-std.schema.json by default. The models
# are written to models.py when it is given, else to a folder it removes.
set -euo pipefail

top=$(git rev-parse --show-toplevel)
schema=${1:-$top/looprail/looprail-std.schema.json}
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
models=${2:-$work/models.py}

uvx --from 'datamodel-code-generator==0.108.0' datamodel-codegen \
  --input "$schema" --input-file-type jsonschema \
  --output-model-type pydantic_v2.BaseModel --output "$models"

# The properties whose schema is an open value: no type, $ref, const or
# combination of schemas.
jq -r '[.. | objects | select(has("properties")) | .properties | to_entries[]
  | select(.value | (has("type") or has("$ref") or has("const") or has("anyOf") or has("oneOf") or has("allOf")) | not)
  | .key] | unique | .[]' "$schema" >"$work/open"

# The fields of the models typed Any, a map of free values aside.
sed -nE 's/^ +([A-Za-z_][A-Za-z0-9_]*): (.*)$/\1 \2/p' "$models" |
  sed -E 's/dict\[str, Any\]//g' |
  awk '$2 ~ /(^|[^A-Za-z])Any([^A-Za-z]|$)/ { sub(/_$/, "", $1); print $1 }' |
  sort -u >"$work/any"

wrong=$(comm -23 "$work/any" <(sort -u "$work/open"))
if [ -n "$wrong" ]; then
  echo "typed Any, though the schema gives them a shape:" >&2
  echo "$wrong" >&2
  exit 1
fi
echo "ok: $(grep -c '^class ' "$models") models from $schema; Any only for: $(tr '\n' ' ' <"$work/any")"
