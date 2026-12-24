"""Run with HUMAGEN_E2E_POSTGRES_URL pointing to a disposable Postgres database."""

import json
import os
import unittest
from datetime import datetime

import psycopg

from inventory import PAGE, inventory


BEFORE = datetime.fromisoformat("2026-12-24T08:00:00+00:00")
OLD = "2026-12-23T22:00:00Z"
SECRET = "MUST_NEVER_APPEAR"
ANA = {"name": "ana", "kind": "person", "owner": True}
VIC = {"name": "vic", "kind": "person"}
SURFACE = {"channel": "D0ANA", "ts": "1700000000.000100", "client": "app"}


class Inventory(unittest.TestCase):
    def setUp(self):
        self.db = psycopg.connect(os.environ["HUMAGEN_E2E_POSTGRES_URL"], autocommit=True)
        self.addCleanup(self.db.close)
        # All fixture writes go to the connection's temporary table only.
        self.db.execute("""
            CREATE TEMP TABLE humagen_state (
              namespace text COLLATE "C", tenant text COLLATE "C", key text COLLATE "C",
              value bytea, PRIMARY KEY(namespace, tenant, key))
        """)
        self.put("threads", "converted:v2", {}, "")
        self.put("runs.v2", "converted:v1", True, "")
        self.put("projects", "p:Initech", {"name": "Initech"})
        self.put("projects", "p:own", {"name": "own", "personal_owner": "ana"})
        self.put("clients", "app", {"client": {
            "surface": "slack", "enabled": True, "home": {"project": "Changed"},
            "slack": {"machine": "svc-app", "people": {"U1": "ana"}},
            "credentials": {"token": SECRET}}})

    def put(self, namespace, key, value, tenant="acme"):
        self.db.execute("INSERT INTO pg_temp.humagen_state VALUES (%s,%s,%s,%s)",
                        (namespace, tenant, key, json.dumps(value).encode()))

    def thread(self, key, **changes):
        record = dict(id=key, project="Initech", channel="general", created_by="ana",
                      created_at=OLD, updated_at="2026-12-25T23:00:00Z", visibility="private",
                      surface=SURFACE, participants=[ANA, {"kind": "agent", "name": SECRET}],
                      title=SECRET, first="\x00" + SECRET)
        self.put("threads", "t:" + key, record | changes)

    def webhook(self, key, **changes):
        record = dict(id=key, thread=key, project="Initech", origin="slack", client="app",
                      created_at=OLD, actor={"user": "ana", "display": SECRET},
                      trigger={"channel": "slack://T01/D0ANA?thread=171.1",
                               "data": {"slack": {"channel": "D0ANA"}, "text": SECRET}},
                      text=SECRET, answer=SECRET)
        self.put("runs.v2", "o:" + key, record | changes)

    def report(self, page_size=2):
        rows = []

        def emit(row):
            if not row.get("complete"):
                self.assertEqual(self.db.execute("SHOW transaction_read_only").fetchone(), ("on",))
                self.assertEqual(self.db.execute("SHOW transaction_isolation").fetchone(),
                                 ("repeatable read",))
            rows.append(row)

        inventory(self.db, "acme", BEFORE, emit, page_size)
        summary = rows.pop()
        self.assertTrue(summary["complete"])
        self.assertEqual(summary["candidates"], len(rows))
        for token in [SECRET, "ana", "vic", "svc-app", "D0ANA", "1700000000", "slack://"]:
            self.assertNotIn(token, json.dumps(rows + [summary]))
        return {row["id"]: row for row in rows}, summary

    def test_older_direct_message_keeps_its_place(self):
        old = "th-00112233445566bb"
        self.thread(old)
        self.thread("later", created_at=BEFORE.isoformat())
        self.thread("primary", project="own")
        self.thread("new", project="own", created_at="2026-12-25T00:00:00Z")
        self.put("threads", "m:" + old + ":001", {"text": SECRET})
        self.put("threads", "s:app:D0ANA:171", {"id": old})
        self.put("threads", "t:" + old, {"id": "foreign", "surface": SURFACE,
                                       "created_at": OLD}, "other")
        self.put("projects", "p:Initech", {"personal_owner": "ana"}, "other")
        rows, summary = self.report(1)
        self.assertEqual(list(rows), [old])
        self.assertEqual(summary["sender_personal_excluded"], 1)
        self.assertEqual(summary["scanned"]["threads"], 4)
        self.assertEqual(rows[old]["project"], "Initech")
        self.assertEqual(rows[old]["ordinary_audience"], "sender_only")
        self.assertEqual(rows[old]["host_machine"], "configured")
        self.assertEqual(rows[old]["people"], 1)
        self.assertEqual(self.report(5), (rows, summary))

    def test_surface_and_parent_and_misreported_audience(self):
        self.thread("s_1", surface=None, session={"parent": "slack://T1/D01/12.1"},
                    visibility="shared", project="")
        self.thread("s_2", session={"parent": "slack://T1/D02/12.2"}, participants=[ANA, VIC])
        self.put("session-audiences", "s_2", {"kind": "direct", "members": ["ana"]})
        self.put("session-audiences", "s_1", {"kind": "public"})
        self.thread("s_3", session={"parent": "github://T1/Docs/12"})
        self.thread("s_4", surface=None, session={"parent": "s_2"})
        self.thread("s_5", surface=SURFACE | {"channel": "G0MPIM"})
        self.thread("s_6", surface=SURFACE | {"channel": "C01"})
        self.thread("console", surface=None)
        rows, _ = self.report()
        self.assertEqual(list(rows), ["s_1", "s_2"])
        self.assertEqual(rows["s_1"]["source"], "session")
        self.assertEqual(rows["s_1"]["reported_audience"], "review")
        self.assertEqual(rows["s_1"]["ordinary_audience"], "project_readers")
        self.assertEqual(rows["s_2"]["reported_audience"], "sender_only")
        self.assertEqual(rows["s_2"]["ordinary_audience"], "participants_with_access")

    def test_unrecorded_webhook_and_current_head(self):
        self.webhook("r1", channel="private")
        self.webhook("r2", trigger={"channel": "slack://T01/D09?thread=10.1"}, project="")
        self.webhook("r3", trigger={}, tag={"meta": {"slack_channel": "D03"}})
        self.webhook("r4", project="own")
        self.webhook("r5", parent="r1")
        self.webhook("r6", origin="api")
        self.webhook("r7", trigger={"channel": "slack://T01/C09?thread=D01"})
        self.webhook("r8", thread="existing")
        self.thread("existing")
        self.webhook("r9", project="own")
        self.thread("r9", surface=None, moves=1)
        self.put("projects", "c:Initech/private", {})
        self.put("projects", "cm:Initech/private", {"members": ["vic"]})
        rows, summary = self.report(1)
        self.assertEqual(list(rows), ["existing", "r1", "r2", "r3", "r9"])
        self.assertEqual(summary["sender_personal_excluded"], 1)
        self.assertEqual(summary["by_ordinary_audience"]["project_readers"], 3)
        self.assertEqual(rows["r1"]["visibility"], "no_thread")
        self.assertEqual(rows["r1"]["host_machine"], "none")
        self.assertEqual(rows["r9"]["ordinary_audience"], "sender_only")
        self.assertEqual(rows["r9"]["project"], "Initech")

    def test_channel_and_uncertain_placement(self):
        for name, members in [("closed", []), ("review", ["role:dev"])]:
            self.put("projects", "c:Initech/" + name, {})
            self.put("projects", "cm:Initech/" + name, {"members": members})
            self.thread(name, channel=name, visibility="shared")
        self.thread("gone", project="old")
        self.thread("deleted", archive={"deleted": OLD})
        self.thread("archived", archive={"at": OLD})
        self.thread("wrong", project="own", created_by="vic")
        self.thread("lost", surface=SURFACE | {"client": "missing"})
        rows, _ = self.report()
        self.assertEqual(rows["closed"]["ordinary_audience"], "none_channel")
        self.assertEqual(rows["review"]["ordinary_audience"], "channel_members_with_access")
        self.assertEqual(rows["gone"]["ordinary_audience"], "review_project")
        self.assertEqual(rows["deleted"]["ordinary_audience"], "none_deleted")
        self.assertTrue(rows["archived"]["archived"])
        self.assertEqual(rows["wrong"]["placement"], "other_personal")
        self.assertEqual(rows["lost"]["host_machine"], "unknown")

    def test_cutoff_and_uncertain_webhooks(self):
        self.webhook("just_before", created_at="2026-12-24T07:59:59.999999999Z")
        self.webhook("at_cutoff", created_at="2026-12-24T02:00:00-06:00")
        self.webhook("missing", trigger={})
        self.webhook("cmd", trigger={"data": {"channel": "D01"}})
        self.webhook("wrong_actor", actor={}, project="own")
        self.webhook("other", origin="github")
        rows, summary = self.report()
        self.assertEqual(list(rows), ["cmd", "just_before", "wrong_actor"])
        self.assertEqual(summary["slack_runs_without_channel"], 1)
        self.assertEqual(rows["wrong_actor"]["placement"], "unknown_owner")

    def test_channel_intersection_and_personal_anomalies(self):
        self.put("projects", "c:Initech/private", {})
        self.put("projects", "cm:Initech/private", {"members": ["vic"]})
        self.thread("excluded", channel="private")
        self.thread("unavailable", channel="gone")
        self.thread("shared", visibility="shared", project="own")
        self.thread("moved", project="own", moves=1)
        self.thread("conflict", project="own", participants=[ANA, VIC])
        self.thread("wrong_owner", project="own", created_by="vic", participants=[VIC])
        rows, _ = self.report()
        self.assertEqual(rows["excluded"]["ordinary_audience"], "none_channel")
        self.assertEqual(rows["unavailable"]["channel_access"], "missing")
        self.assertEqual(rows["shared"]["ordinary_audience"], "personal_owner")
        self.assertEqual(rows["wrong_owner"]["ordinary_audience"], "none_private")
        self.assertEqual(rows["conflict"]["people"], 2)
        self.assertEqual(rows["moved"]["moves"], 1)

    def test_invalid_inputs_and_incomplete_record(self):
        for tenant, before, limit in [("", BEFORE, 1), ("acme", BEFORE.replace(tzinfo=None), 1),
                                      ("acme", BEFORE, 0), ("acme", BEFORE, 251)]:
            with self.assertRaises(ValueError):
                inventory(self.db, tenant, before, self.fail, limit)
        self.thread("bad", created_at=None)
        with self.assertRaises(ValueError):
            inventory(self.db, "acme", BEFORE, self.fail)

    def test_database_projection_does_not_export_private_fields(self):
        self.thread("t1")
        self.webhook("r1")
        self.put("session-audiences", "t1", {"kind": "direct", "members": ["ana"]})
        self.put("clients.secret", "app/token", {"value": SECRET})
        self.put("threads", "m:t1:001", {"text": SECRET})
        for namespace, after, end in [("threads", "t:", "t;"), ("runs.v2", "o:", "o;")]:
            page = self.db.execute(PAGE, {
                "namespace": namespace, "tenant": "acme", "after": after, "end": end,
                "limit": 2, "before": BEFORE, "webhook": namespace == "runs.v2",
            }).fetchall()
            self.assertEqual(len(page), 1)
            for token in [SECRET, "ana", "svc-app", "D0ANA", "1700000000", "slack://"]:
                self.assertNotIn(token, repr(page))

    def test_empty_and_unrecognized_layout(self):
        rows, summary = self.report()
        self.assertEqual(rows, {})
        self.assertEqual(summary["candidates"], 0)
        self.db.execute("DELETE FROM pg_temp.humagen_state WHERE tenant = ''")
        with self.assertRaises(ValueError):
            self.report()


if __name__ == "__main__":
    unittest.main()
