// A local server for the native apps: bin/humagenctl with state in memory, and
// a model that answers from this file, so an app can be run, tested and
// captured with no model key and no network.
//
//   node scripts/native/serve.mjs            # nobody signs in
//   node scripts/native/serve.mjs --sign-in  # people sign in at a local provider
//
// PORT moves it from 8181. See docs/guides/native-apps.md.
import { spawn } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { setTimeout as sleep } from "node:timers/promises";
import { fileURLToPath } from "node:url";

const root = join(dirname(fileURLToPath(import.meta.url)), "../..");
const signIn = process.argv.includes("--sign-in");
const port = Number(process.env.PORT ?? 8181);
const base = `http://127.0.0.1:${port}`;

const ANSWER = `The launch is on track. Three things are left:

1. **Pricing page**: copy is final, the table needs its annual prices.
2. **Status page**: live, with alerts going to the on-call channel.
3. **Email**: waiting on Dana to approve the last draft.

Run \`make release\` once the prices are in.`;

/** A short name for a conversation, when the server asks for one. */
const title = (text) =>
  /release note/i.test(text)
    ? "Release note for 2.4"
    : /email/i.test(text)
      ? "Launch email"
      : /cannot/i.test(text)
        ? "Refused question"
        : "Launch status";

/** What the model says to a request, by the last thing it was told. */
function reply(messages) {
  const last = messages.at(-1);
  const asked = messages.findLast((m) => m.role === "user");
  const text = typeof asked?.content === "string" ? asked.content : JSON.stringify(asked?.content);
  if (messages[0]?.role === "system" && /\btitle\b/i.test(messages[0].content)) return { text: title(text) };
  if (last?.role === "tool") return { text: "Done. I saved the release note to `release-note.md`." };
  if (/release note/i.test(text))
    return {
      call: {
        name: "file_write",
        arguments: JSON.stringify({
          path: "release-note.md",
          content: "# Version 2.4\n\nAnnual plans, a status page and faster search.\n",
        }),
      },
    };
  if (/cannot be answered/i.test(text)) return { fail: true };
  if (/email/i.test(text)) return { text: "Dana approved the last draft this morning.", wait: 25 };
  if (/take your time/i.test(text)) return { text: `${ANSWER}\n\n${ANSWER}`, wait: 400 };
  return { text: ANSWER, wait: 25 };
}

const model = createServer(async (req, res) => {
  const chunks = [];
  for await (const c of req) chunks.push(c);
  if (!req.url?.endsWith("/chat/completions")) {
    res.writeHead(200, { "Content-Type": "application/json" }).end('{"object":"list","data":[]}');
    return;
  }
  const said = reply(JSON.parse(Buffer.concat(chunks).toString()).messages);
  if (said.fail) {
    res.writeHead(400, { "Content-Type": "application/json" });
    res.end('{"error":{"message":"The model refused this request.","type":"invalid_request_error"}}');
    return;
  }
  res.writeHead(200, { "Content-Type": "text/event-stream" });
  const send = (delta, finish_reason = null) =>
    res.write(
      `data: ${JSON.stringify({ id: "native", object: "chat.completion.chunk", model: "native", choices: [{ index: 0, delta, finish_reason }] })}\n\n`,
    );
  if (said.call) {
    send({
      role: "assistant",
      tool_calls: [{ index: 0, id: "call_note", type: "function", function: said.call }],
    });
    send({}, "tool_calls");
  } else {
    for (const word of said.text.match(/\S+\s*/g)) {
      if (res.destroyed) return;
      send({ content: word });
      if (said.wait) await sleep(said.wait);
    }
    send({}, "stop");
  }
  res.end("data: [DONE]\n\n");
});
await new Promise((done) => model.listen(0, "127.0.0.1", done));

const provider = (name) => `    - name: ${name}
      kind: openai
      builtin_model: native
      model_capabilities: {native: [streaming, tools, structured_output]}
      openai: {base_url: "http://127.0.0.1:${model.address().port}/v1", key: {ref: env:HUMAGEN_NATIVE_MODEL_KEY}}`;
