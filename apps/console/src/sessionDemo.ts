import type { AgentSession, Note } from "../../../packages/client/src/generated/types.ts";
import type { Run } from "./adapter.ts";
import type { BackgroundTask } from "./api.ts";
import { view } from "./projects.fixtures.ts";

/**
 * A session kept in the page, for the session gallery: its messages, its
 * agents at work, its notes and its instructions are invented here, and every
 * request the console makes is answered here. Nothing reaches a server. It
 * stands in for `fetch` and `EventSource`, so what is drawn is the console's
 * own session view and not a copy of it.
 */

export const SESSION = "s_demo";
export const ME = "ana";
const now = () => new Date().toISOString();
const ago = (minutes: number) => new Date(Date.now() - minutes * 60_000).toISOString();

type Message = AgentSession["messages"][number];

const words =
  "The checkout service retries a payment when the provider answers late, and each retry holds its own connection until the first one returns. Under a normal load that is invisible. During the launch window it fills the pool, so new carts wait for a connection that a finished payment still holds. ".split(
    " ",
  );
const prose = (n: number) =>
  Array.from({ length: n }, (_, i) => words[i % words.length])
    .join(" ")
    .replace(/\. (?=The checkout)/g, ".\n\n");

function person(id: string, by: string, name: string, text: string, at: string): Message {
  return {
    id,
    message: {
      id,
      thread: SESSION,
      by,
      name,
      text,
      mentions: [...text.matchAll(/@([a-z]+)/g)].map((m) => ({ kind: "agent", name: m[1] })),
      via: "console",
      at,
    },
  } as unknown as Message;
}

function answer(
  id: string,
  agent: string,
  message: string,
  over: Partial<Run>,
  at: string,
): Message {
  return {
    id,
    run: {
      id,
      root: id,
      tenant: "demo",
      agent,
      rev: 1,
      origin: "api",
      text: "",
      message,
      depth: 0,
      thread: SESSION,
      lease: 0,
      granted: 0,
      calls: 0,
      status: "completed",
      created_at: at,
      updated_at: at,
      actor: { id: ME, user: ME },
      ...over,
    },
  } as unknown as Message;
}

function history(): Message[] {
  return [
    person("m1", ME, "Ana", "Why did checkout slow down at launch?", ago(64)),
    answer(
      "r1",
      "humagen",
      "m1",
      {
        answer: `${prose(90)}\n\nThe fix is to release the first connection before a retry starts.`,
      },
      ago(62),
    ),
    person("m2", "dana", "Dana", "Did it affect refunds too?", ago(51)),
    answer(
      "r2",
      "humagen",
      "m2",
      { answer: `No. Refunds use their own pool.\n\n${prose(70)}` },
      ago(50),
    ),
    person("m3", ME, "Ana", "What would you change first?", ago(33)),
    answer(
      "r3",
      "humagen",
      "m3",
      {
        answer:
          "Three things, in this order:\n\n1. Release the connection before a retry.\n2. Cap retries at two.\n3. Alert when the pool is 80% full.\n\n" +
          prose(110),
      },
      ago(31),
    ),
    person("m4", ME, "Ana", "Write that up for the team.", ago(12)),
    answer("r4", "humagen", "m4", { answer: `Here is the write-up.\n\n${prose(120)}` }, ago(10)),
  ];
}

const note = (id: string, text: string, over: Partial<Note> = {}): Note => ({
  id,
  text,
  source: "person",
  status: "approved",
  kind: "fact",
  by: ME,
  by_name: "Ana",
  at: ago(60 * 24 * 3),
  ...over,
});

