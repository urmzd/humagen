"""What a workspace's administrators may set from the console, and what they may not."""
from collections import Counter
from contextlib import redirect_stdout
import io
import json
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import patch

from redaction import Review
from service import create_app

LISTED = "https://listed.example/v1/chat/completions"
ADDED = "https://added.example/v1/chat/completions"
POLICY = {"version": 2, "tenants": {"acme": {
    "workspace": [], "names": {"moonbeam": []}, "projects": {
        "plain": {"public": [LISTED], "categories": {"weather": {"terms": ["cirrus layer"], "destinations": [LISTED]}}},
        "strict": {"public": [LISTED], "categories": {}, "inspect": "model"},
    }}}}


class ConsolePolicyTests(unittest.TestCase):
    def ask(self, console, project="plain", destination=LISTED, text="hello", enabled="true", tenant="acme", path="/v3/chat"):
        """The status, and whether the privacy model ran."""
        document = json.dumps({"model": "m", "messages": [{"role": "user", "content": text}]})
        req = {"scope": {"tenant": tenant, "project": project}, "destination": destination}
        req |= {"texts": [text]} if path == "/v2/check" else {"document": document}
        if console is not None:
            req["console"] = console
        raw = json.dumps(req).encode()
        with TemporaryDirectory() as directory:
            policy = Path(directory) / "policy.json"
            policy.write_text(json.dumps(POLICY))
            env = {"GUARD_MODEL_DIR": directory, "GUARD_DESTINATIONS": json.dumps([LISTED]), "GUARD_POLICY_FILE": str(policy), "GUARD_CONSOLE_POLICY": enabled}

            def review(_detector, current, rules, dest, _document):
                allowed = current.decide(rules, dest, [text], Counter())
                return Review(**{"allowed": allowed, "replacement": None, "counts": Counter(), "outcome": "allowed" if allowed else "refused", "passes": 1, "omitted_tools": 0})

            with patch.dict("os.environ", env), patch("service.Detector") as detector, patch("service.gettempdir", return_value=directory), patch("service.review_chat", side_effect=review) as model:
                detector.return_value.check.return_value = Counter()
                app, status, self.audit = create_app(), [], io.StringIO()
                with redirect_stdout(self.audit):
                    app({"REQUEST_METHOD": "POST", "PATH_INFO": path, "QUERY_STRING": "", "CONTENT_TYPE": "application/json",
                         "CONTENT_LENGTH": str(len(raw)), "wsgi.input": io.BytesIO(raw)}, lambda s, _h: status.append(s[:3]))
                return status[0], model.called

    def test_an_approved_address(self):
        self.assertEqual(self.ask(None, destination=ADDED)[0], "403")
        self.assertEqual(self.ask({"approved": True}, destination=ADDED), ("204", True))
        self.assertEqual(json.loads(self.audit.getvalue())["console"], ["destination"])
        self.assertEqual(self.ask({"approved": True}, destination=ADDED.replace("https", "http"))[0], "403")
        # It opens an address, not a project.
        self.assertEqual(self.ask({"approved": True}, project="new", destination=ADDED)[0], "403")

    def test_what_the_file_restricts_stays_restricted(self):
        everything = {"approved": True, "open_projects": True, "inspect": "secrets"}
        self.assertEqual(self.ask(everything, destination=ADDED, text="a cirrus layer")[0], "403")
        self.assertEqual(self.ask(everything, text="a cirrus layer")[0], "204")
        for project in ("plain", "new"):
            self.assertEqual(self.ask(everything, project=project, text="ask moonbeam")[0], "403")

    def test_projects_the_file_does_not_list(self):
        self.assertEqual(self.ask(None, project="new")[0], "403")
        self.assertEqual(self.ask({"open_projects": True}, project="new"), ("204", True))
        self.assertEqual(self.ask({"open_projects": True}, project="new", tenant="other")[0], "204")
        self.assertEqual(self.ask({"open_projects": True}, project="new", destination=ADDED)[0], "403")
        # A request with no project still has none.
        self.assertEqual(self.ask({"open_projects": True}, project="")[0], "403")

    def test_inspection_the_file_names_wins(self):
        self.assertEqual(self.ask({"inspect": "secrets"}), ("204", False))
        self.assertEqual(self.ask({"inspect": "secrets"}, project="strict"), ("204", True))
        key = "ghp_" + "aB3dE6gH9jK2mN5pQ8sT1vW4yZ7bC0eF3hJ6"
        self.assertEqual(self.ask({"inspect": "secrets"}, text="token " + key)[0], "403")

    def test_a_deployment_that_does_not_let_the_console_decides_by_its_file(self):
        everything = {"approved": True, "open_projects": True, "inspect": "secrets"}
        self.assertEqual(self.ask(everything, enabled=""), ("204", True))
        self.assertEqual(self.ask(everything, destination=ADDED, enabled="")[0], "403")
        self.assertEqual(self.ask(everything, project="new", enabled="false")[0], "403")

    def test_a_malformed_policy_is_refused(self):
        for bad in ({}, [], True, {"approved": False}, {"approved": 1}, {"inspect": "off"}, {"inspect": []}, {"other": True}):
            with self.subTest(bad=bad):
                self.assertEqual(self.ask(bad)[0], "400")
        self.assertEqual(self.ask({"open_projects": True}, path="/v2/check")[0], "400")


if __name__ == "__main__":
    unittest.main()
