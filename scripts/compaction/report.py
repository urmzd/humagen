"""Compare complete paired traces emitted by TestPairedCompaction (stdlib only)."""

import json
import sys
from pathlib import Path
from statistics import median

CASES = Path(__file__).resolve().parents[2] / "internal/platform/testdata/compaction.json"
PATHS = ("active", "next")
SCORES = ("correct", "constraint", "tool", "completed")


def require(ok, message):
    if not ok:
        raise ValueError(message)


def count(obj, key, minimum=0):
    v = obj.get(key)
    require(type(v) is int and v >= minimum, f"bad or missing {key}")
    return v


def metrics(row):
    calls = row["calls"]
    stages = ["summary", "answer"] if row["compact"] else ["answer"]
    require([c["stage"] for c in calls] == stages, "unexpected billing stages")
    for c in calls:
        count(c, "us")
        count(c, "micros")
        count(c, "output", 1)
        require(count(c, "cached") + count(c, "written") <= count(c, "input", 1),
                "cache tiers exceed input")
    require(count(row, "task_us") >= count(row, "checkpoint_us"), "inverted times")
    scores = row["scores"]
    require(all(type(scores.get(k)) is bool for k in SCORES), "missing verdict")
    if scores["completed"]:
        require(all(scores[k] for k in SCORES) and row["status"] == "completed",
                "inconsistent completion")
    summary = calls[0] if row["compact"] else {}
    freed = 0
    if row["compact"]:
        freed = count(row, "before", 1) - count(row, "after", 1)
    return {
        **{k: int(scores[k]) for k in SCORES},
        "calls": len(calls),
        "task_us": row["task_us"], "checkpoint_us": row["checkpoint_us"],
        "marker_tokens_freed": freed, "answer_input": calls[-1]["input"],
        "summary_calls": int(bool(summary)), "summary_us": summary.get("us", 0),
        "summary_input": summary.get("input", 0), "summary_output": summary.get("output", 0),
        "summary_micros": summary.get("micros", 0),
        **{k: sum(c[k] for c in calls) for k in ("input", "cached", "written", "output", "micros")},
    }


def aggregate(arms):
    totals = {k: sum(a[k] for a in arms) for k in arms[0]}
    # Round only after summing integer micro-USD. Failed attempts still cost money.
    n = totals["completed"]
    totals["cost_per_completed_micros"] = (totals["micros"] + n // 2) // n if n else None
    for k in ("checkpoint_us", "task_us", "summary_us"):
        totals["median_" + k] = median(a[k] for a in arms)
    return totals


def difference(a, b):
    return {k: None if a[k] is None or b[k] is None else b[k] - a[k] for k in a}


def compare(rows):
    require(rows, "no rows")
    meta = {k: rows[0][k] for k in ("mode", "model", "prices", "repeats")}
    require(meta["mode"] in ("fixture", "live") and meta["model"] and meta["prices"],
            "missing model, mode or prices")
    repeats = count(meta, "repeats", 1)
    require(repeats <= 10, "unexpected repeat count")
    cases = [c["id"] for c in json.loads(CASES.read_text())]
    expected = {(p, c, t, a) for p in PATHS for c in cases
                for t in range(repeats) for a in (False, True)}
    seen = {}
    models = set()
    for row in rows:
        require(all(row[k] == v for k, v in meta.items()), "mixed configurations")
        require(type(row["compact"]) is bool, "invalid arm")
        key = row["path"], row["case"], count(row, "trial"), row["compact"]
        require(key in expected and key not in seen, f"duplicate or unknown arm {key}")
        seen[key] = metrics(row)
        models.update(c["response_model"] for c in row["calls"] if c.get("response_model"))
    require(len(models) <= 1, "response model changed")
    require(seen.keys() == expected, f"incomplete batch: missing {expected - seen.keys()}")
    report = {**meta, "response_models": sorted(models)}
    for path in PATHS:
        pairs = {(case, t): (seen[path, case, t, False], seen[path, case, t, True])
                 for case in cases for t in range(repeats)}
        full = aggregate([a for a, _ in pairs.values()])
        compact = aggregate([b for _, b in pairs.values()])
        paired = [difference(a, b) for a, b in pairs.values()]
        report[path] = {
            "median_paired_delta": {
                k: median(d[k] for d in paired) for k in ("checkpoint_us", "task_us", "input", "output")
            },
            "attempts_per_arm": len(pairs),
            "full_totals": full, "compact_totals": compact,
            "compact_minus_full": difference(full, compact),
            "lost": {k: sum(a[k] > b[k] for a, b in pairs.values()) for k in SCORES},
            "gained": {k: sum(a[k] < b[k] for a, b in pairs.values()) for k in SCORES},
            "paired_deltas": {f"{case}/{t}": difference(a, b)
                              for (case, t), (a, b) in pairs.items()},
        }
    return report


if __name__ == "__main__":
    with open(sys.argv[1], encoding="utf-8") as source:
        print(json.dumps(compare([json.loads(line) for line in source]), indent=2, allow_nan=False))
