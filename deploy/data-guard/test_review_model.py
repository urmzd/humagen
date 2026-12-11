"""Check a GitHub review request against the pinned detector.

Needs HUMAGEN_TEST_GUARD_MODEL, the directory with the pinned model files.
The data guard workflow sets it for this suite.
"""
from collections import Counter
import json
import os
from pathlib import Path
import unittest

from chat import chat_document
from policy import Policy
from redaction import inspect, review_chat

MODEL = os.environ.get("HUMAGEN_TEST_GUARD_MODEL", "")


@unittest.skipUnless(MODEL, "requires the pinned offline detector")
class PinnedReviewTests(unittest.TestCase):
    def test_review_request_is_released_only_after_a_clean_inspection(self):
        from detector import Detector

        detector = Detector(MODEL)
        fixture = json.loads((Path(__file__).parent / "testdata" / "review_request.json").read_text())
        destination = fixture["destination"]
        document = json.dumps(fixture["document"], ensure_ascii=False, separators=(",", ":"))
        policy = Policy({"version": 2, "tenants": {"t": {"names": {}, "workspace": [], "projects": {
            "github": {"public": [destination], "categories": {}}}}}}, {destination})
        rules = policy.rules({"tenant": "t", "project": "github"})

        review = review_chat(detector, policy, rules, destination, document)
        # On macOS arm64 each rewrite exposed text next to a marker: the
        # repository name after the redacted product name, then the data
        # block's nonce. Three rewrites and a fourth inspection were needed.
        self.assertEqual((review.allowed, review.outcome), (True, "redacted"), review)
        self.assertLessEqual(review.passes, 4)

        # A new inspection with no cache finds nothing in the released copy.
        _, texts, fragments = chat_document(destination, review.replacement, track_tools=True)
        _, counts, *_ = inspect(detector, texts, fragments, {})
        self.assertEqual(counts, Counter())
        text = json.loads(review.replacement)["messages"][0]["content"][0]["text"]
        self.assertNotIn("9f2c41d07ab3e85c16d4f0a2\">\nPull request", text)
        self.assertIn("internal/platform/builder_connections.go", text)


if __name__ == "__main__":
    unittest.main()
