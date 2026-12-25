/**
 * A local Inbox with synthetic failures, to look at and press.
 *
 * It starts the built server and console on 127.0.0.1 with nothing kept, a
 * fake model beside it, and asks the entry agent for work that fails in known
 * ways. No live model, no database, no sign-in and no real alert is involved.
 *
 *   make build && pnpm --filter @humagen/console build
 *   node --experimental-strip-types scripts/screens/inbox-demo.ts
 *
 * PORT (8790), HUMAGEN_BIN and HUMAGEN_WEB choose the address and the builds.
 */
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { existsSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import type {
  AgentSession,
  Alert,
  ListAlertsResponse,
  SessionInput,
} from "../../packages/client/src/generated/types.ts";

const repo = resolve(dirname(fileURLToPath(import.meta.url)), "../..");
const bin = resolve(process.env.HUMAGEN_BIN ?? join(repo, "bin/humagenctl"));
const web = resolve(process.env.HUMAGEN_WEB ?? join(repo, "apps/console/dist"));
const port = Number(process.env.PORT ?? 8790);
const base = `http://127.0.0.1:${port}`;
const agent = "humagen";

/** What each ask makes the fake model do, and the name its session is given. */
const asks = {
  steps: { text: "Read every file in the archive folder.", title: "Archive folder summary" },
  refused: { text: "Compare the three vendor quotes.", title: "Vendor quote comparison" },
  tool: { text: "Check last night's deploy log.", title: "Deploy log check" },
  key: { text: "Draft the launch announcement.", title: "Launch announcement draft" },
  fine: { text: "List the open launch questions.", title: "Open launch questions" },
} as const;
type Ask = keyof typeof asks;

interface ModelRequest {
  messages: { role: string; content?: unknown }[];
  tools?: { function?: { name?: string } }[];
}

const said = (content: unknown): string =>
  typeof content === "string" ? content : JSON.stringify(content ?? "");

type Answer =
  | { status: number; message: string }
  | { delta: Record<string, unknown>; finish: "stop" | "tool_calls" };

const words = (content: string): Answer => ({
  delta: { role: "assistant", content },
  finish: "stop",
});
/** Calls a tool the agent really has, so the run's last step is a real one. */
const callTool = (request: ModelRequest, step: number): Answer => {
  const names = (request.tools ?? []).flatMap((t) => t.function?.name ?? []);
  const name = ["list_sessions", "list_agents", "search_sessions"].find((n) => names.includes(n));
  if (step === 0 && !name) console.error(`the agent has none of the demo's tools: ${names}`);
  return {
    delta: {
      role: "assistant",
      tool_calls: [
        {
          index: 0,
          id: `demo-${step}`,
          type: "function",
          function: { name: name ?? names[0] ?? "list_agents", arguments: "{}" },
        },
      ],
    },
    finish: "tool_calls",
  };
};

/** The fake model: the ask in the conversation says how it goes. */
function answer(request: ModelRequest): Answer {
  const text = request.messages.map((m) => said(m.content)).join("\n");
  const kind = (Object.keys(asks) as Ask[]).find((k) => text.includes(asks[k].text));
  if (!kind) return words("Done.");
  // A request with no tools names the session.
  const asked = request.messages.findLastIndex((m) => said(m.content).includes(asks[kind].text));
  const step = request.messages.slice(asked + 1).filter((m) => m.role === "assistant").length;
  if (!request.tools?.length && step === 0) return words(asks[kind].title);
  switch (kind) {
    case "steps":
      // Lists the folder until its steps run out, then says nothing.
      return request.tools?.length ? callTool(request, step) : words("");
    case "refused":
      return { status: 400, message: "This request is not supported by the fake model" };
    case "tool":
      return step === 0
        ? callTool(request, step)
        : { status: 400, message: "prompt is too long: 214000 tokens" };
    case "key":
      return { status: 401, message: "invalid x-api-key" };
    default:
      return words("Two are open: who owns the briefing, and the date.");
  }
}

function startModel(): Promise<string> {
  const server = createServer(async (req, res) => {
    const chunks: Buffer[] = [];
    for await (const chunk of req) chunks.push(Buffer.from(chunk));
    const out = answer(JSON.parse(Buffer.concat(chunks).toString() || '{"messages":[]}'));
    if ("status" in out) {
      res
        .writeHead(out.status, { "Content-Type": "application/json" })
        .end(JSON.stringify({ error: { message: out.message, type: "demo_error" } }));
      return;
    }
    const chunk = (delta: unknown, finish_reason?: string) =>
      `data: ${JSON.stringify({ id: "demo", object: "chat.completion.chunk", model: "demo", choices: [{ index: 0, delta, finish_reason }] })}\n\n`;
    res.writeHead(200, { "Content-Type": "text/event-stream" });
    res.end(`${chunk(out.delta)}${chunk({}, out.finish)}data: [DONE]\n\n`);
  });
  return new Promise((ok, fail) => {
    server.once("error", fail);
    server.listen(0, "127.0.0.1", () => {
      const at = server.address();
      assert.ok(at && typeof at === "object");
      ok(`http://127.0.0.1:${at.port}/v1`);
    });
  });
}

const sleep = (ms: number) => new Promise((ok) => setTimeout(ok, ms));

async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
  const r = await fetch(`${base}${path}`, {
    method,
    headers: { "content-type": "application/json", origin: base },
    ...(body === undefined ? {} : { body: JSON.stringify(body) }),
  });
  const text = await r.text();
  if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${text}`);
  return (text ? JSON.parse(text) : undefined) as T;
}

/** Asks an agent for work and waits until it ends. */
async function ask(kind: Ask, project = "Launch"): Promise<AgentSession> {
  const input: SessionInput = { agent, text: asks[kind].text, project, fresh: true };
  const started = await call<AgentSession>("POST", "/api/v1/sessions", input);
  for (let i = 0; i < 1200; i++) {
    const now = await call<AgentSession>("GET", `/api/v1/sessions/${started.id}`);
    if (now.status !== "working") return now;
    await sleep(100);
  }
  throw new Error(`${kind} did not end`);
}

async function seed(): Promise<void> {
  await call("POST", "/api/v1/projects", { name: "Launch", description: "The demo's work" });
  for (const kind of ["steps", "refused", "tool", "key", "steps", "fine"] as const) {
    const session = await ask(kind);
    console.log(`${session.status.padEnd(8)} ${session.id}  ${asks[kind].text}`);
  }
  const failures = async () =>
    (await call<ListAlertsResponse>("GET", "/api/v1/alerts?state=open&mine=false")).alerts.filter(
      (a: Alert) => !!a.run_id,
    );
  // Alerts are filed and labelled just after a run ends.
  for (let i = 0; i < 100; i++) {
    const open = await failures();
    if (open.length >= 5 && open.every((a) => a.triage)) break;
    await sleep(100);
  }
  // One is already done, so a related alert that has left the Open list shows too.
  const oldest = (await failures()).filter((a) => a.kind === "failure").at(-1);
  assert.ok(oldest, "the demo has failures");
  await call("PATCH", `/api/v1/alerts/${oldest.id}`, { state: "resolved" });
}

async function main(): Promise<void> {
  for (const [what, path] of [
    ["server", bin],
    ["console", join(web, "index.html")],
  ])
    if (!existsSync(path as string))
      throw new Error(`No built ${what} at ${path}. Build it first (see the top of this file).`);
  const model = await startModel();
  const dir = mkdtempSync(join(tmpdir(), "humagen-inbox-demo-"));
  const spec = join(dir, "demo.yaml");
  const provider = (name: string) => `    - name: ${name}
      kind: openai
      builtin_model: demo
      model_capabilities: {demo: [streaming, tools, structured_output]}
      openai: {base_url: "${model}", key: {ref: env:HUMAGEN_DEMO_KEY}}
`;
  writeFileSync(
    spec,
    `api_version: humagen/v1\nkind: Platform\nmetadata: {name: default}\nspec:\n  models:\n${provider("anthropic")}`,
  );
  // UTC, as a deployment runs: the server writes some alert times in its own zone.
  const env: NodeJS.ProcessEnv = { ...process.env, TZ: "UTC", HUMAGEN_DEMO_KEY: "demo-only" };
  // A real model key, or a database, would make this something other than a demo.
  for (const k of Object.keys(env)) if (/_API_KEY$|^DATABASE_URL$|POSTGRES/.test(k)) delete env[k];
  const server = spawn(
    bin,
    [
      "serve",
      "-f",
      spec,
      "-auth=dev",
      "-preinstall-builtins",
      "-state=memory",
      "-storage=memory",
      `-addr=127.0.0.1:${port}`,
      `-web=${web}`,
      "-sandbox=unisolated",
    ],
    { cwd: dir, env, stdio: ["ignore", "pipe", "pipe"] },
  );
  let log = "";
  for (const out of [server.stdout, server.stderr])
    out.on("data", (d: Buffer) => {
      log = `${log}${d}`.slice(-20_000);
    });
  const stop = () => {
    server.kill();
    rmSync(dir, { recursive: true, force: true });
    process.exit(0);
  };
  process.once("SIGINT", stop);
  process.once("SIGTERM", stop);
  try {
    for (let i = 0; ; i++) {
      if (server.exitCode !== null || i > 200) throw new Error("the server did not start");
      if (
        await fetch(`${base}/api/me`).then(
          (r) => r.ok,
          () => false,
        )
      )
        break;
      await sleep(100);
    }
    await seed();
  } catch (error) {
    console.error(log);
    server.kill();
    rmSync(dir, { recursive: true, force: true });
    throw error;
  }
  console.log(`\nInbox demo: ${base}/alerts  (Ctrl+C stops it; nothing is kept)`);
}

await main();
