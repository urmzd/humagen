// Records what a running fixture server answers (scripts/native/serve.mjs) in
// testdata/native, which the Swift and Kotlin tests read and
// TestNativeFixturesMatchTheSpec holds to api/openapi.yaml.
import { mkdirSync, writeFileSync } from "node:fs";

const base = process.env.HUMAGEN_URL ?? "http://127.0.0.1:8181";
const dir = new URL("../../testdata/native/", import.meta.url);
mkdirSync(dir, { recursive: true });
const read = async (path) => {
  const res = await fetch(base + path);
  if (!res.ok) throw new Error(`${path}: ${res.status}`);
  return res.json();
};
const keep = (name, value) => writeFileSync(new URL(name, dir), `${JSON.stringify(value, null, 2)}\n`);

// The name is the recorder's own, from their git settings.
const { suggested_name: _, ...me } = await read("/api/v1/me");
keep("me.json", me);
const page = await read("/api/v1/sessions?roots=true&mine=true");
keep("sessions.json", page);
for (const status of ["done", "failed", "waiting"])
  keep(`session-${status}.json`, await read(`/api/v1/sessions/${page.sessions.find((s) => s.status === status).id}`));
keep("alerts.json", await read("/api/v1/alerts?mine=true&state=open"));
keep("notifications.json", await read("/api/v1/me/notifications"));
keep("agents.json", await read("/api/v1/agents"));

// One answer, from the message that asks for it to its end.
const { id } = await fetch(`${base}/api/v1/sessions`, {
  method: "POST",
  headers: { "Content-Type": "application/json" },
  body: JSON.stringify({ text: "Did Dana see the email?", agent: "helper", fresh: true }),
}).then((res) => res.json());
const stream = await fetch(`${base}/api/v1/sessions/${id}/stream`);
let text = "";
for await (const chunk of stream.body) {
  text += Buffer.from(chunk).toString();
  // The last snapshot is the one that says its turns are over too.
  const last = text.split("\n\n").findLast((e) => e.includes("event: session"));
  if (JSON.parse(last?.split("data: ")[1] ?? "{}").messages?.at(-1).run?.status === "completed") break;
}
writeFileSync(new URL("stream.txt", dir), text);
