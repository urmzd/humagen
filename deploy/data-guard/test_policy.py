from collections import Counter
import copy
import json
from pathlib import Path
import tempfile
import unittest

from policy import Policy, PolicyFile


class PolicyTests(unittest.TestCase):
    def setUp(self):
        self.destinations = {"local:hashing", "standard", "restricted"}
        self.row = {"public": ["standard", "restricted"], "restricted": ["restricted"], "terms": ["cirrus layer"]}
        self.tenant = {"names": {"moonbeam": ["moonbeam bridge"]}, "workspace": ["local:hashing"], "projects": {"research": self.row}}
        self.document = {"version": 1, "tenants": {"a": self.tenant, "b": {**self.tenant, "names": {}}}}
        self.policy = Policy(self.document, self.destinations)

    def allowed(self, tenant, project, dest, texts, counts=None):
        rules = self.policy.rules({"tenant": tenant, "project": project})
        return rules is not None and self.policy.decide(rules, dest, texts, Counter(counts or {}))

    def test_dictionary_is_tenant_scoped_and_occurrence_specific(self):
        self.assertFalse(self.allowed("a", "research", "standard", ["MOON", "ＢＥＡＭ"]))
        self.assertTrue(self.allowed("b", "research", "standard", ["moonbeam"]))
        self.assertTrue(self.allowed("a", "research", "standard", ["Moonbeam Bridge"]))
        self.assertFalse(self.allowed("a", "research", "standard", ["Moonbeam Bridge and Moonbeam"]))
        self.assertFalse(self.allowed("a", "research", "standard", ["Moonbeam Bridges"]))
        self.assertFalse(self.allowed("a", "research", "standard", ["Moonbeam Bridge"], {"private_person": 1}))

    def test_highest_sensitivity_controls_the_destination(self):
        self.assertTrue(self.allowed("a", "research", "standard", ["weather"]))
        self.assertFalse(self.allowed("a", "research", "standard", ["cirrus", "layer"]))
        self.assertTrue(self.allowed("a", "research", "restricted", ["cirrus layer"]))
        self.assertFalse(self.allowed("a", "research", "restricted", ["cirrus layer and moonbeam"]))
        self.assertFalse(self.allowed("a", "research", "restricted", ["cirrus layer"], {"secret": 1}))
        self.assertTrue(self.allowed("a", "", "local:hashing", ["weather"]))
        self.assertFalse(self.allowed("a", "", "standard", ["weather"]))
        self.assertFalse(self.allowed("a", "absent", "standard", ["weather"]))
        self.assertFalse(self.allowed("absent", "research", "standard", ["weather"]))

    def test_matrix_intersects_all_categories_and_keeps_raw_findings_private(self):
        dests = {"east", "west", "both", "public"}
        categories = {
            "finance": {"terms": ["cirrus layer"], "destinations": ["west", "both"]},
            "engineering": {"terms": ["high tide"], "destinations": ["east", "both"]},
            "embargo": {"terms": ["early snow"], "destinations": []},
        }
        row = {"public": sorted(dests), "categories": categories}
        tenant = {"names": {"moonbeam": []}, "workspace": [], "projects": {"one": row}}
        policy = Policy({"version": 2, "tenants": {"a": tenant}}, dests)
        rules = policy.rules({"tenant": "a", "project": "one"})
        for texts, expected in [
            (["sky"], dests), (["CIRRUS", "ＬＡＹＥＲ"], {"west", "both"}),
            (["high tide"], {"east", "both"}), (["cirrus layer", "high tide"], {"both"}),
            (["early snow", "high tide"], set()), (["moonbeam", "cirrus layer"], set()),
        ]:
            with self.subTest(texts=texts):
                self.assertEqual({d for d in dests if policy.decide(rules, d, texts, Counter())}, expected)
        for category in ("secret", "private_email", "payment_card", "unknown_future_detector", "project_term"):
            self.assertFalse(policy.decide(rules, "both", ["cirrus layer"], Counter({category: 1})))
        counts = Counter()
        self.assertTrue(policy.decide(rules, "both", ["cirrus layer and high tide"], counts))
        self.assertEqual(counts, {"project_term": 2})

    def test_invalid_matrix_never_widens_the_policy(self):
        rule = {"terms": ["high tide"], "destinations": ["standard"]}
        for matrix in [
            {"ocean": {**rule, "destinations": ["undeclared"]}},
            {"ocean": {**rule, "terms": []}},
            {"ocean": {**rule, "terms": ["tide", "TIDE"]}},
            {"ocean": {**rule, "allow_private": True}},
            {"invalid name": rule},
            {f"c{i}": rule for i in range(33)},
            {f"c{i}": {**rule, "terms": [f"t{j}" for j in range(65)]} for i in range(2)},
        ]:
            tenant = {**self.tenant, "projects": {"research": {"public": ["standard"], "categories": matrix}}}
            with self.subTest(matrix=list(matrix)[:2]), self.assertRaises(ValueError):
                Policy({"version": 2, "tenants": {"a": tenant}}, self.destinations)
        with self.assertRaises(ValueError):
            Policy({**self.document, "version": 2}, self.destinations)

    def test_policy_reload_fails_closed(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "policy.json"
            path.write_text(json.dumps(self.document))
            source = PolicyFile(path, self.destinations)
            self.assertIsNotNone(source.get().rules({"tenant": "a", "project": "research"}))
            replacement = copy.deepcopy(self.document)
            del replacement["tenants"]["a"]
            path.write_text(json.dumps(replacement))
            self.assertIsNone(source.get().rules({"tenant": "a", "project": "research"}))
            path.write_text('{"version":1,"tenants":{},"tenants":{}}')
            with self.assertRaises(ValueError):
                source.get()
            path.unlink()
            with self.assertRaises(FileNotFoundError):
                source.get()

    def test_rules_cannot_widen_destination_authority(self):
        for field, value in [("workspace", ["standard"]), ("names", {"moonbeam": ["moonbeam"]})]:
            with self.subTest(field=field), self.assertRaises(ValueError):
                Policy({"version": 1, "tenants": {"a": {**self.tenant, field: value}}}, self.destinations)
        self.row["restricted"] = ["undeclared"]
        with self.assertRaises(ValueError):
            Policy(self.document, self.destinations)


    def test_a_project_may_inspect_secrets_only(self):
        def rules(row, version=2):
            tenant = {**self.tenant, "projects": {"github": row}}
            return Policy({"version": version, "tenants": {"a": tenant}}, self.destinations).rules({"tenant": "a", "project": "github"})

        row = {"public": ["standard"], "categories": {}}
        self.assertEqual(rules(row).inspect, "model")
        self.assertEqual(rules({**row, "inspect": "model"}).inspect, "model")
        secrets = rules({**row, "inspect": "secrets"})
        self.assertEqual((secrets.inspect, secrets.public), ("secrets", {"standard"}))
        # The workspace scope and other projects keep the model.
        self.assertEqual(self.policy.rules({"tenant": "a", "project": ""}).inspect, "model")
        for invalid, version in (({**row, "inspect": "none"}, 2), ({**row, "inspect": ""}, 2), ({**row, "inspect": None}, 2),
                                 ({**self.row, "inspect": "secrets"}, 1)):
            with self.subTest(row=invalid, version=version), self.assertRaises(ValueError):
                rules(invalid, version)


if __name__ == "__main__":
    unittest.main()
