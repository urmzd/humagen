"""Check that the service routes a secrets-only project around the privacy model."""
import base64
import contextlib
import io
import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest import mock

import service

DEST = "https://api.anthropic.com/v1/messages"
GITHUB_TOKEN = "ghp_" + "A1b2C3d4E5f6G7h8I9j0K1l2M3n4O5p6Q7r8"


class StubDetector:
    """Stands in for the privacy model. Any inspection fails the request."""

    calls = 0

    def __init__(self, model_dir):
        pass

    def check_recall(self, path):
        pass

    def inspect(self, *args, **kwargs):
        StubDetector.calls += 1
        raise RuntimeError("the privacy model was called")

    validate = check = inspect


class SecretsOnlyServiceTests(unittest.TestCase):
    def setUp(self):
        StubDetector.calls = 0
        self.tmp = tempfile.TemporaryDirectory()
        root = Path(self.tmp.name)
        policy = root / "policy.json"
        policy.write_text(json.dumps({"version": 2, "tenants": {"default": {
            "names": {"moonbeam": [], "mira chen": []}, "workspace": [],
            "projects": {
                "github": {"public": [DEST], "categories": {}, "inspect": "secrets"},
                "personal": {"public": [DEST], "categories": {}},
            },
        }}}))
        env = {"GUARD_MODEL_DIR": str(root), "GUARD_DESTINATIONS": json.dumps([DEST]), "GUARD_POLICY_FILE": str(policy)}
        with mock.patch.dict(os.environ, env), mock.patch.object(service, "Detector", StubDetector), \
                mock.patch.object(service, "gettempdir", return_value=self.tmp.name):
            self.app = service.create_app()

    def tearDown(self):
        self.tmp.cleanup()

    def post(self, project, text, path="/v3/chat", thinking=True):
        # A thinking block with a token in the form the providers issue.
        signature = base64.b64encode(bytes(range(256)) * 2).decode()
        history = [{"role": "assistant", "content": [{"type": "thinking", "thinking": "Read it.", "signature": signature}]}]
        document = json.dumps({"model": "claude-sonnet-5-5", "max_tokens": 10, "messages": [
            *(history if thinking else []), {"role": "user", "content": text},
        ]})
        body = json.dumps({"destination": DEST, "scope": {"tenant": "default", "project": project}, "document": document}).encode()
        env = {"REQUEST_METHOD": "POST", "PATH_INFO": path, "QUERY_STRING": "", "CONTENT_TYPE": "application/json",
               "CONTENT_LENGTH": str(len(body)), "wsgi.input": io.BytesIO(body)}
        status = {}
        audit = io.StringIO()
        with contextlib.redirect_stdout(audit):
            self.app(env, lambda code, headers: status.update(code=code, headers=dict(headers)))
        return status["code"], status["headers"].get("Humagen-Guard-Decision"), audit.getvalue()

    def test_a_secrets_only_project_is_allowed_without_the_model(self):
        for path, decision in (("/v3/chat", "chat-allow-v3"), ("/v2/chat", "chat-allow-v2")):
            with self.subTest(path=path):
                code, header, audit = self.post("github", "Review urmzd/humagen#815 by robertzhu-fireworks.", path)
                self.assertEqual((code, header), ("204 No Content", decision))
                self.assertEqual(json.loads(audit), {"destination": DEST, "counts": {}, "inspect": "secrets"})
        self.assertEqual(StubDetector.calls, 0)

    def test_a_secret_or_a_tenant_name_refuses_the_request(self):
        # A name split by a JSON escape is matched on the decoded text.
        for text, count in (("token " + GITHUB_TOKEN, "secret"), ("ask Moonbeam", "tenant_name"),
                            ("thanks Mira\nChen", "tenant_name")):
            with self.subTest(count=count):
                code, header, audit = self.post("github", text)
                self.assertEqual((code, header), ("403 Forbidden", None))
                self.assertGreater(json.loads(audit)["counts"][count], 0)
        self.assertEqual(StubDetector.calls, 0)

    def test_embedding_requests_still_use_the_model(self):
        body = json.dumps({"destination": DEST, "scope": {"tenant": "default", "project": "github"}, "texts": ["Review it."]}).encode()
        env = {"REQUEST_METHOD": "POST", "PATH_INFO": "/v2/check", "QUERY_STRING": "", "CONTENT_TYPE": "application/json",
               "CONTENT_LENGTH": str(len(body)), "wsgi.input": io.BytesIO(body)}
        status = {}
        with contextlib.redirect_stdout(io.StringIO()):
            self.app(env, lambda code, headers: status.update(code=code))
        self.assertEqual(status["code"], "503 Service Unavailable")
        self.assertGreater(StubDetector.calls, 0)

    def test_other_projects_still_use_the_model(self):
        code, _, _ = self.post("personal", "Review it.", thinking=False)
        self.assertEqual(code, "503 Service Unavailable")
        self.assertGreater(StubDetector.calls, 0)


if __name__ == "__main__":
    unittest.main()
