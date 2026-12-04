"""Fails when a pydantic model made from a JSON Schema types a field as Any
that the schema gives a shape. std-schema-models.sh runs it.

    std-schema-any.py SCHEMA MODELS   check the models made from the schema
    std-schema-any.py --self-test     check the check, on a fixture

It imports the models, so it reads each field's annotation however the
generator wrapped it over lines. Each model is matched to the schema's
objects whose properties are its fields, by their JSON names, and each
field typed Any must be an open value in each of them: a property with no
type, $ref, const or combination of schemas. A map of free values,
dict[str, Any], is no Any of its own.
"""

import importlib.util
import json
import os
import sys
import tempfile
from typing import Annotated, Any, Literal, get_args, get_origin

from pydantic import BaseModel, RootModel

SHAPED = ("type", "$ref", "const", "anyOf", "oneOf", "allOf")


def has_any(t):
    """Whether the annotation t holds Any outside a map's values."""
    if t is Any:
        return True
    origin, args = get_origin(t), get_args(t)
    if origin is Literal:
        return False
    if origin is Annotated:
        return has_any(args[0])
    if origin is dict and len(args) == 2 and args[1] is Any:
        return has_any(args[0])
    return any(has_any(a) for a in args)


def objects(node):
    """Every object schema under node that has properties."""
    if isinstance(node, dict):
        if isinstance(node.get("properties"), dict):
            yield node
        for v in node.values():
            yield from objects(v)
    elif isinstance(node, list):
        for v in node:
            yield from objects(v)


def load(path):
    spec = importlib.util.spec_from_file_location("std_schema_models", path)
    module = importlib.util.module_from_spec(spec)
    sys.modules[spec.name] = module
    spec.loader.exec_module(module)
    models = [
        v
        for v in vars(module).values()
        if isinstance(v, type) and issubclass(v, BaseModel) and v.__module__ == spec.name
    ]
    for m in models:
        m.model_rebuild()
    return models


def check(schema_path, models_path):
    """The problems, the models' count, and the fields typed Any."""
    with open(schema_path) as f:
        schema = json.load(f)
    shapes = {}
    for o in objects(schema):
        shapes.setdefault(frozenset(o["properties"]), []).append(o["properties"])
    models = load(models_path)
    problems, typed_any = [], []
    for m in models:
        if issubclass(m, RootModel):
            if has_any(m.model_fields["root"].annotation):
                problems.append(f"{m.__name__} is typed Any")
            continue
        fields = {f.alias or name: f for name, f in m.model_fields.items()}
        matched = shapes.get(frozenset(fields), [])
        if not matched:
            problems.append(f"{m.__name__} matches no object of the schema: {sorted(fields)}")
            continue
        for key, f in sorted(fields.items()):
            if not has_any(f.annotation):
                continue
            typed_any.append(f"{m.__name__}.{key}")
            if any(any(s in props[key] for s in SHAPED) for props in matched):
                problems.append(f"{m.__name__}.{key} is typed Any, though the schema gives it a shape")
    return problems, len(models), typed_any


FIXTURE_SCHEMA = {
    "$defs": {
        "thing": {
            "type": "object",
            "properties": {"shaped": {"type": "string"}, "free": {}},
        },
        "other": {"type": "object", "properties": {"shaped": {}}},
    }
}

# Thing.shaped is typed Any over three lines, as a formatter wraps a long
# annotation, and Other has an open field of the same name.
FIXTURE_MODELS = '''
from __future__ import annotations

from typing import Any

from pydantic import BaseModel


class Thing(BaseModel):
    shaped: (
        Any | None
    ) = None
    free: Any | None = None


class Other(BaseModel):
    shaped: Any | None = None
'''


def self_test():
    with tempfile.TemporaryDirectory() as d:
        schema, models = os.path.join(d, "schema.json"), os.path.join(d, "models.py")
        with open(schema, "w") as f:
            json.dump(FIXTURE_SCHEMA, f)
        with open(models, "w") as f:
            f.write(FIXTURE_MODELS)
        problems, _, _ = check(schema, models)
        want = ["Thing.shaped is typed Any, though the schema gives it a shape"]
        if problems != want:
            print(f"self-test: the check found {problems}, want {want}", file=sys.stderr)
            return 1
    print("ok: the check finds a wrapped Any field, matched by model and name")
    return 0


def main(argv):
    if argv == ["--self-test"]:
        return self_test()
    if len(argv) != 2:
        print(__doc__, file=sys.stderr)
        return 2
    problems, count, typed_any = check(*argv)
    if problems:
        print("\n".join(problems), file=sys.stderr)
        return 1
    print(f"ok: {count} models from {argv[0]}; Any only for: {' '.join(typed_any)}")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
