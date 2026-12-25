from collections import Counter
from contextlib import ExitStack, redirect_stderr, redirect_stdout
import io
import json
import os
import sys
import subprocess
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import bench_guard as bench


class BenchmarkTests(unittest.TestCase):
    def test_synthetic_routes_and_content_free_output(self):
        output = io.StringIO()
        with redirect_stdout(output), redirect_stderr(output):
            report = bench.run(False, 2, 1, 1)
        self.assertEqual(output.getvalue(), "")
        self.assertEqual(report["detector"], "pattern_fixture")
        self.assertIs(bench.service.Detector, bench.Detector)
        self.assertEqual(set(report["cases"]), set(bench.CASES))
        for case, phases in report["cases"].items():
            expected = {"total", "policy", "other", "secrets" if case.startswith("secrets") else "inspect"}
            if case.startswith("model"):
                expected.add("passes")
                self.assertEqual(phases["passes"]["p50"], 2 if case == "model_rewrite" else 1)
            if case == "model_rewrite":
                expected.update(("rewrite", "reinspect"))
            self.assertEqual(set(phases), expected)
            for pair in phases.values():
                self.assertEqual(set(pair), {"p50", "p95"})
                self.assertGreaterEqual(pair["p95"], pair["p50"])
                self.assertGreaterEqual(pair["p50"], 0)
        encoded = json.dumps(report)
        for value in (bench.MARKER, bench.DEST, "forecast", "counts", "id_number", "cirrus", "replacement"):
            self.assertNotIn(value, encoded)

    @unittest.skipUnless(os.environ.get("HUMAGEN_TEST_GUARD_MODEL"), "requires pinned detector")
    def test_pinned_reports_inference_only_on_model_path(self):
        cases = bench.run(True, 1, 0, 1)["cases"]
        for name, phases in cases.items():
            if name.startswith("model"):
                self.assertGreater(phases["batch_subset"]["p50"], 0)
                self.assertGreater(phases["onnx_run_subset"]["p50"], 0)
                self.assertGreaterEqual(phases["onnx_calls"]["p50"], phases["passes"]["p50"])
            else:
                self.assertNotIn("batch_subset", phases)

    def test_pinned_never_falls_back(self):
        for directory in ("", ".", "https://example.invalid/model", "//example.invalid/model"):
            with patch.dict(os.environ, {"HUMAGEN_TEST_GUARD_MODEL": directory}), \
                    patch.object(bench.service, "create_app") as create, \
                    self.assertRaisesRegex(bench.PinnedError, "absolute local directory"):
                bench.run(True, 1, 0, 0)
            create.assert_not_called()

    def test_missing_files_fail_before_loading_without_disclosing_path(self):
        with tempfile.TemporaryDirectory() as directory, \
                patch.dict(os.environ, {"HUMAGEN_TEST_GUARD_MODEL": directory}), \
                patch.object(bench.service, "create_app") as create:
            for name in bench.ARTIFACTS:
                with self.assertRaises(bench.PinnedError) as error:
                    bench.run(True, 1, 0, 0)
                self.assertEqual(str(error.exception), "Missing or unreadable local artifact: " + name)
                (Path(directory) / name).touch()
            create.assert_not_called()

    def test_offline_before_loading_and_sanitized_failure(self):
        def startup():
            observed.update({key: os.environ.get(key) for key in bench.OFFLINE})
            raise RuntimeError(bench.MARKER)

        observed = {}
        with patch.dict(os.environ, {"HF_HUB_OFFLINE": "0"}), \
                patch.object(bench, "local_model", return_value="/unused"), \
                patch.object(bench.service, "create_app", side_effect=startup), \
                self.assertRaises(bench.PinnedError) as error:
            bench.run(True, 1, 0, 0)
        self.assertEqual(observed, bench.OFFLINE)
        self.assertNotIn(bench.MARKER, str(error.exception))

    def test_failed_request_is_not_a_fast_sample(self):
        def refusal(env, respond):
            respond("403 Forbidden", [])
            return []

        with self.assertRaises(ValueError):
            bench.request(refusal, Counter(), "model_rewrite", 1)

    def test_cli_never_echoes_rejected_values_or_native_diagnostics(self):
        for args in (["--repeats", bench.MARKER], ["--pinned"]):
            result = subprocess.run([sys.executable, "-B", bench.__file__, *args],
                                    env={**os.environ, "HUMAGEN_TEST_GUARD_MODEL": bench.MARKER},
                                    capture_output=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertFalse(result.stdout)
            self.assertNotIn(bench.MARKER.encode(), result.stderr)
        result = subprocess.run([sys.executable, "-B", "-c",
                                 "import bench_guard, os\nwith bench_guard.quiet_runtime():\n"
                                 "    os.write(1, b'ignored')\n    os.write(2, b'ignored')"],
                                cwd=Path(bench.__file__).parent, capture_output=True)
        self.assertEqual(result.returncode, 0)
        self.assertFalse(result.stdout or result.stderr)

    def test_exception_details_do_not_reach_cli(self):
        with patch.object(sys, "argv", ["bench_guard.py"]), \
                patch.object(bench.service, "create_app", side_effect=RuntimeError(bench.MARKER)), \
                self.assertRaises(SystemExit) as error:
            bench.main()
        self.assertNotIn(bench.MARKER, str(error.exception))

    def test_nested_rewrite_and_runtime_calls(self):
        class Session:
            def run(self):
                return 42

        times = Counter()
        with ExitStack() as stack:
            bench.instrument(stack, times, Session)
            with patch.object(bench, "perf_counter_ns", side_effect=[0, 100, 100, 110, 110, 125]):
                bench.redaction.rewrite({"nested": ["plain"]}, {}, {})
                for _ in range(2):
                    self.assertEqual(Session().run(), 42)
        self.assertEqual(times, {"rewrite": 100, "onnx_run_subset": 25, "onnx_calls": 2})

    def test_nearest_rank_milliseconds(self):
        samples = [Counter(total=n * 1_000_000) for n in range(1, 101)]
        self.assertEqual(bench.summarize(samples), {"total": {"p50": 50, "p95": 95}})


if __name__ == "__main__":
    unittest.main()