const notes = {
  session: [
    note("n1", "Use the staging payment keys in this session.", { kind: "decision", at: ago(40) }),
    note("n2", "The write-up goes to the payments team, not to everyone.", {
      status: "pending",
      source: "consolidated",
      by_name: "Housekeeper",
      kind: "preference",
      at: ago(9),
    }),
  ],
  agent: [
    note("n3", "Name the service and the time window when you report an incident.", {
      kind: "preference",
      uses: 14,
      last_used_at: ago(10),
    }),
    note("n4", "The payments dashboard was moved to the new workspace.", {
      expires_at: ago(60 * 24),
    }),
  ],
  project: [
    note("n5", "Launch traffic peaks between 09:00 and 11:00 UTC.", {
      uses: 5,
      last_used_at: ago(62),
    }),
    note("n6", "Checkout and refunds use separate connection pools.", {
      by_name: "Dana",
      edited_by: "Ana",
      edited_at: ago(60 * 20),
      source_name: "Incident review",
    }),
  ],
  workspace: [
    note("n7", "Releases stop from 20 December to 2 January.", {
      kind: "decision",
      expires_at: new Date(Date.now() + 9 * 86_400_000).toISOString(),
    }),
  ],
  person: [note("n8", "Prefers a short summary first, then the detail.", { kind: "preference" })],
};

const root = view("~", { title: "Acme" });
const launch = view("Launch", { parent: root, title: "Launch" });
export const projects = [root, launch];

const instructions = [
  ["platform_instructions", "1", "Humagen's own rules."],
  [
    "workspace_instructions",
    "",
    "Write for someone who was not in the room. Say what you checked and what you did not.",
  ],
  [
    "project_instructions",
    "Launch",
    "The launch is on 12 January. Treat payment data as sensitive: name a customer only by their id.\n\nLink the dashboard when you quote a number.",
  ],
  [
    "agent_instructions",
    "humagen",
    "You coordinate the work in a session. Bring in a specialist when the question is theirs, and answer in one voice.",
  ],
].map(([kind, from, text]) => ({
  kind,
  from,
  text,
  budget: 8000,
  used: text?.length ?? 0,
  omitted: 0,
  preview_omitted: 0,
  sent: true,
  unit: "characters",
}));

const tasks: BackgroundTask[] = [
  {
    id: "bg1",
    kind: "watch",
    text: "Tell me when the payments build passes",
    how: "Read the build's status.",
    state: "active",
    agent: "scout",
    every: "15m0s",
    until: new Date(Date.now() + 6 * 3600_000).toISOString(),
    next: new Date(Date.now() + 8 * 60_000).toISOString(),
    working: false,
    runs: 3,
    limit: 96,
    session: SESSION,
    created_at: ago(50),
  },
  {
    id: "bg2",
    kind: "task",
    text: "Find every caller of the retry helper",
    state: "active",
    agent: "reviewer",
    until: new Date(Date.now() + 20 * 3600_000).toISOString(),
    working: true,
    latest_run: "bgrun-parked",
    runs: 1,
    limit: 1,
    session: SESSION,
    thread: "s_task",
    created_at: ago(14),
  },
  {
    id: "bg3",
    kind: "goal",
    text: "Get the retry tests to pass",
    how: "The payments test suite passes.",
    state: "active",
    agent: "scribe",
    until: new Date(Date.now() + 3 * 3600_000).toISOString(),
    working: true,
    latest_run: "bgrun-working",
    runs: 2,
    limit: 10,
    session: SESSION,
    created_at: ago(25),
  },
  {
    id: "bg4",
    kind: "task",
    text: "Compare last year's launch",
    state: "failed",
    agent: "scout",
    until: ago(1),
    working: false,
    runs: 1,
    limit: 1,
    session: SESSION,
    result: "The report for last year could not be read.",
    created_at: ago(120),
    ended_at: ago(90),
  },
];

let messages = history();
let seq = 0;
const listening = new Set<(type: string, data: unknown) => void>();
const timers = new Set<ReturnType<typeof setTimeout>>();
const journals = new Map<string, unknown[]>();

export function session(): AgentSession {
  return {
    id: SESSION,
    agent: "humagen",
    status: "running",
    messages,
    children: [],
    links: [],
    next: "",
    coordinator: { agent: "humagen", from: "entry" },
    can_write: true,
    parent: "",
    image: "default",
    thread: {
      id: SESSION,
      title: "Checkout slowdown at launch",
      project: "Launch",
      channel: "general",
      visibility: "shared",
      participants: [
        { kind: "person", name: ME, owner: true, at: ago(64) },
        { kind: "person", name: "dana", at: ago(51) },
        ...["humagen", "scout", "reviewer", "scribe"].map((name) => ({
          kind: "agent",
          name,
          at: ago(64),
        })),
      ],
      version: 1,
      created_by: ME,
      created_at: ago(64),
      updated_at: now(),
      session: { id: SESSION, agent: "humagen", parent: "", image: "default" },
    },
  } as unknown as AgentSession;
}

