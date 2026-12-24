"""Inventory historical Slack DM roots on an already upgraded Humagen snapshot."""

import argparse
import json
import os
import sys
from collections import Counter
from datetime import datetime, timezone
from pathlib import Path

import psycopg
from psycopg.rows import dict_row


PAGE = Path(__file__).with_suffix(".sql").read_text(encoding="utf-8")
SOURCES = (("threads", "t:", "t;"), ("runs.v2", "o:", "o;"))


def ordinary_audience(row):
    """Upper bound for ordinary human readers, before runtime policy gates."""
    if row["deleted"]:
        return "none_deleted"
    if row["placement"] == "unknown":
        return "review_project"
    if row["channel_access"] in ("closed", "missing"):
        return "none_channel"
    if row["visibility"] == "private":
        if row["channel_access"] == "restricted" and not row["channel_possible"]:
            return "none_channel"
        if row["placement"] in ("sender_personal", "other_personal", "unknown_owner"):
            return "personal_owner" if row["owner_present"] else "none_private"
        if row["people"] == 0:
            return "none_private"
        if row["people"] == 1 and row["sender_present"]:
            return "sender_only"
        return "participants_with_access"
    if row["visibility"] not in ("shared", "no_thread"):
        return "review"
    if row["placement"] in ("sender_personal", "other_personal", "unknown_owner"):
        return "personal_owner"
    if row["channel_access"] == "restricted":
        return "channel_members_with_access"
    return "project_readers"


def expected_personal(row):
    if row["placement"] != "sender_personal" or row["moves"] or row["deleted"]:
        return False
    if row["reported_audience"] == "review" or row["filed_channel"] != "general":
        return False
    return row["run_only"] or (
        row["visibility"] == "private" and row["people"] == 1 and row["sender_present"]
    )


def candidate(row, webhook):
    # Allowlist report fields independently of the query.
    return {
        "source": "webhook" if webhook else ("session" if row["session"] else "thread"),
        "id": row["id"],
        "thread": row["thread"],
        "created_at": row["created_at"],
        "client": row["client"],
        "project": row["project"],
        "channel": row["filed_channel"],
        "placement": row["placement"],
        "moves": row["moves"],
        "archived": bool(row["archived"]),
        "visibility": row["visibility"],
        "channel_access": row["channel_access"],
        "people": row["people"],
        "sender_present": row["sender_present"],
        "ordinary_audience": ordinary_audience(row),
        "reported_audience": row["reported_audience"],
        "host_machine": row["host_machine"],
    }


def inventory(db, tenant, before, emit, page_size=250):
    if not tenant.strip() or before.tzinfo is None or not 1 <= page_size <= 250:
        raise ValueError("tenant, timezone and bounded page size required")
    scanned, counts = {}, Counter()
    personal = unidentified = 0
    # Do not boot the platform, open converting stores, provision Personal
    # projects or ask Seer to record exceptional access.
    with db.transaction(force_rollback=True), db.cursor(row_factory=dict_row) as cur:
        cur.execute("SET TRANSACTION ISOLATION LEVEL REPEATABLE READ, READ ONLY")
        cur.execute("SET LOCAL statement_timeout = '30s'")
        cur.execute("SET LOCAL lock_timeout = '2s'")
        cur.execute("SET LOCAL TIME ZONE 'UTC'")
        cur.execute("""
            SELECT count(*) AS markers FROM humagen_state
            WHERE tenant = '' AND (namespace, key) IN
                (('threads','converted:v2'), ('runs.v2','converted:v1'))
        """)
        if cur.fetchone()["markers"] != 2:
            raise ValueError("unrecognized state layout")
        for namespace, after, end in SOURCES:
            scanned[namespace] = 0
            webhook = namespace == "runs.v2"
            while True:
                cur.execute(PAGE, {
                    "namespace": namespace, "tenant": tenant, "after": after,
                    "end": end, "limit": page_size, "before": before, "webhook": webhook,
                })
                rows = cur.fetchall()
                if rows[0]["incomplete"]:
                    raise ValueError("missing record identity or creation time")
                scanned[namespace] += rows[0]["scanned"]
                unidentified += rows[0]["unidentified"]
                for row in rows:
                    if not row["matched"] or (row["host_machine"] == "non_slack" and not webhook):
                        continue
                    if not row["id"] or not row["thread"] or row["project"] is None:
                        raise ValueError("invalid thread or project")
                    if expected_personal(row):
                        personal += 1
                        continue
                    report = candidate(row, webhook)
                    counts[report["ordinary_audience"]] += 1
                    emit(report)
                if rows[0]["scanned"] < page_size:
                    break
                after = rows[0]["cursor"]
    emit({
        "complete": True, "tenant": tenant, "before": before.astimezone(timezone.utc).isoformat(),
        "scanned": scanned, "sender_personal_excluded": personal,
        "slack_runs_without_channel": unidentified, "candidates": sum(counts.values()),
        "by_ordinary_audience": dict(counts),
    })


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--tenant", required=True)
    parser.add_argument("--before", required=True, help="exclusive upgrade instant, ISO 8601 with offset")
    args = parser.parse_args()
    dsn = os.environ.get("HUMAGEN_POSTGRES_URL", "").strip()
    try:
        before = datetime.fromisoformat(args.before.replace("Z", "+00:00"))
    except ValueError:
        parser.error("invalid upgrade instant")
    if not args.tenant.strip() or before.tzinfo is None or not dsn:
        parser.error("provide a tenant, timezone and HUMAGEN_POSTGRES_URL")
    try:
        with psycopg.connect(dsn, autocommit=True, connect_timeout=5) as db:
            inventory(db, args.tenant, before, lambda row: print(json.dumps(row, sort_keys=True)))
    except (psycopg.Error, ValueError, KeyboardInterrupt):
        # Server diagnostics can include snippets of a malformed record or the DSN.
        sys.exit("Inventory incomplete. Discard partial output and check connection, layout and metadata.")


if __name__ == "__main__":
    main()
