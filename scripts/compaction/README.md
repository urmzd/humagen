# Paired session compaction

Target: [Humagen v0.334.0](https://github.com/urmzd/humagen/commit/253c0ab2596c057b16e10a69608763c6daf03dba), SDK v0.90.0.
[CLI #31](https://github.com/urmzd/humagen-cli/pull/31) reported a scripted transcript shrinking
from 15,856 to 2,684 tokens. Those are context sizes from that example. This experiment
uses its own fixtures and exercises [the platform operation behind the CLI](https://github.com/urmzd/humagen/pull/995).
It needs no CLI, deployed server, external tools or persistent workspace.

## Reproduce offline

From a complete checkout with the Go toolchain named in go.mod, module access and Python 3.10+,
use a new output path on every invocation.

```sh
python3 -B -m unittest discover -s scripts/compaction -v
go test -race -count=1 -timeout=10m ./internal/platform \
  -run '^Test(PairedCompaction|CompactionEvidenceLoss|CompactionMeter|CompactionLiveNeedsApproval|APersonCompactsASession|AWorkingSessionIsCompactedByItsTurn|ARequestToCompactOutlivesAFailedSummary)$' \
  -args -compact-report="$PWD/offline.jsonl"
python3 scripts/compaction/report.py offline.jsonl
```

Only analyze a successful, complete invocation. The reporter rejects duplicates, missing arms,
mixed configurations, invalid usage and unmatched trials. The Python suite uses constructed
accounting examples. The Go fixture provider extracts evidence from each actual incoming
request, including the summary request, and computes the decision. Its estimated message
token counts omit tool definitions and provider framing. It uses the platform tests'
illustrative price card. These checks measure wiring and arithmetic. Only live runs
can establish model quality, measured latency or economic savings.

## Pair design

Each repetition has six pairs (12 fresh sessions). Pair by case, path and trial, holding the
script, agent and inference configuration fixed. The first arm alternates by case and trial.
Run the same in-memory platform, child tools and session API for both arms. Only the
treatment requests compaction. The control must have zero markers. Treatment must
report the right pending state, emit a single requested marker on the intended run, and settle.

* **Active** blocks the last child, requests compaction while the scribe works, then releases
  the gate in both arms. The first child supplied the corrected policy and scanner result.
  Later checks contain neither. The final child repeats the output instructions.
* **Next** records the policy in an old user message and carries the earlier tool result
  into the agent's reply after checking it reached the agent. Compaction is requested
  between turns. Only the transcript survives between runs. The final question omits the facts.

The full prompt and the summary input must both contain the tested evidence.
The data in `internal/platform/testdata/compaction.json` exercise below, over and exactly
at a corrected cap. The stale cap reverses every decision. For each answer, the platform's
`evals.ScoreAnswer` independently checks the decision, corrected cap, and scanner units
plus receipt. Completion requires a terminal completed run and the entire exact answer
(after trimming). A coincidentally correct decision with a fabricated receipt fails.
A generated tool call counts as an invalid answer and is intercepted before execution.
There is no judge model.

## Reading the report

Keep active and next separate. Each section gives arm totals, compact minus full,
per-pair differences, paired median changes, and counts of newly lost and gained passes.
A negative cost or time delta favors compaction. A positive verdict delta favors compaction.
Compare lost completions and evidence first, even if a gain elsewhere masks a loss.

* `task_us` runs from the decision turn (including replayed active steps) or idle
  compaction opportunity to terminal status, sampled every 5 ms. `checkpoint_us`
  starts at the matched compaction opportunity in both arms. These wall times include
  summarization. Call durations measure through the end of the stream. Do not add them again.
* `marker_tokens_freed` is a platform estimate. `answer_input` measures the final request.
  `input` includes cache reads, writes and all summary prompts. `output` includes all
  generated tokens. Summary counters isolate the overhead already in the totals.
* Costs use SDK usage merging and pricing, in integer micro-USD per call. Divide all
  spend in an arm, including wrong answers, by strict completions in that arm, rounded
  to the nearest micro-USD. Zero completions yields null. The JSONL contains individual
  usage tiers, timings, model identifiers, prices, answers and verdicts. Keep it private.
* The task is a single decision from a replayed state. All paid inference in the task
  is metered. Building history and replaying tools are fixed local fixtures with zero
  vendor spend. Results exclude historic session creation, hypothetical cost of generating
  the tool trajectory, later-turn reuse, and infrastructure charges. This small synthetic
  suite cannot establish production-wide savings. Cache warmth, sampling and server load
  can vary. Use paired repetitions and a pinned model version.

## Live run requires separate approval

First confirm the model, rate card, repetition count and spending allowance. Set a provider
spending limit before running if a hard ceiling is required. The runner limits call shape
and output length, not dollars. A full repetition schedules 12 decisions and 6 summaries.
Unexpected extra requests are blocked. Missing usage, provider errors, invalid compaction
or timeouts invalidate the batch. Reconcile partial charges with the provider before retrying.

Use a dedicated key in `HUMAGEN_COMPACT_KEY`, a pinned OpenAI Chat Completions text model
that supports tools and the full replayed prompt in `HUMAGEN_COMPACT_MODEL`, and
`HUMAGEN_COMPACT_PRICES` containing a JSON SDK Pricing object. Supply Currency (USD),
Source, AsOf, InputPerMTok, CachedInputPerMTok and OutputPerMTok. Include any applicable
CacheWritePerMTok or PerRequest. Token rates are USD per million. The same model is
used for summaries and decisions, with its defaults and a 1,536 token output cap.
Only the synthetic platform prompts are sent. The explicit flag and the approval value
below are both required. Keep the key out of shell history.

```sh
HUMAGEN_COMPACT_APPROVAL=paid-inference-approved \
  go test -count=1 -timeout=60m ./internal/platform -run '^TestPairedCompaction$' \
  -args -compact-live -compact-repeat=1 -compact-report="$PWD/live.jsonl"
python3 scripts/compaction/report.py live.jsonl
```