const tell = (type: string, data: unknown) => {
  for (const hear of [...listening]) hear(type, data);
};
const changed = () => tell("session", session());

function event(run: string, agent: string, type: string, data: unknown) {
  seq++;
  const e = {
    id: `e${seq}`,
    source: "demo",
    type,
    channel: "demo",
    time: now(),
    hops: 0,
    tenant: "demo",
    run,
    seq,
    agent,
    version: "1.0.0",
    data,
  };
  journals.set(run, [...(journals.get(run) ?? []), e]);
  tell("run", e);
}

const later = (ms: number, act: () => void) => {
  const t = setTimeout(() => {
    timers.delete(t);
    act();
  }, ms);
  timers.add(t);
};
const patch = (id: string, over: Partial<Run>) => {
  messages = messages.map((m) =>
    m.run?.id === id ? ({ ...m, run: { ...m.run, ...over, updated_at: now() } } as Message) : m,
  );
  changed();
};
const isLive = (id: string) =>
  messages.some((m) => m.run?.id === id && ["running", "parked"].includes(m.run.status));

/** One agent's answer, said a few words at a time, then ended. */
function speak(id: string, agent: string, text: string, everyMs: number, end: Partial<Run> = {}) {
  event(id, agent, "run.started.v1", { attempt: 1 });
  const parts = text.split(/(?<=\s)/);
  let at = 0;
  const say = () => {
    if (!isLive(id)) return;
    if (at >= parts.length) return patch(id, { status: "completed", answer: text, ...end });
    event(id, agent, "run.delta.text.v1", { text: parts.slice(at, at + 3).join("") });
    at += 3;
    later(everyMs, say);
  };
  later(everyMs, say);
}

let round = 0;
const add = (...more: Message[]) => {
  messages = [...messages, ...more];
  changed();
};

/**
 * Three people's questions, answered by three agents at once. The one asked
 * first ends last, so an answer ends above others that were already read.
 */
export function several() {
  const n = ++round;
  const at = now();
  add(
    person(`d${n}`, "dana", "Dana", "@scout how full was the pool, hour by hour?", at),
    answer(`scout${n}`, "scout", `d${n}`, { status: "running" }, at),
    person(`b${n}`, "ben", "Ben", "@reviewer is the retry change safe to merge?", at),
    answer(`reviewer${n}`, "reviewer", `b${n}`, { status: "running" }, at),
    person(`e${n}`, "dana", "Dana", "@scribe draft the note for support", at),
    answer(`scribe${n}`, "scribe", `e${n}`, { status: "running" }, at),
  );
  speak(`reviewer${n}`, "reviewer", `Yes, with one change. ${prose(45)}`, 90);
  speak(`scribe${n}`, "scribe", `Draft for support:\n\n${prose(60)}`, 110);
  speak(`scout${n}`, "scout", `Between 09:00 and 11:00 it was full. ${prose(150)}`, 120);
}

/** The coordinator needs a yes before it goes on. */
export function asks() {
  const n = ++round;
  const id = `ask${n}`;
  const at = now();
  add(
    person(`q${n}`, "dana", "Dana", "Send the note to support.", at),
    answer(
      id,
      "humagen",
      `q${n}`,
      {
        status: "parked",
        answer: "The note is ready.",
        question: {
          id: `send${n}`,
          kind: "approval",
          prompt: "Send the note to the support channel?",
          tool: {
            name: "slack_post",
            arguments: { channel: "#support", text: "Checkout is back to normal." },
          },
        },
      } as unknown as Partial<Run>,
      at,
    ),
  );
}

/** One agent that fails. */
export function fails() {
  const n = ++round;
  const id = `fail${n}`;
  add(
    person(`f${n}`, "ben", "Ben", "@scout read last year's report", now()),
    answer(id, "scout", `f${n}`, { status: "running" }, now()),
  );
  later(900, () =>
    patch(id, { status: "failed", error: "The report could not be read: the file is missing." }),
  );
}

