// Example data for the product pictures on the home page: a small server that speaks Anthropic's Messages format and gives each agent its line. Not a real model.
import { createServer } from "node:http";

const nap = (ms) => new Promise((r) => setTimeout(r, ms));
const text = (c) =>
  typeof c === "string" ? c : Array.isArray(c) ? c.map((p) => p.text ?? "").join("") : "";
const JOBS = [
  {
    match: /Why did sign-ups drop/i,
    title: "Why sign-ups dropped",
    ask: [
      [
        "analyst",
        "Find when it dropped",
        "When did sign-ups fall, and at which step?",
        "Sign-ups fell by half at 14:10 on Tuesday, at the email step.",
      ],
      [
        "engineer",
        "Check what changed",
        "What was released on Tuesday that touches sign-up?",
        "Release 2.8 went out at 14:06. It changed the email check, and the new check refuses a plus sign.",
      ],
      [
        "support",
        "Read what customers say",
        "What did people write about signing up since Tuesday?",
        "Fourteen people wrote that the form refused their email address.",
      ],
    ],
    answer:
      "**Release 2.8 refuses email addresses with a plus sign.**\n\n1. Sign-ups fell by half at 14:10 on Tuesday, four minutes after the release.\n2. Fourteen people wrote that the form refused their address.\n3. The fix is one line in the email check.",
  },
  {
    match: /the Acme renewal/i,
    title: "The Acme renewal",
    ask: [
      [
        "account",
        "Read the past meetings",
        "What did Acme ask for this year?",
        "In October they asked for a two-year term.",
      ],
      [
        "support",
        "List their open requests",
        "Which requests from Acme are still open?",
        "Two are open. Both have a fix planned for January 8.",
      ],
      [
        "finance",
        "Check the contract",
        "When does the contract end, and how much do they use?",
        "It ends on January 31. Their use is up by a third.",
      ],
    ],
    answer:
      "**Start with the two requests that are still open.**\n\n1. Both have a fix planned for January 8. Say so first.\n2. They asked for a two-year term in October. The contract ends on January 31.\n3. Their use is up by a third, so the larger plan fits them.",
  },
  {
    match: /open a library/i,
    title: "A library on our street",
    ask: [
      [
        "builder",
        "Find a place",
        "Which building on our street could hold a small library?",
        "The old shop on Elm Street is empty from May. It needs shelves and a ramp.",
      ],
      [
        "librarian",
        "Find the books",
        "How many books do we need to start, and who will lend some?",
        "Start with 800 books. The school will lend 300.",
      ],
      [
        "treasurer",
        "Find the money",
        "What would pay for a small library on our street?",
        "The city grant pays half. Apply by March 1.",
      ],
    ],
    answer:
      "**We can open in May.**\n\n1. Rent the old shop on Elm Street, and add shelves and a ramp.\n2. Start with 800 books. The school will lend 300.\n3. Apply for the city grant by March 1. It pays half.",
  },
  {
    match: /fix the email check/i,
    title: "Fix the email check",
    ask: [
      [
        "engineer",
        "Fix the email check",
        "Change the email check so that it accepts a plus sign.",
        "The email check now accepts a plus sign.",
      ],
    ],
    answer: "Engineer changed the email check. It now accepts a plus sign.",
  },
];
const FIX = {
  name: "file_write",
  input: {
    path: "signup/email.go",
    content:
      "// A plus sign is allowed before the @.\nvar local = regexp.MustCompile(`^[A-Za-z0-9._+-]+$`)\n",
  },
};
let seq = 0;
createServer(async (q, r) => {
  let raw = "";
  for await (const c of q) raw += c;
  const json = (v) => {
    r.writeHead(200, { "content-type": "application/json" });
    r.end(JSON.stringify(v));
  };
  if (q.url.includes("/models"))
    return json({
      data: [
        {
          type: "model",
          id: "claude-sonnet-5-5",
          display_name: "Example",
          created_at: "2026-01-01T00:00:00Z",
        },
      ],
      has_more: false,
    });
  if (q.url.includes("count_tokens")) return json({ input_tokens: 900 });
  const b = JSON.parse(raw || "{}"),
    m = b.messages ?? [],
    tools = (b.tools ?? []).map((t) => t.name),
    sys = text(b.system),
    all = m.map((x) => text(x.content)).join("\n");
  const back = m.some(
      (x) => Array.isArray(x.content) && x.content.some((c) => c.type === "tool_result"),
    ),
    role = /You are the (\w+) of this team/.exec(sys)?.[1];
  const job =
    JOBS.find((j) => j.match.test(all)) ??
    JOBS.find((j) => j.ask.some(([a, , brief]) => a === role && all.includes(brief))) ??
    JOBS[0];
  let blocks;
  if (
    role === "engineer" &&
    /accepts a plus sign/i.test(all) &&
    !back &&
    tools.includes("file_write")
  )
    blocks = [
      { type: "text", text: "This lets the sign-up form accept a plus sign." },
      { type: "tool_use", id: `toolu_${++seq}`, ...FIX },
    ];
  else if (role) {
    const mine =
      JOBS.flatMap((j) => j.ask).find(([a, , brief]) => a === role && all.includes(brief)) ??
      job.ask.find(([a]) => a === role);
    await nap(2000 + 1300 * job.ask.findIndex(([a]) => a === role));
    blocks = [{ type: "text", text: mine?.[3] ?? "Done." }];
  } else if (tools.includes("agent") && !back)
    blocks = job.ask.map(([agent, title, brief]) => ({
      type: "tool_use",
      id: `toolu_${++seq}`,
      name: "agent",
      input: { agent, title, brief },
    }));
  else if (tools.includes("agent")) blocks = [{ type: "text", text: job.answer }];
  else blocks = [{ type: "text", text: job.title }];
  const stop = blocks.at(-1).type === "tool_use" ? "tool_use" : "end_turn",
    msg = {
      id: `msg_${++seq}`,
      type: "message",
      role: "assistant",
      model: b.model,
      content: [],
      stop_reason: null,
      stop_sequence: null,
      usage: { input_tokens: 900, output_tokens: 1 },
    };
  if (!b.stream)
    return json({
      ...msg,
      content: blocks,
      stop_reason: stop,
      usage: { input_tokens: 900, output_tokens: 60 },
    });
  r.writeHead(200, { "content-type": "text/event-stream" });
  const s = (t, d) => r.write(`event: ${t}\ndata: ${JSON.stringify({ type: t, ...d })}\n\n`);
  s("message_start", { message: msg });
  for (const [index, c] of blocks.entries()) {
    if (c.type === "text") {
      s("content_block_start", { index, content_block: { type: "text", text: "" } });
      for (const w of c.text.split(/(?<= )/)) {
        s("content_block_delta", { index, delta: { type: "text_delta", text: w } });
        await nap(55);
      }
    } else {
      s("content_block_start", { index, content_block: { ...c, input: {} } });
      s("content_block_delta", {
        index,
        delta: { type: "input_json_delta", partial_json: JSON.stringify(c.input) },
      });
    }
    s("content_block_stop", { index });
  }
  s("message_delta", {
    delta: { stop_reason: stop, stop_sequence: null },
    usage: { output_tokens: 60 },
  });
  s("message_stop", {});
  r.end();
}).listen(8093, "127.0.0.1");
