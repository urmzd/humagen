// Replays the review Humagen posted on urmzd/humagen#713 on 2026-12-04, as the submit_review call today's review agents make.
import { createServer } from "node:http";

const review = {
  verdict: "request_changes",
  summary:
    "The design is sound: the bundle is built in a job with no OIDC token, the release job gets one bundle file, and publishing uses trusted publishing, with no `NPM_TOKEN`. One blocker, and two things to fix before merge.",
  findings: [
    {
      severity: "error",
      title: "The sandbox filter matches nothing",
      path: "package.json",
      line: 14,
      body: "Root `package.json` line 14 filters on `humagen-slacksandbox`, but `apps/slacksandbox` is still named `@humagen/slacksandbox`. The filter matches nothing, so `pnpm sandbox` and `validate:slack` probably skip validation without failing.",
      suggestion:
        "Revert the filter to `@humagen/slacksandbox`, or rename the package in the same PR. Add `--fail-if-no-match` either way.",
    },
    {
      severity: "warning",
      title: "Unpinned action in the release job",
      path: ".github/workflows/release.yml",
      line: 147,
      body: "`urmzd/sr@v9` is a floating tag in the release job. That job holds `id-token: write`, `contents: write` and the GitHub App token.",
      suggestion: "Pin it to a SHA like the other actions.",
    },
    {
      severity: "warning",
      title: "Version tracking is not confirmed",
      path: "sr.yaml",
      line: 53,
      body: "`apps/slack` is now a separate `packages` entry in `sr.yaml`. Nothing confirms it gets the server’s version, as the PR claims.",
      suggestion: "Dry-run `sr` and show the versions and tags it computes for both packages.",
    },
  ],
};
const text = (c) =>
  typeof c === "string" ? c : Array.isArray(c) ? c.map((p) => p.text ?? "").join("") : "";
createServer(async (q, r) => {
  let raw = "";
  for await (const c of q) raw += c;
  const body = JSON.parse(raw || "{}");
  const m = body.messages ?? [];
  const tools = (body.tools ?? []).map((t) => t.function.name);
  const said = m.some(
    (x) => x.role === "assistant" && x.tool_calls?.some((t) => t.function.name === "submit_review"),
  );
  const sys = m
    .filter((x) => x.role === "system")
    .map((x) => text(x.content))
    .join(" ");
  let delta;
  let finish = "stop";
  if (/name chat sessions/i.test(sys)) delta = { content: "Review pull request 713" };
  else if (tools.includes("submit_review") && !said) {
    delta = {
      tool_calls: [
        {
          index: 0,
          id: "call_1",
          type: "function",
          function: { name: "submit_review", arguments: JSON.stringify(review) },
        },
      ],
    };
    finish = "tool_calls";
  } else
    delta = {
      content: "I asked for changes. One blocker: a check that would pass without running.",
    };
  r.writeHead(200, { "content-type": "text/event-stream" });
  const s = (d, f = null) =>
    r.write(
      `data: ${JSON.stringify({ id: "x", object: "chat.completion.chunk", model: body.model, choices: [{ index: 0, delta: d, finish_reason: f }] })}\n\n`,
    );
  s({ role: "assistant", ...delta });
  s({}, finish);
  r.end("data: [DONE]\n\n");
}).listen(8097, "127.0.0.1");