export function reset() {
  for (const t of timers) clearTimeout(t);
  timers.clear();
  messages = history();
  journals.clear();
  tell("session-reset", session());
}

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });

const folder = (id: string, scope: string, owner: string, can_write: boolean) => ({
  id,
  scope,
  owner,
  title: owner || scope,
  notes: 0,
  pending: 0,
  can_write,
  can_propose: can_write,
  can_promote: false,
  management: "manual",
  can_chat: false,
  chat_project: "",
});

type NoteList = keyof typeof notes;
const listOf = (path: string): NoteList | undefined =>
  path.startsWith(`/api/v1/sessions/${SESSION}/memory`)
    ? "session"
    : path.startsWith("/api/v1/agents/humagen/memory")
      ? "agent"
      : path.startsWith("/api/v1/me/memory")
        ? "person"
        : path.startsWith("/api/v1/projects/Launch/memory")
          ? "project"
          : /^\/api\/v1\/projects\/~\/memory/.test(path)
            ? "workspace"
            : undefined;

/** A note's own routes: read, correct, keep and delete, as each scope has them. */
function noteRoute(method: string, path: string, body: { text?: string; ids?: string[] }) {
  const at = listOf(path);
  if (!at || path.endsWith("/settings") || path.endsWith("/memory-use")) return undefined;
  const id = path.split("/memory/")[1];
  if (method === "GET")
    return json({ notes: notes[at], ...(at === "session" ? { can_write: true } : {}) });
  if (id === "approve") {
    notes[at] = notes[at].map((n) => (body.ids?.includes(n.id) ? { ...n, status: "approved" } : n));
    return json({ approved: 1 });
  }
  if (method === "DELETE") {
    notes[at] = notes[at].filter((n) => n.id !== id);
    return new Response(null, { status: 204 });
  }
  if (method === "PUT" && at !== "session") {
    notes[at] = notes[at].map((n) =>
      n.id === id ? { ...n, text: body.text ?? n.text, edited_by: "Ana", edited_at: now() } : n,
    );
    return json(notes[at].find((n) => n.id === id));
  }
  if (method === "POST") {
    const added = note(`new${++seq}`, body.text ?? "", { at: now() });
    notes[at] = [...notes[at], added];
    return json(added);
  }
  return undefined;
}