const dir = mkdtempSync(join(tmpdir(), "humagen-native-"));
const agent = (name, description, more = "") => `    - spec:
        name: ${name}
        description: ${description}
        provider: native
        model: native
        system_prompt: Answer briefly.
${more}`;
writeFileSync(
  join(dir, "humagen.yaml"),
  `api_version: humagen/v1
kind: Platform
metadata:
  name: default
  display_name: Humagen
spec:
  models:
${provider("native")}
      # The platform's own agents name anthropic first; here it is the same model.
${provider("anthropic")}
  agents:
${agent("helper", "Answers questions about the launch")}${agent(
    "writer",
    "Writes release notes, and asks before it saves one",
    `        tools: [file_write, file_read]
        approvals: [file_write]
        self_approval: true
`,
  )}`,
);

const env = { ...process.env, HUMAGEN_NATIVE_MODEL_KEY: "native-fixture-only" };
for (const k of Object.keys(env)) if (/_API_KEY$/.test(k)) delete env[k];
const server = spawn(
  join(root, "bin/humagenctl"),
  [
    "serve",
    ...["-f", join(dir, "humagen.yaml"), "-seed", "-state=memory", "-storage=memory"],
    ...["-sandbox=unisolated", `-addr=127.0.0.1:${port}`],
    // Two apps' tests write at once as one person.
    ...["-room-max-messages-per-person=1000", "-room-max-messages-per-project=1000"],
    ...(signIn
      ? ["-auth=mock", `-mock-idp-addr=127.0.0.1:${port + 1}`, `-public-url=${base}`]
      : ["-auth=dev"]),
  ],
  { cwd: dir, env, stdio: ["ignore", "inherit", "inherit"] },
);
const stop = () => {
  server.kill();
  model.close();
  rmSync(dir, { recursive: true, force: true });
};
process.on("SIGINT", stop);
process.on("SIGTERM", stop);
// What goes wrong while seeding ends the server too.
process.on("uncaughtException", (error) => {
  console.error(error);
  server.kill();
});
server.on("exit", (code) => {
  stop();
  process.exit(code ?? 0);
});

async function call(method, path, body) {
  const res = await fetch(base + path, {
    method,
    headers: { "Content-Type": "application/json" },
    body: body && JSON.stringify(body),
  });
  const text = await res.text();
  if (!res.ok) throw new Error(`${method} ${path}: ${res.status} ${text}`);
  return text ? JSON.parse(text) : undefined;
}

for (let i = 0; i < 100; i++) {
  if (await fetch(`${base}/healthz`).then((r) => r.ok, () => false)) break;
  await sleep(200);
}

// With people signing in, each starts with nothing: what this seeds is the
// development admin's.
if (!signIn) {
  const settled = async (text, name, want, uploads) => {
    let s = await call("POST", "/api/v1/sessions", { text, agent: name, fresh: true, uploads });
    for (let i = 0; i < 100 && s.status !== want; i++) {
      await sleep(100);
      s = await call("GET", `/api/v1/sessions/${s.id}`);
    }
    if (s.status !== want) throw new Error(`"${text}" is ${s.status}, not ${want}`);
    return s;
  };
  const answered = await settled("Where are we with the launch?", "helper", "done");
  await settled("A question that cannot be answered", "helper", "failed");
  await settled("Write the release note for version 2.4", "writer", "waiting");
  const files = [
    { name: "launch.png", data: readFileSync(join(root, "showcase/ui-approval.png")).toString("base64") },
    { name: "prices.csv", data: Buffer.from("plan,monthly,annual\nTeam,20,\nCompany,45,\n").toString("base64") },
  ];
  await settled("Does the email match these?", "helper", "done", files);
  await call("POST", `/api/v1/sessions/${answered.id}/alerts`, {
    title: "Annual prices are missing",
    body: "The pricing page goes live tomorrow without them.",
    priority: "urgent",
    message: answered.messages.find((m) => m.run).id,
  });
}
console.log(`native: ready at ${base}`);
