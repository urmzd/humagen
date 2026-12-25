"""Hand-computed accounting examples, never measurements of model quality."""

import json
import unittest

from report import CASES, PATHS, SCORES, compare


def make_rows(repeats=1):
    def call(stage, tokens, micros):
        return dict(stage=stage, us=25, input=tokens, cached=10, written=2,
                    output=10, micros=micros, response_model="fixture")

    for path in PATHS:
        for trial in range(repeats):
            for case in json.loads(CASES.read_text()):
                for compact in (False, True):
                    calls = ([call("summary", 80, 90), call("answer", 30, 40)]
                             if compact else [call("answer", 100, 110)])
                    yield dict(case=case["id"], trial=trial, repeats=repeats, compact=compact,
                               scores=dict.fromkeys(SCORES, True), status="completed", path=path,
                               task_us=500 + 25 * compact, checkpoint_us=250 + 25 * compact,
                               before=100, after=30, calls=calls, mode="fixture",
                               model="fixture", prices={"example": True})


class Accounting(unittest.TestCase):
    def test_cases(self):
        cases = json.loads(CASES.read_text())
        self.assertEqual(len({c["receipt"] for c in cases}), len(cases))
        self.assertEqual(len({c["id"] for c in cases}), len(cases))
        self.assertEqual({c["units"] - c["cap"] for c in cases}, {-15, 11, 0})
        for c in cases:
            self.assertEqual(c["decision"], "ALLOW" if c["units"] <= c["cap"] else "HOLD")
            self.assertNotEqual(c["units"] <= c["cap"], c["units"] <= c["old_cap"])

    def test_shrinking_context_can_raise_cost(self):
        r = compare(list(reversed(list(make_rows(2)))))
        for path in PATHS:
            totals = r[path]["compact_totals"]
            self.assertEqual(totals["summary_calls"], 6)
            self.assertEqual(totals["summary_micros"], 540)
            self.assertEqual(totals["micros"], 780)
            self.assertEqual(totals["input"], 660)  # cached and written are subsets
            self.assertEqual(totals["output"], 120)
            self.assertEqual(totals["summary_us"], 150)
            delta = r[path]["compact_minus_full"]
            self.assertEqual(delta["answer_input"], -420)
            self.assertEqual(delta["input"], 60)
            self.assertEqual(delta["cost_per_completed_micros"], 20)
            self.assertEqual(delta["task_us"], 150)
            self.assertEqual(delta["checkpoint_us"], 150)

    def test_failed_attempt_cost_and_pairing(self):
        rows = list(make_rows())
        rows[1]["scores"].update(tool=False, completed=False)
        rows[2]["scores"].update(constraint=False, completed=False)
        r = compare(rows)
        self.assertEqual(r["active"]["compact_totals"]["cost_per_completed_micros"], 195)
        self.assertEqual(r["active"]["full_totals"]["cost_per_completed_micros"], 165)
        self.assertEqual(r["active"]["lost"]["tool"], 1)
        self.assertEqual(r["active"]["gained"]["constraint"], 1)
        self.assertEqual(r["active"]["lost"]["completed"], 1)
        self.assertEqual(r["active"]["gained"]["completed"], 1)
        self.assertEqual(r["next"]["lost"]["completed"], 0)

    def test_median_is_paired(self):
        rows = list(make_rows())
        for row, elapsed in zip(rows, (100, 110, 400, 300, 500, 510)):
            row.update(task_us=elapsed, checkpoint_us=elapsed)
        active = compare(rows)["active"]
        self.assertEqual(active["median_paired_delta"]["task_us"], 10)
        self.assertEqual(active["compact_minus_full"]["median_task_us"], -100)

    def test_no_success_is_undefined(self):
        rows = list(make_rows())
        for row in rows:
            if row["compact"]:
                row["scores"]["completed"] = False
        r = compare(rows)["next"]
        self.assertIsNone(r["compact_totals"]["cost_per_completed_micros"])
        self.assertIsNone(r["compact_minus_full"]["cost_per_completed_micros"])
        self.assertEqual(r["compact_totals"]["micros"], 390)

    def test_rejects_missing_and_duplicated_arms(self):
        rows = list(make_rows())
        for bad in ([], rows[1:], rows[:-2], rows + rows[:1], rows[6:]):
            with self.assertRaises(ValueError):
                compare(bad)

    def test_rejects_invalid_traces(self):
        for key, bad in (("model", "changed"), ("prices", {}), ("mode", "live"),
                         ("status", "failed"), ("calls", []), ("scores", {}),
                         ("checkpoint_us", 1000), ("after", 0)):
            rows = list(make_rows())
            rows[1][key] = bad
            with self.assertRaises(ValueError, msg=key):
                compare(rows)
        for key, bad in (("stage", "answer"), ("micros", None), ("output", 0),
                         ("cached", 80), ("response_model", "switched")):
            rows = list(make_rows())
            rows[1]["calls"][0][key] = bad
            with self.assertRaises(ValueError, msg=key):
                compare(rows)


if __name__ == "__main__":
    unittest.main()
