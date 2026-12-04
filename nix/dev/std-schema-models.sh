#!/usr/bin/env bash
# Generates pydantic models from the --std protocol's JSON Schema, as a
# client in Python would, and fails when datamodel-codegen fails or types a
# field as Any whose schema is not an open value, such as answer.values.
# std-schema-any.py checks the models, after it checks itself on a fixture.
# Run it by hand from anywhere in the repo; CI does not. It needs uv, which
# fetches datamodel-code-generator and the pydantic the models import.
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
generator='datamodel-code-generator==0.108.0'

uvx --from "$generator" datamodel-codegen \
  --input "$schema" --input-file-type jsonschema \
  --output-model-type pydantic_v2.BaseModel --output "$models"

check=(uv run --no-project --with "$generator" python -I "$top/nix/dev/std-schema-any.py")
"${check[@]}" --self-test
"${check[@]}" "$schema" "$models"
