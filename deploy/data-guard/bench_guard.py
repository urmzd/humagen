"""Offline, single-process /v3/chat microbenchmark. Never accepts external requests."""
import argparse
from collections import Counter
from contextlib import ExitStack, contextmanager, redirect_stderr, redirect_stdout
import io
import json
import os
from pathlib import Path
import platform
import sys
import tempfile
from time import perf_counter_ns
from unittest.mock import patch

from detector import ARTIFACTS, Detector, pattern_matches
from policy import Policy, PolicyFile
import redaction
import service

DEST = "https://example.invalid/v1/responses"
MARKER = "000-00-0000"
CASES = {
    "secrets_clean": ("secrets", "Read the forecast.", 204),
    "secrets_policy": ("secrets", "Read the cirrus layer.", 403),
    "model_clean": ("model", "Read the forecast.", 204),
    "model_policy": ("model", "Read the cirrus layer.", 403),
    "model_rewrite": ("model", "Remove the number " + MARKER + " please.", 200),
}


class PatternFixture:
    """Exercise actual pattern matching and redaction without pretending to time ONNX."""
    validate = staticmethod(Detector.validate)

    def __init__(self, directory):
        pass

    def check_recall(self, path):
        pass

    def inspect(self, texts, **kwargs):
        return {text: pattern_matches(text) for text in set(texts)}


OFFLINE = {"HF_HUB_OFFLINE": "1", "TRANSFORMERS_OFFLINE": "1", "HF_HUB_DISABLE_TELEMETRY": "1"}


class PinnedError(Exception):
    """Only fixed diagnostics may cross the benchmark process boundary."""


def local_model():
    directory = os.environ.get("HUMAGEN_TEST_GUARD_MODEL", "")
    if not os.path.isabs(directory) or directory.startswith("//"):
        raise PinnedError("Set HUMAGEN_TEST_GUARD_MODEL to an absolute local directory.")
    try:
        for name in ARTIFACTS:
            path = Path(directory) / name
            if not path.is_file() or not os.access(path, os.R_OK):
                raise PinnedError(f"Missing or unreadable local artifact: {name}")
    except OSError:
        raise PinnedError("Cannot read the local model directory.") from None
    return directory


def application(root, pinned):
    policy = root / "policy.json"
    projects = {mode: {"public": [DEST], "inspect": mode, "categories": {
        "restricted": {"terms": ["cirrus layer"], "destinations": []},
    }} for mode in ("model", "secrets")}
    policy.write_text(json.dumps({"version": 2, "tenants": {"bench": {
        "names": {}, "workspace": [], "projects": projects}}}))
    env = {"GUARD_MODEL_DIR": local_model() if pinned else "",
           "GUARD_DESTINATIONS": json.dumps([DEST]), "GUARD_POLICY_FILE": str(policy),
           "GUARD_CONSOLE_POLICY": "false", "GUARD_WORKERS": "1"}
    with patch.dict(os.environ, env), patch.object(service, "gettempdir", lambda: str(root)), \
            patch.object(service, "Detector", Detector if pinned else PatternFixture):
        try:
            return service.create_app()
        except ImportError:
            raise PinnedError("Local Python runtime requires numpy, onnxruntime and tokenizers.") from None
        except Exception:
            if pinned:
                raise PinnedError("Pinned detector startup failed. Check artifact hashes, runtime and recall gate.") from None
            raise


def instrument(stack, times, session_type=None):
    def wrap(owner, name, phase, static=False):
        original = getattr(owner, name)

        active = False

        def measured(*args, **kwargs):
            # rewrite recursively calls itself for each JSON node.
            nonlocal active
            if active:
                return original(*args, **kwargs)
            active = True
            key = "reinspect" if phase == "inspect" and phase in times else phase
            start = perf_counter_ns()
            try:
                return original(*args, **kwargs)
            finally:
                times[key] += perf_counter_ns() - start
                active = False
                if phase in ("inspect", "onnx_run_subset"):
                    times["passes" if phase == "inspect" else "onnx_calls"] += 1

        stack.enter_context(patch.object(owner, name, staticmethod(measured) if static else measured))

    wrap(PolicyFile, "get", "policy")
    wrap(Policy, "console_rules", "policy")
    wrap(Policy, "decide", "policy", static=True)
    wrap(service, "inspect_secrets", "secrets")
    wrap(redaction, "inspect", "inspect")
    wrap(redaction, "rewrite", "rewrite")
    if session_type is not None:
        wrap(Detector, "_classify_tokens", "batch_subset")
        wrap(session_type, "run", "onnx_run_subset")


