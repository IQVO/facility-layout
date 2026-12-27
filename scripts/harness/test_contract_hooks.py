"""Unit tests of scripts/contract_hooks.py, with schemathesis stubbed out."""
import importlib.util
import sys
import types
import unittest
import uuid
from pathlib import Path
from unittest import mock

HOOKS = Path(__file__).resolve().parents[1] / "contract_hooks.py"


def load_hooks():
    stub = types.ModuleType("schemathesis")
    stub.hook = lambda fn: fn
    spec = importlib.util.spec_from_file_location("contract_hooks_under_test", HOOKS)
    module = importlib.util.module_from_spec(spec)
    with mock.patch.dict(sys.modules, {"schemathesis": stub}):
        spec.loader.exec_module(module)
    return module


class IdempotencyKeyHook(unittest.TestCase):
    def sent(self, headers):
        case = types.SimpleNamespace(headers=headers)
        load_hooks().before_call(None, case)
        return case.headers

    def test_a_valid_key_becomes_a_fresh_uuid_per_request(self):
        for key in ("same", " ", "~" * 128, "\x1f", "caf\u00e9"):
            first = self.sent({"Idempotency-Key": key})["Idempotency-Key"]
            second = self.sent({"Idempotency-Key": key})["Idempotency-Key"]
            uuid.UUID(first)
            self.assertNotEqual(first, second)

    def test_an_invalid_key_is_sent_as_generated(self):
        for key in ("", "a" * 129):
            with self.subTest(key=key):
                self.assertEqual(self.sent({"Idempotency-Key": key}), {"Idempotency-Key": key})

    def test_an_invalid_key_that_http_trimming_would_repair_stays_invalid(self):
        for key in ("a" * 128 + " ", "\t" + "a" * 128, "ok" + " " * 127):
            with self.subTest(key=key):
                sent = self.sent({"Idempotency-Key": key})["Idempotency-Key"]
                self.assertGreater(len(sent.strip(" \t")), 128)

    def test_a_missing_key_stays_missing(self):
        self.assertEqual(self.sent({"Accept": "*/*"}), {"Accept": "*/*"})
        self.assertIsNone(self.sent(None))


if __name__ == "__main__":
    unittest.main()
