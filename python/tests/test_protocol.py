"""Round-trips for the generated protocol types."""

from __future__ import annotations

import unittest
from typing import get_args, get_origin, get_type_hints

from looprail.protocol import (
    JSON,
    UNSET,
    AnswerReply,
    AnswerReplyFrom,
    AuthorizeEvent,
    ClosedEvent,
    ContinueReply,
    InputsReply,
    ProtocolError,
    SignalEvent,
    StepEvent,
    StepEventTokens,
    Unset,
    event_from_json,
    iter_events,
    reply_from_json,
)


class TestProtocol(unittest.TestCase):
    def test_signal_and_closed_round_trip(self) -> None:
        signal = {"event": "signal", "signal": "stop", "outcome": "ok"}
        closed = {"event": "closed", "id": "1"}
        got_signal = event_from_json(signal)
        got_closed = event_from_json(closed)
        self.assertIsInstance(got_signal, SignalEvent)
        self.assertIsInstance(got_closed, ClosedEvent)
        assert isinstance(got_signal, SignalEvent)
        assert isinstance(got_closed, ClosedEvent)
        self.assertEqual(got_signal.to_json(), signal)
        self.assertEqual(got_closed.to_json(), closed)

    def test_answer_keeps_from_and_omits_unset_fields(self) -> None:
        got = reply_from_json(
            {"answer": "q1", "from": {"pid": 7, "mode": "web"}, "id": "r1", "extra": 1}
        )
        self.assertIsInstance(got, AnswerReply)
        assert isinstance(got, AnswerReply)
        self.assertIsInstance(got.from_, AnswerReplyFrom)
        assert isinstance(got.from_, AnswerReplyFrom)
        self.assertEqual(got.from_.pid, 7)
        self.assertEqual(got.from_.mode, "web")
        body = got.to_json()
        self.assertEqual(body["answer"], "q1")
        self.assertEqual(body["id"], "r1")
        self.assertNotIn("from", body)
        self.assertNotIn("action", body)
        self.assertNotIn("extra", body)

    def test_explicit_null_is_kept(self) -> None:
        got = event_from_json(
            {
                "event": "authorize",
                "id": "a",
                "redirect": "https://example.test",
                "servers": None,
            }
        )
        self.assertIsInstance(got, AuthorizeEvent)
        assert isinstance(got, AuthorizeEvent)
        self.assertIsNone(got.servers)
        body = got.to_json()
        self.assertIn("servers", body)
        self.assertIsNone(body["servers"])

    def test_open_values_accept_nested_json(self) -> None:
        values: JSON = {"a": [1, {"b": None}], "ok": True}
        reply = AnswerReply(answer="q", values=values)
        self.assertEqual(reply.to_json()["values"], values)
        inputs = reply_from_json({"inputs": {"name": {"x": 1}, "flag": None}})
        self.assertIsInstance(inputs, InputsReply)
        assert isinstance(inputs, InputsReply)
        self.assertEqual(inputs.inputs["name"], {"x": 1})
        self.assertIsNone(inputs.inputs["flag"])

    def test_continue_uses_the_wire_name(self) -> None:
        reply = ContinueReply(continue_=False)
        self.assertEqual(reply.to_json(), {"continue": False})

    def test_unknown_events_are_skipped_and_bad_json_fails(self) -> None:
        lines = ['{"event":"nope"}\n', "\n", '{"event":"closed","id":"c"}\n']
        events = list(iter_events(lines))
        self.assertEqual(len(events), 1)
        self.assertIsInstance(events[0], ClosedEvent)
        with self.assertRaises(ProtocolError):
            list(iter_events(["{"]))

    def test_extra_fields_are_dropped_at_every_depth(self) -> None:
        got = event_from_json(
            {
                "event": "step",
                "step": "build",
                "status": "ok",
                "loops": 1,
                "extra": True,
                "tokens": {"in": 2, "out": 3, "ignored": 9},
            }
        )
        self.assertIsInstance(got, StepEvent)
        assert isinstance(got, StepEvent)
        self.assertIsInstance(got.tokens, StepEventTokens)
        assert isinstance(got.tokens, StepEventTokens)
        self.assertEqual(got.tokens.in_, 2)
        self.assertIs(got.tokens.context, UNSET)
        body = got.to_json()
        tokens = body["tokens"]
        assert isinstance(tokens, dict)
        self.assertEqual(tokens, {"in": 2, "out": 3})
        self.assertNotIn("extra", body)
        self.assertNotIn("context", tokens)
        servers = event_from_json(
            {
                "event": "authorize",
                "id": "a",
                "redirect": "https://example.test",
                "servers": [
                    {"name": "n", "url": "u", "state": "s", "extra": True, "scopes": ["read"]}
                ],
            }
        )
        self.assertIsInstance(servers, AuthorizeEvent)
        assert isinstance(servers, AuthorizeEvent)
        assert servers.servers is not None
        self.assertEqual(
            servers.servers[0].to_json(),
            {"name": "n", "url": "u", "state": "s", "scopes": ["read"]},
        )

    def test_zero_values_are_kept_when_set(self) -> None:
        tokens = StepEventTokens(in_=0, out=0, context=0)
        self.assertEqual(tokens.to_json(), {"in": 0, "out": 0, "context": 0})

    def test_shaped_fields_stay_concrete(self) -> None:
        answer = get_type_hints(AnswerReply)
        self.assertIs(answer["answer"], str)
        self.assertIn(Unset, get_args(answer["values"]))
        inputs = get_type_hints(InputsReply)["inputs"]
        self.assertIs(get_origin(inputs), dict)
        self.assertIs(get_args(inputs)[0], str)
        step = get_type_hints(StepEvent)
        self.assertIs(step["step"], str)
        outputs = get_args(step["outputs"])
        self.assertIn(Unset, outputs)
        self.assertIs(get_origin(outputs[0]), dict)


if __name__ == "__main__":
    unittest.main()
