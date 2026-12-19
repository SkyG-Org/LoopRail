"""The generated Looprail model: what it refuses, and the file it writes."""

from __future__ import annotations

import json
import unittest

from pydantic import ValidationError

from looprail import Looprail
from looprail.looprail_model import LooprailMetadata, Step

FILE = {
    "metadata": {"spec_version": "1.2.7", "name": "hello", "description": "Says hello."},
    "step": {
        "hello": [
            {
                "kind": "shell",
                "description": "Says hello.",
                "run": ["echo hello"],
                "state_update": {"set": {"said": "hello"}},
            }
        ],
    },
}


class TestLooprailModel(unittest.TestCase):
    def test_a_file_round_trips_with_its_own_field_names(self) -> None:
        model = Looprail.model_validate(FILE)
        self.assertEqual(json.loads(model.model_dump_json(exclude_unset=True)), FILE)
        self.assertEqual(
            Looprail.model_validate_json(model.model_dump_json(exclude_unset=True)), model
        )

    def test_a_hyphenated_field_is_written_by_its_schema_name(self) -> None:
        step = Step.model_validate(
            {"kind": "decision-model", "description": "Decides.", "decision-model": {"name": "d"}}
        )
        assert step.decision_model is not None
        self.assertEqual(step.decision_model.name, "d")
        body = json.loads(step.model_dump_json(exclude_unset=True))
        self.assertEqual(body["decision-model"], {"name": "d"})
        self.assertNotIn("decision_model", body)

    def test_an_unknown_field_fails_naming_it(self) -> None:
        for bad, where in (
            ({**FILE, "stepz": {}}, "stepz"),
            ({**FILE, "step": {"hello": {"kind": "shell", "runn": ["x"]}}}, "step.hello.Step.runn"),
        ):
            with self.assertRaises(ValidationError) as caught:
                Looprail.model_validate(bad)
            self.assertIn(where, str(caught.exception))
            self.assertIn("Extra inputs are not permitted", str(caught.exception))

    def test_a_wrong_type_fails_naming_the_field(self) -> None:
        for bad, where in (
            ({**FILE, "metadata": {"spec_version": 1, "name": "x"}}, "metadata.spec_version"),
            ({**FILE, "step": {"hello": {"kind": "shell", "retries": "3"}}}, "retries"),
            ({**FILE, "step": {"hello": {"kind": "nope"}}}, "step.hello.Step.kind"),
        ):
            with self.assertRaises(ValidationError) as caught:
                Looprail.model_validate(bad)
            self.assertIn(where, str(caught.exception))

    def test_an_array_takes_a_python_sequence_but_a_scalar_is_never_coerced(self) -> None:
        step = Step(kind="shell", description="Says hello.", run=("echo", "hello"))
        body = json.loads(step.model_dump_json(exclude_unset=True))
        self.assertEqual(body["run"], ["echo", "hello"])
        with self.assertRaises(ValidationError) as caught:
            Step.model_validate({"kind": "shell", "run": ("echo", 1)})
        self.assertIn("run.1", str(caught.exception))

    def test_a_field_carries_the_schema_description(self) -> None:
        doc = LooprailMetadata.model_fields["spec_version"].description
        self.assertIsNotNone(doc)
        assert doc is not None
        self.assertIn("spec", doc)


if __name__ == "__main__":
    unittest.main()