def request(app, times, case, size):
    mode, text, expected = CASES[case]
    document = json.dumps({"store": False, "input": "Clouds form as air cools. " * size + text})
    body = json.dumps({"destination": DEST, "scope": {"tenant": "bench", "project": mode},
                       "document": document}).encode()
    env = {"REQUEST_METHOD": "POST", "PATH_INFO": "/v3/chat", "QUERY_STRING": "",
           "CONTENT_TYPE": "application/json", "CONTENT_LENGTH": str(len(body)), "wsgi.input": io.BytesIO(body)}
    response = []

    def respond(status, headers):
        response.append((int(status[:3]), dict(headers).get("Humagen-Guard-Decision")))

    times.clear()
    start = perf_counter_ns()
    result = b"".join(app(env, respond))
    times["total"] = perf_counter_ns() - start
    decision = {204: "chat-allow-v3", 403: None, 200: "chat-redacted-v3"}[expected]
    if response != [(expected, decision)] or not times["policy"]:
        raise ValueError("unexpected decision")
    if expected == 200 and (not result or MARKER.encode() in result or not times["reinspect"]):
        raise ValueError("unverified rewrite")
    times["other"] = times["total"] - sum(times[k] for k in ("policy", "secrets", "inspect", "rewrite", "reinspect"))
    return times.copy()


def summarize(samples):
    def percentiles(values, divisor):
        return {f"p{p}": round(values[(len(values) * p - 1) // 100] / divisor, 6) for p in (50, 95)}

    return {key: percentiles(sorted(row[key] for row in samples),
                             1 if key in ("passes", "onnx_calls") else 1e6)
            for key in sorted(set().union(*samples))}


def run(pinned, repeats, warmup, size):
    report = {"detector": "pinned" if pinned else "pattern_fixture", "path": "in_process_wsgi",
              "timing_unit": "ms", "count_fields": ["passes", "onnx_calls"],
              "samples": repeats, "warmup": warmup, "sentences": size,
              "python": platform.python_version(), "os": platform.system(), "arch": platform.machine(),
              "cases": {}}
    # Suppress the service's ordinary audit output. Never retain it in the report.
    with tempfile.TemporaryDirectory() as directory, open(os.devnull, "w") as sink, \
            redirect_stdout(sink), redirect_stderr(sink), ExitStack() as stack:
        stack.enter_context(patch.dict(os.environ, OFFLINE))
        app = application(Path(directory), pinned)
        times = Counter()
        session_type = None
        if pinned:
            import onnxruntime as ort
            session_type = ort.InferenceSession
            report["onnxruntime"] = ort.__version__
        instrument(stack, times, session_type)
        for case in CASES:
            for _ in range(warmup):
                request(app, times, case, size)
            samples = [request(app, times, case, size) for _ in range(repeats)]
            if pinned and CASES[case][0] == "model" and any(not row["onnx_calls"] for row in samples):
                raise ValueError("missing inference timing")
            report["cases"][case] = summarize(samples)
    return report


@contextmanager
def quiet_runtime():
    # Native runtime diagnostics bypass Python's redirect_stdout/redirect_stderr.
    # Redirect descriptors only in this dedicated CLI process.
    with ExitStack() as stack, open(os.devnull, "wb") as sink:
        for fd in (1, 2):
            saved = os.dup(fd)
            stack.callback(os.close, saved)
            stack.callback(os.dup2, saved, fd)
            os.dup2(sink.fileno(), fd)
        yield


class BenchmarkParser(argparse.ArgumentParser):
    def error(self, message):
        # argparse normally echoes rejected values, which may include private paths.
        self.exit(2, "Invalid benchmark arguments. See --help for supported options and ranges.\n")


def main():
    parser = BenchmarkParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("--pinned", action="store_true", help="require HUMAGEN_TEST_GUARD_MODEL and native dependencies")
    parser.add_argument("--repeats", type=int, default=20, help="positive samples per case")
    parser.add_argument("--warmup", type=int, default=2, help="nonnegative warmup count per case")
    parser.add_argument("--sentences", type=int, default=1, help="synthetic prefix length from 0 to 256")
    args = parser.parse_args()
    if args.repeats < 1 or args.warmup < 0 or not 0 <= args.sentences <= 256:
        parser.error("require positive repeats, nonnegative warmup and 0 to 256 sentences")
    try:
        with quiet_runtime():
            report = run(args.pinned, args.repeats, args.warmup, args.sentences)
    except PinnedError as error:
        sys.exit(str(error))
    except Exception:
        sys.exit("Benchmark failed. Check runtime dependencies, model files and expected synthetic decisions.")
    print(json.dumps(report, indent=2))


if __name__ == "__main__":
    main()
