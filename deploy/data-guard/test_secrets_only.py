"""Check the secrets-only decision for projects that skip the privacy model."""
import json
import unittest

from detector import MAX_BYTES
from secrets_only import secret_counts

# Synthetic credentials in the formats the secret pattern names.
GITHUB = "ghp_" + "A1b2C3d4E5f6G7h8I9j0K1l2M3n4O5p6Q7r8"
AWS = "AKIA" + "ABCDEFGHIJKLMNOP"
KEY = "-----BEGIN OPENSSH PRIVATE KEY-----"


def anthropic(*content):
    return json.dumps({"model": "claude-sonnet-5-5", "max_tokens": 100, "messages": [{"role": "user", "content": list(content)}]})


class SecretsOnlyTests(unittest.TestCase):
    def test_a_review_of_public_code_has_no_findings(self):
        text = ("Review urmzd/humagen#815 at 0928417a6c3f1e2d4b5a6978c0d1e2f3a4b5c6d7 by robertzhu-fireworks. "
                "https://github.com/urmzd/humagen/pull/815#discussion_r4882704174 "
                "Test card 4111111111111111, SSN-like 078-05-1120, IBAN DE89370400440532013000, mira@example.invalid.")
        self.assertEqual(secret_counts(anthropic({"type": "text", "text": text})), {})

    def test_credentials_are_found_in_any_field(self):
        for secret in (GITHUB, AWS, KEY):
            with self.subTest(secret=secret[:12]):
                self.assertGreater(secret_counts(anthropic({"type": "text", "text": "config: " + secret}))["secret"], 0)

    def test_a_json_escape_before_a_key_does_not_hide_it(self):
        # Raw JSON reads "token:\\nghp_...": the escape's "n" joins the key's word.
        document = anthropic({"type": "text", "text": "token:\n" + GITHUB})
        self.assertIn("\\nghp_", document)
        self.assertGreater(secret_counts(document)["secret"], 0)

    def test_keys_inside_tool_arguments_and_results_are_found(self):
        arguments = json.dumps({"env": "TOKEN=x\n" + GITHUB})
        document = json.dumps({"store": False, "input": [
            {"type": "function_call", "call_id": "c", "name": "write_file", "arguments": arguments},
            {"type": "function_call_output", "call_id": "c", "output": json.dumps({"log": "aws\n" + AWS})},
        ]})
        self.assertGreaterEqual(secret_counts(document)["secret"], 2)

    def test_any_wire_shape_is_read_without_rejection(self):
        # A thinking block and unknown fields are fine: nothing is parsed by shape.
        document = json.dumps({"model": "m", "messages": [{"role": "assistant", "content": [
            {"type": "thinking", "thinking": "Read the diff.", "signature": "EqQBCkgIARABGAIiQL"},
            {"type": "server_tool_use", "id": "x", "name": "web_search", "input": {}},
        ]}], "unknown": {"deep": [[[{"a": "b"}]]]}})
        self.assertEqual(secret_counts(document), {})
        self.assertGreater(secret_counts("not json " + GITHUB)["secret"], 0)

    def test_the_document_limit_still_applies(self):
        with self.assertRaises(ValueError):
            secret_counts(anthropic({"type": "text", "text": "x" * MAX_BYTES}))
        with self.assertRaises(ValueError):
            secret_counts(None)


if __name__ == "__main__":
    unittest.main()
