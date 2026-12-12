"""Check the secrets-only decision for projects that skip the privacy model."""
import base64
import json
import unittest

from detector import MAX_BYTES
from secrets_only import inspect_secrets

# Synthetic credentials in the formats the secret pattern names, split so
# that this file itself never holds one.
GITHUB = "ghp_" + "A1b2C3d4E5f6G7h8I9j0K1l2M3n4O5p6Q7r8"
AWS = "AKIA" + "ABCDEFGHIJKLMNOP"
KEY = "-----BEGIN " + "OPENSSH PRIVATE KEY-----"
# An opaque token in the form the providers issue: base64 of binary bytes.
SIGNATURE = base64.b64encode(bytes(range(256)) * 2).decode()


def anthropic(*content, history=()):
    return json.dumps({"model": "claude-sonnet-5-5", "max_tokens": 100,
                       "messages": [*history, {"role": "user", "content": list(content)}]})


def text(value):
    return anthropic({"type": "text", "text": value})


def secrets(document):
    return inspect_secrets(document)[0]["secret"]


class SecretsOnlyTests(unittest.TestCase):
    def test_a_review_of_public_code_has_no_findings(self):
        review = ("Review urmzd/humagen#815 at 0928417a6c3f1e2d4b5a6978c0d1e2f3a4b5c6d7 by robertzhu-fireworks. "
                  "https://github.com/urmzd/humagen/pull/815#discussion_r4882704174 "
                  "Test card 4111111111111111, SSN-like 078-05-1120, IBAN DE89370400440532013000, mira@example.invalid.")
        self.assertEqual(secrets(text(review)), 0)
        # A base64 certificate is public; only a private key is a secret.
        cert = base64.b64encode(("-----BEGIN CERTIFICATE-----\nMIIB" + "A" * 120).encode()).decode()
        self.assertEqual(secrets(text("ca.crt: " + cert)), 0)

    def test_credentials_are_found_in_any_field(self):
        for secret in (GITHUB, AWS, KEY):
            with self.subTest(secret=secret[:12]):
                self.assertGreater(secrets(text("config: " + secret)), 0)

    def test_a_json_escape_before_a_key_does_not_hide_it(self):
        # Raw JSON reads "token:\\nghp_...": the escape's "n" joins the key's word.
        document = text("token:\n" + GITHUB)
        self.assertIn("\\nghp_", document)
        self.assertGreater(secrets(document), 0)

    def test_keys_inside_tool_arguments_and_results_are_found(self):
        arguments = json.dumps({"env": "TOKEN=x\n" + GITHUB})
        document = json.dumps({"store": False, "input": [
            {"type": "function_call", "call_id": "c", "name": "write_file", "arguments": arguments},
            {"type": "function_call_output", "call_id": "c", "output": json.dumps({"log": "aws\n" + AWS})},
        ]})
        self.assertGreaterEqual(secrets(document), 2)

    def test_a_base64_private_key_is_found(self):
        # As a Kubernetes Secret or a Helm values file holds a TLS key.
        pem = base64.b64encode((KEY + "\nb3BlbnNzaC1rZXktdjEAAAAA\n").encode()).decode()
        self.assertGreater(secrets(text("tls.key: " + pem)), 0)
        self.assertGreater(secrets(text("tls.key: " + pem.replace("+", "-").replace("/", "_").rstrip("="))), 0)

    def test_base64_inside_base64_is_found(self):
        # A Kubernetes Secret's .dockerconfigjson: base64 JSON whose "auth" is base64 again.
        auth = base64.b64encode(("urmzd:" + GITHUB).encode()).decode()
        config = json.dumps({"auths": {"ghcr.io": {"auth": auth}}})
        secret = base64.b64encode(config.encode()).decode()
        self.assertGreater(secrets(text(".dockerconfigjson: " + secret)), 0)

    def test_reasoning_tokens_pass_and_are_not_read_as_text(self):
        thinking = {"role": "assistant", "content": [
            {"type": "thinking", "thinking": "Read the diff.", "signature": SIGNATURE},
            {"type": "redacted_thinking", "data": SIGNATURE},
        ]}
        counts, texts = inspect_secrets(anthropic({"type": "text", "text": "Review it."}, history=[thinking]))
        self.assertEqual(counts, {})
        # Neither on its own nor inside the raw request does a token reach the name check.
        self.assertFalse(any(SIGNATURE in t for t in texts))
        for bad in ("not a token", GITHUB):
            with self.subTest(token=bad[:8]), self.assertRaises(ValueError):
                inspect_secrets(anthropic({"type": "text", "text": "x"}, history=[
                    {"role": "assistant", "content": [{"type": "thinking", "thinking": "x", "signature": bad}]}]))

    def test_names_hidden_by_escapes_reach_the_policy_decoded(self):
        _, texts = inspect_secrets(anthropic({"type": "text", "text": "thanks Mira\nChen"},
                                             {"type": "tool_result", "tool_use_id": "t", "content": json.dumps({"by": "Smith & Co"})}))
        self.assertIn("thanks Mira\nChen", texts)
        self.assertIn("Smith & Co", texts)

    def test_what_cannot_be_read_completely_is_refused(self):
        deep = "[" * 10000 + "]" * 10000
        for name, document in (
            ("invalid JSON", "not json " + GITHUB),
            ("too deep", json.dumps({"a": json.loads("[" * 40 + "]" * 40)})),
            ("a recursion bomb in a string", text(deep + "\n" + GITHUB)),
            ("duplicate keys", text(json.dumps({"x": 1})[:-1] + ', "content": "a", "content": "b"}')),
            ("an image", text("data:image/png;base64,iVBORw0KGgo=")),
            ("over the limit", text("x" * MAX_BYTES)),
        ):
            with self.subTest(name=name), self.assertRaises(ValueError):
                inspect_secrets(document)
        with self.assertRaises(ValueError):
            inspect_secrets(None)

    def test_any_wire_shape_is_read_without_rejection(self):
        # Unknown block types and fields are fine: nothing is parsed by shape.
        document = json.dumps({"model": "m", "messages": [{"role": "assistant", "content": [
            {"type": "server_tool_use", "id": "x", "name": "web_search", "input": {}},
        ]}], "unknown": {"deep": [[[{"a": "b", "type": ["not", "a", "string"]}]]]}})
        self.assertEqual(inspect_secrets(document)[0], {})


if __name__ == "__main__":
    unittest.main()