function answerTo(method: string, url: URL, body: Record<string, unknown>): Response {
  const path = decodeURIComponent(url.pathname);
  const noted = noteRoute(method, path, body);
  if (noted) return noted;
  const run = /^\/api\/v1\/runs\/([^/]+)(\/.*)?$/.exec(path);
  if (run) {
    const [, id = "", rest = ""] = run;
    if (rest === "/events") return json({ events: journals.get(id) ?? [], complete: true });
    if (rest === "/tree") return json({ runs: [] });
    if (rest === "/stop") patch(id, { status: "stopped" });
    if (rest.startsWith("/questions/")) {
      patch(id, { status: "running", question: undefined } as Partial<Run>);
      later(1200, () =>
        patch(id, { status: "completed", answer: "The note is ready.\n\nSent to #support." }),
      );
    }
    if (id === "bgrun-parked") return json({ id, agent: "reviewer", status: "parked" });
    if (id === "bgrun-working") return json({ id, agent: "scribe", status: "running" });
    const found = messages.find((m) => m.run?.id === id)?.run;
    return found ? json(found) : json({ error: "not found" }, 404);
  }
  const s = `/api/v1/sessions/${SESSION}`;
  switch (`${method} ${path}`) {
    case `GET ${s}`:
      return json(session());
    case `POST ${s}/stop`:
      for (const m of messages)
        if (m.run && isLive(m.run.id)) patch(m.run.id, { status: "stopped" });
      return json({});
    case `POST ${s}/messages`: {
      const id = `me${++round}`;
      const reply = `re${round}`;
      add(
        person(id, ME, "Ana", String(body.text ?? ""), now()),
        answer(reply, "humagen", id, { status: "running" }, now()),
      );
      speak(reply, "humagen", `On it. ${prose(40)}`, 90);
      return json({ ...session(), posted: { message: { id }, rule: "default" } });
    }
    case `GET ${s}/sandboxes`:
      return json({
        session: { isolated: true, files: 4, bytes: 18_200, writable: true, commands: false },
        runs: [],
      });
    case `GET ${s}/usage`: {
      const usage = { model_calls: 6, prompt_tokens: 48_200, completion_tokens: 3_900 };
      return json({
        usage,
        agents: [{ agent: "humagen", usage }],
        context: { agent: "humagen", model: "demo", tokens: 48_200, window: 200_000 },
        truncated: false,
      });
    }
    case `GET ${s}/memory-use`:
      return json({
        isolated: true,
        conversation: [
          { kind: "project", project: "", dir: "/workspace", head: 1, files: 1 },
          { kind: "project", project: "Launch", dir: "/project", head: 4, files: 2 },
          { kind: "agent", agent: "humagen", dir: "/agent", head: 2, files: 2 },
          { kind: "person", self: true, dir: "/me", head: 1, files: 1 },
        ],
        session: [],
        runs: [],
        hidden: 1,
        more: false,
      });
    case "GET /api/v1/library/memory":
      return json({
        folders: [
          folder("personal", "personal", "", true),
          folder("workspace", "workspace", "", false),
          folder("project:Launch", "project", "Launch", true),
          folder("agent:humagen", "agent", "humagen", true),
        ],
      });
    case "GET /api/v1/agents/humagen/memory/settings":
      return json({ on: true, writer: "" });
    case "GET /api/v1/projects/Launch/context":
      return json({ layers: instructions });
    case "GET /api/v1/projects/Launch/agents":
      return json({
        version: 1,
        available: { all: true, names: [] },
        homes: [],
        default_resolved: null,
      });
    case "GET /api/v1/preferences":
      return json({
        display_name: "Ana",
        theme: "light",
        accent: "purple",
        pinned: [],
        muted: [],
        muted_suggestions: [],
        personal: {
          briefing: "Start with the answer. Keep it under ten lines unless I ask for more.",
          remember: true,
          use_personal_memory_in_projects: false,
          notifications: {},
          quiet_start: "",
          quiet_end: "",
          timezone: "UTC",
        },
      });
    case "GET /api/v1/me/background":
      return json({ items: tasks });
    case "GET /api/v1/marks":
      return json({ archived: [], read: {}, tips: [] });
    case "GET /api/v1/people":
      return json({ people: [], next: null });
    case "GET /api/v1/me/credentials":
      return json({ providers: [], values: false, references: [] });
  }
  const stop = /^POST \/api\/v1\/me\/background\/([^/]+)\/stop$/.exec(`${method} ${path}`);
  if (stop) {
    const task = tasks.find((t) => t.id === stop[1]);
    if (task) Object.assign(task, { state: "stopped", working: false, ended_at: now() });
    return json(task);
  }
  return json({ error: "Not part of the demo." }, 404);
}

/** Answers every request in the page. Call it before anything is drawn. */
export function standIn() {
  const real = window.fetch.bind(window);
  window.fetch = async (input, init) => {
    const url = new URL(
      input instanceof Request ? input.url : input.toString(),
      window.location.href,
    );
    if (!/^\/(api|auth)\//.test(url.pathname)) return real(input, init);
    const body = typeof init?.body === "string" ? JSON.parse(init.body) : {};
    return answerTo((init?.method ?? "GET").toUpperCase(), url, body);
  };
  class DemoSource extends EventTarget {
    onopen: (() => void) | null = null;
    onerror: (() => void) | null = null;
    onmessage: ((m: MessageEvent) => void) | null = null;
    readyState = 1;
    private hear?: (type: string, data: unknown) => void;
    constructor(url: string) {
      super();
      if (!url.includes(`/sessions/${SESSION}/stream`)) return;
      this.hear = (type, data) =>
        this.dispatchEvent(new MessageEvent(type, { data: JSON.stringify(data) }));
      listening.add(this.hear);
      setTimeout(() => {
        this.onopen?.();
        this.hear?.("session", session());
      });
    }
    close() {
      this.readyState = 2;
      if (this.hear) listening.delete(this.hear);
    }
  }
  (window as unknown as { EventSource: unknown }).EventSource = DemoSource;
}
