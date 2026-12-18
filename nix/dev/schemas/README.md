# SchemaStore copies

The `toml-lint` check validates `python/pyproject.toml` against these schemas, as `tombi.toml` says. Tombi bundles SchemaStore's `pyproject.json`, but not the `hatch.json`, `ruff.json` and `ty.json` it points to, and the check runs offline, so it cannot fetch them.

| File | Source | Copied |
| ---- | ------ | ------ |
| `pyproject.json` | <https://www.schemastore.org/pyproject.json> | 2026-12-18 |
| `hatch.json` | <https://www.schemastore.org/hatch.json> | 2026-12-18 |
| `ruff.json` | <https://www.schemastore.org/ruff.json> | 2026-12-18 |
| `ty.json` | <https://www.schemastore.org/ty.json> | 2026-12-18 |

They come from [SchemaStore](https://github.com/SchemaStore/schemastore), under the Apache License 2.0.

Each file is byte for byte what SchemaStore serves, with one edit: the `"$id"` line of `pyproject.json` is deleted. With it, Tombi resolves `ruff.json` and the other relative references against the web address, not this folder.

No check or fixer rewrites these files.

## Refresh them

Download each file again from its source, delete the `"$id"` line of `pyproject.json`, update the dates above, and run `looprail-dev check toml-lint`.
