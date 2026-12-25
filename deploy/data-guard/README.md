# Model data guard

[Deployment and verification guide](../../docs/guides/model-data-guard.md)

## Profile chat inspection offline

Run these commands from the repository root with Python 3.12.

```sh
cd deploy/data-guard
python3 -B -m unittest discover
python3 -B bench_guard.py --sentences 1 --warmup 10 --repeats 100
python3 -B bench_guard.py --sentences 128 --warmup 10 --repeats 100
```

The default `pattern_fixture` uses only the Python standard library. It runs
the real secret scanner, policy, parsing, pattern checks, rewrite and verification
loop. It substitutes pattern matches for neural detection. It cannot measure
model latency or accuracy. The fixture exists only in the benchmark process.

For CPU inference, use an environment that already has the pinned dependencies
in `requirements.txt`. Set `HUMAGEN_TEST_GUARD_MODEL` to an absolute local directory
with the [three pinned artifacts](../../docs/guides/model-data-guard.md#prepare-the-deployment).
Run the same commands with `--pinned` on the benchmark, for example

```sh
python3 -B bench_guard.py --pinned --sentences 1 --warmup 2 --repeats 20
```

Both pinned entry points require explicit local files. They reject model IDs,
URLs, relative paths and missing files before inference. They use local file
loaders only, set offline flags before loading, and retain the normal SHA-256
and recall checks. They never download a model or fall back to the fixture.
An error reports a fixed diagnostic or the required artifact name. No timing
is emitted for a failed request.

For network isolation with an already cached bundled image, run from the
repository root. Set `GUARD_IMAGE_ID` to its local image ID. The following
example uses the Linux AMD64 release layout and requires no registry access.

```sh
docker run --rm --pull=never --network=none --platform linux/amd64 \
  --read-only --tmpfs /tmp:rw,nosuid,nodev,size=32m --cpus=2 --memory=2200m \
  --cap-drop=ALL --security-opt=no-new-privileges --pids-limit=96 \
  -e HUMAGEN_TEST_GUARD_MODEL=/model -e OPENBLAS_NUM_THREADS=1 \
  -v "$PWD/deploy/data-guard:/bench:ro" -w /bench --entrypoint python \
  "${GUARD_IMAGE_ID:?set a cached image ID}" -B bench_guard.py --pinned --warmup 1 --repeats 20
```

Record any CPU emulation when comparing numbers. Do not infer native
performance from an emulated run.

The Python CLI runs entirely in process. Use the CLI in a
separate process because it temporarily wraps functions and suppresses audit
output. It uses a temporary policy and readiness directory. It accepts no
request files or service addresses.

### Read the JSON report

Each case sends a fixed synthetic Responses document to the in-process
`/v3/chat` handler. The sentence count (0 to 256) controls the shared prefix.
Both inspection modes exercise the same clean request and a project term that
policy denies. The model path also exercises a synthetic identifier that
requires a verified replacement. A wrong decision aborts the run.
These are existing enforcement paths. There is no interactive warning step.
Changing inspection mode changes coverage. Do not substitute one for the other.

| Millisecond field | What the timer includes |
| --- | --- |
| total | WSGI entry through response collection, including audit formatting with output discarded |
| policy | Policy file reads, scope and console rule selection, and all policy decisions |
| secrets | Secrets-only scanning and decoding |
| inspect | First full inspection including field preparation, detection and edit selection |
| rewrite | All document rewrites |
| reinspect | All later inspections of replacement candidates |
| other | Remaining handler time including JSON parsing, chat parsing and response construction |
| batch_subset | Pinned detector batch preparation, ONNX execution and label selection, already inside inspect and reinspect |
| onnx_run_subset | Wall time inside ONNX Runtime session.run, already inside batch_subset |

The fields `passes` and `onnx_calls` count inspections and runtime calls per
request, respectively. One inspection may require many batches. Fixture runs
report no ONNX fields. Never interpret fixture timings as inference or
production latency. The rewrite timer counts only the outermost recursive call.

Missing fields indicate unused stages. Each percentile uses nearest rank over
measured requests after per-case warmup. Do not add percentiles. Compare
`model_clean` with `model_rewrite` for the same prefix size. Their suffixes
differ, so use the stage timers for attribution. Record the revision, CPU,
runtime and machine load when comparing runs. Keep the detector mode fixed.

The timer excludes startup, request generation, Go transport, TLS, queueing,
provider calls and user interaction. Samples are serial and include timer
overhead. The benchmark measures guard handler latency only.

## Measure the guarded Go round trip

Run from the repository root. Use Go 1.27.4 with the module dependencies
already cached, OpenSSL on PATH, and permission to bind a loopback socket.
Use an absolute path for each variable below. Pinned mode needs Python 3.12
with NumPy 2.5.5, ONNX Runtime 1.32.0 and tokenizers 0.23.3. The model
directory must contain `model_q4.onnx`, `model_q4.onnx_data` and `tokenizer.json`.
Use the [pinned revision](../../docs/guides/model-data-guard.md#prepare-the-deployment).
No GPU or provider key is required.

```sh
export HUMAGEN_TEST_GUARD_PYTHON=/absolute/path/to/python3
export HUMAGEN_TEST_GUARD_MODEL=/absolute/path/to/model
"$HUMAGEN_TEST_GUARD_PYTHON" -B deploy/data-guard/bench_guard.py --pinned --sentences 1
GOTOOLCHAIN=local GOPROXY=off HUMAGEN_BENCH_GUARD_MODE=pinned HUMAGEN_BENCH_SENTENCES=1 \
  go test -race -run '^$' -bench '^BenchmarkGuardRoundTrip$' -benchtime=20x -timeout=40m ./internal/dataguard
```

For a transport smoke test without model files or Python packages, select
`HUMAGEN_BENCH_GUARD_MODE=pattern_fixture` and use the Go command only.
Repeat with 128 sentences for a longer document. Do not compare timings
collected with different race detector settings.

Each benchmark uses a temporary policy and disposable test certificates.
The Go client submits synthetic JSON to the guard over loopback mutual TLS.
The guard runs the same five cases as the Python benchmark. Approved documents
go to an in-memory provider stub. A refusal must prevent dispatch.
The server discards audit output. No external provider or real data is used.

Read `p50-ms` and `p95-ms` for elapsed time from Go POST through the stub
response or refusal. The default Go ns/op includes sample checks too.
Each case warms up once. The serial WSGI test server closes connections
after each request, so TLS handshakes contribute to the measurements.
These numbers exclude startup, agent orchestration and real provider latency.
They cannot predict production queueing or connection reuse. The Python and
Go runs are separate samples. Do not subtract their percentiles.

### Repeat the Go demo inside the cached Linux AMD64 image

Use the same image ID as the Python demo. The image needs Python at
`/usr/local/bin/python`, OpenSSL and a working directory at `/opt/guard`.
Start at the worktree root. Set Docker to an already running local engine.
The temporary binary directory must be visible to that engine.
This cross-build runs without the race detector. Use the native race
command above for correctness checks.

```sh
(
  set -eu
  : "${GUARD_IMAGE_ID:?set a cached image ID}"
  scratch=$(mktemp -d "$PWD/.guard-demo.XXXXXXXX")
  trap 'rm -f "$scratch/guard.test"; rmdir "$scratch"' EXIT
  chmod 755 "$scratch"
  GOWORK=off GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off GOOS=linux GOARCH=amd64 CGO_ENABLED=0 \
    go test -c -o "$scratch/guard.test" ./internal/dataguard
  docker run --rm --pull=never --network=none --platform linux/amd64 \
    --read-only --tmpfs /tmp:rw,nosuid,nodev,size=32m --cpus=2 --memory=2200m \
    --cap-drop=ALL --security-opt=no-new-privileges --pids-limit=96 \
    -e HUMAGEN_TEST_GUARD_MODEL=/model -e OPENBLAS_NUM_THREADS=1 \
    -e HUMAGEN_TEST_GUARD_PYTHON=/usr/local/bin/python -e HUMAGEN_BENCH_GUARD_MODE=pinned \
    -v "$PWD/deploy/data-guard:/deploy/data-guard:ro" -w /opt/guard \
    -v "$scratch/guard.test:/guard.test:ro" --entrypoint /guard.test \
    "$GUARD_IMAGE_ID" -test.run '^$' -test.bench '^BenchmarkGuardRoundTrip$' \
    -test.benchtime=20x -test.timeout=8m
)
```

Expect five `pinned/sentences_1` rows and PASS. The two policy cases must
refuse delivery. The rewrite case must reach the stub with the synthetic
identifier removed. Neither benchmark implements reversible translation
or times a human confirmation flow.
