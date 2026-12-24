#!/usr/bin/env python3
"""Tests for scripts/harness/pinned_consumers.py (stdlib unittest, no network)."""
import json
import os
import sys
import unittest

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import pinned_consumers as pc  # noqa: E402

PRODUCER = "IQVO/inbound-receiving"


class ParsePins(unittest.TestCase):
    def test_keeps_only_pins_of_the_producer(self):
        raw = json.dumps({"pins": [{"repo": PRODUCER, "path": "contracts/openapi.yaml"},
                                   {"repo": "IQVO/other", "path": "contracts/openapi.yaml"}]})
        self.assertEqual(pc.parse_pins(raw, PRODUCER), [{"repo": PRODUCER, "path": "contracts/openapi.yaml"}])

    def test_unreadable_input_is_empty_not_an_error(self):
        for raw in ("", "not json", "[]", "null"):
            self.assertEqual(pc.parse_pins(raw, PRODUCER), [], raw)


class Classify(unittest.TestCase):
    def test_openapi_is_rest_and_asyncapi_is_events(self):
        pins = [{"path": "contracts/openapi-inbound.yaml"}, {"path": "contracts/asyncapi.yaml"}]
        self.assertEqual(pc.classify("consumer", pins), {("rest", "consumer"), ("events", "consumer")})

    def test_other_files_are_ignored(self):
        self.assertEqual(pc.classify("consumer", [{"path": "contracts/schema.json"}, {}]), set())

    def test_odd_repo_names_never_reach_the_failure_text(self):
        self.assertEqual(pc.classify("bad name; rm -rf", [{"path": "openapi.yaml"}]), set())


class Main(unittest.TestCase):
    def test_lookup_failure_writes_empty_lists(self):
        import tempfile
        out = tempfile.NamedTemporaryFile("w+", delete=False)
        out.close()
        os.environ.update(PRODUCER=PRODUCER, GITHUB_OUTPUT=out.name)
        original = pc.lookup
        pc.lookup = lambda _p: (_ for _ in ()).throw(RuntimeError("boom"))
        try:
            pc.main()
        finally:
            pc.lookup = original
        with open(out.name) as fh:
            self.assertEqual(fh.read(), "rest=\nevents=\n")
        os.unlink(out.name)


if __name__ == "__main__":
    unittest.main()
