import { AgentOrb, type OrbState, orbLabel, useQueue } from "@humagen/web";
import { StrictMode, useEffect, useRef, useState } from "react";
import { createRoot } from "react-dom/client";
import "@humagen/renderweb/fonts.css";
import "./styles.css";
import { sampleTrees } from "./activity.fixtures.ts";
import { setEntryAgent } from "./branding.ts";
import { Composer } from "./Composer.tsx";
import { InboxPage } from "./InboxPage.tsx";
import { LimitsPanel } from "./Limits.tsx";
import { overLimit, parentBound, sessionBound, unlimited } from "./limits.fixtures.ts";
import { memoryTransport } from "./mail.fixtures.ts";
import { ResponseGallery, SessionPanelGallery } from "./ResponseGallery.tsx";
import { RunItem } from "./RunItem.tsx";
import { SessionGauge } from "./SessionGauge.tsx";
import { Storage, StorageUsed, StoredList } from "./Storage.tsx";
import { memoryStorage, sampleUse } from "./storage.fixtures.ts";
import { counted, LimitField, type Period, PolicyBadge, UsageMeter } from "./UsageMeter.tsx";
import { AgentMark, Segmented, Stroke, type StrokeState, setAgentHues } from "./ui.tsx";

/**
 * Every state of the console's own primitives, drawn from props alone. Open
 * /gallery.html on the dev server; add `?brand=own` for a workspace with a logo
 * of its own. Rendering calls nothing on the platform, so it is also what a
 * browser test can load. It is not part of the built console.
 */
const states: StrokeState[] = ["idle", "working", "waiting", "failed", "done"];
const agents = ["lead", "oncall", "releaser", "helper", "billing", "triage"];
// The page calls nothing, so the hues the server would give are given here.
setAgentHues(Object.fromEntries(agents.map((a, i) => [a, (25 + i * 58) % 360])));
// The default agent, as the workspace's branding names it. `?brand=own`
// draws the page as a workspace with a logo of its own (a made-up one).
setAgentHues({ humagen: 255 });
const ownLogo =
  "data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 32 32'%3E%3Ccircle cx='16' cy='16' r='13' fill='%2300a37a'/%3E%3Cpath d='M10 21 16 9l6 12z' fill='white'/%3E%3C/svg%3E";
setEntryAgent(
  "humagen",
  "Humagen",
  new URLSearchParams(window.location.search).get("brand") === "own" ? { src: ownLogo } : undefined,
);
const orbStates: OrbState[] = [
  "idle",
  "thinking",
  "searching",
  "calling",
  "delegating",
  "composing",
  "waiting",
  "done",
  "error",
  "stopped",
];
const M = 1_000_000;
// One inbox for the page's life, so what is resolved in it stays resolved.
const inbox = memoryTransport();
const trees = sampleTrees();
const files = memoryStorage();

function Section({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <section className="flex flex-col gap-4">
      <h2 className="humagen-display text-aui-lg font-semibold text-aui-fg">{title}</h2>
      {children}
    </section>
  );
}

/** The composer at rest, or with a reply in flight (Send starts one; Stop ends it). */
function ComposerSample({ working }: { working: boolean }) {
  const queue = useQueue({ onStart: () => {}, onInterrupt: () => queue.turnEnded("stopped") });
  const begun = useRef(false);
  useEffect(() => {
    if (!working || begun.current) return;
    begun.current = true;
    queue.adopt("A reply in flight");
  }, [working, queue]);
  return (
    <div className="w-full max-w-xl">
      <Composer placeholder="Message" queue={queue} />
    </div>
  );
}

function Gallery() {
  const [theme, setTheme] = useState<"dark" | "light">("dark");
  const [limit, setLimit] = useState<number | null>(null);
  const [period, setPeriod] = useState<Period>("month");
  const [run, setRun] = useState<string | null>(null);
  document.documentElement.dataset.theme = theme;

  return (
    <main className="flex max-w-[68rem] flex-col gap-10 px-5 py-8 md:px-10">
      <header className="flex items-end justify-between gap-4">
        <h1 className="humagen-display text-[1.875rem] leading-[1.15] font-semibold text-aui-fg">
          Console primitives
        </h1>
        <Segmented
          label="Theme"
          value={theme}
          options={[
            { id: "dark", label: "Dark" },
            { id: "light", label: "Light" },
          ]}
          onChange={setTheme}
        />
      </header>

      <Section title="Agent marks: activity within the row">
        <div
          id="agent-marks"
          data-testid="gallery-agent-marks"
          className="grid grid-cols-2 gap-4 sm:grid-cols-5"
        >
          {orbStates.map((state) => (
            <div key={state} className="flex flex-col gap-2">
              <span className="text-aui-xs text-aui-muted">{orbLabel[state]}</span>
              {[12, 14, 16, 18, 24, 32].map((size) => (
                <div
                  key={size}
                  data-mark-size={size}
                  className="flex items-center gap-2 overflow-hidden text-aui-xs"
                  style={{ height: size }}
                >
                  <AgentMark name="oncall" size={size} state={state} />
                  <span>oncall | {size}px</span>
                </div>
              ))}
            </div>
          ))}
        </div>
      </Section>

      <Section title="The default agent, and the mark where no mascot is drawn">
        <div
          id="default-agent"
          data-testid="gallery-default-agent"
          className="grid grid-cols-2 gap-4 sm:grid-cols-5"
        >
          {orbStates.map((state) => (
            <div key={state} className="flex flex-col gap-2">
              <span className="text-aui-xs text-aui-muted">{orbLabel[state]}</span>
              {[12, 14, 16, 18, 24, 28, 32, 48].map((size) => (
                <div
                  key={size}
                  data-mark-size={size}
                  className="flex items-center gap-2 overflow-hidden text-aui-xs"
                  style={{ height: size }}
                >
                  {/* Asked to hop, so the idle column shows the hop; a mark not asked is still. */}
                  <AgentMark name="humagen" size={size} state={state} hop />
                  <span>humagen | {size}px</span>
                </div>
              ))}
              <div data-mark-size="status" className="flex h-6 items-center gap-1.5 text-aui-2xs">
                <AgentOrb state={state} size="xs" label="" hop />
                <span>status line</span>
              </div>
            </div>
          ))}
        </div>
      </Section>

      <Section title="Under 16px: the default agent beside other agents">
        <div
          id="small-marks"
          data-testid="gallery-small-marks"
          className="flex max-w-xl flex-col gap-3"
        >
          {[12, 14].map((size) => (
            <ul key={size} className="flex flex-col" aria-label={`Agents at ${size}px`}>
              {["humagen", ...agents].map((a) => (
                <li
                  key={a}
                  className="flex items-center gap-2 border-b border-aui-border py-1.5 text-aui-sm"
                >
                  <AgentMark name={a} size={size} />
                  <span className="text-aui-fg">{a}</span>
                  <span className="ml-auto text-aui-xs text-aui-muted">{size}px</span>
                </li>
              ))}
            </ul>
          ))}
        </div>
      </Section>

      <Section title="Composer: at rest, then with a reply in flight">
        <ComposerSample working={false} />
        <ComposerSample working />
      </Section>

      <Section title="Stroke, by state">
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-5">
          {states.map((s) => (
            <Stroke key={s} agent="oncall" state={s} testId={`stroke-${s}`} className="py-2 pl-4">
              <p className="text-aui-sm text-aui-fg">{s}</p>
              <p className="text-aui-xs text-aui-muted">oncall</p>
            </Stroke>
          ))}
        </div>
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-3">
          <Stroke testId="stroke-neutral" className="py-2 pl-4">
            <p className="text-aui-sm text-aui-fg">No agent</p>
            <p className="text-aui-xs text-aui-muted">A person or the system</p>
          </Stroke>
          <Stroke agent="lead" state="done" edge="under" testId="stroke-under" className="pb-2">
            <p className="text-aui-sm text-aui-fg">Edge: under</p>
          </Stroke>
          <Stroke
            agent="lead"
            state="waiting"
            edge="around"
            testId="stroke-around"
            className="rounded-aui-lg p-3"
          >
            <p className="text-aui-sm text-aui-fg">Edge: around, waiting</p>
          </Stroke>
        </div>
      </Section>

      <Section title="Stroke, by agent">
        <div className="grid grid-cols-2 gap-4 sm:grid-cols-6">
          {agents.map((a) => (
            <Stroke key={a} agent={a} state="done" className="flex items-center gap-2 py-2 pl-4">
              <AgentMark name={a} size={14} />
              <span className="text-aui-sm text-aui-fg">{a}</span>
            </Stroke>
          ))}
        </div>
      </Section>

      <Section title="Usage meter, header size">
        <div className="grid grid-cols-1 gap-8 md:grid-cols-2">
          <UsageMeter
            size="header"
            label="Workspace spend"
            spent={12 * M}
            limit={50 * M}
            period="month"
            testId="meter-under"
          />
          <UsageMeter
            size="header"
            label="Project Launch"
            spent={43 * M}
            limit={50 * M}
            period="month"
            projected={58 * M}
            testId="meter-warning"
          />
          <UsageMeter
            size="header"
            label="Agent oncall"
            spent={61.5 * M}
            limit={50 * M}
            period="month"
            testId="meter-over"
          />
          <UsageMeter size="header" label="Agent helper" spent={3.2 * M} testId="meter-none" />
        </div>
      </Section>

      <Section title="Usage meter, row size">
        <div className="grid grid-cols-1 gap-x-8 gap-y-4 sm:grid-cols-2 md:grid-cols-4">
          <UsageMeter label="lead" spent={4 * M} limit={20 * M} period="day" />
          <UsageMeter label="oncall" spent={17 * M} limit={20 * M} period="day" />
          <UsageMeter label="releaser" spent={26 * M} limit={20 * M} period="day" />
          <UsageMeter
            label="Runs today"
            spent={840}
            limit={1000}
            projected={1150}
            format={counted("runs")}
            testId="meter-runs"
          />
        </div>
      </Section>

      <Section title="Limit field">
        <div className="grid grid-cols-1 gap-6 md:grid-cols-3">
          <LimitField
            label="Project limit"
            value={limit}
            period={period}
            inherits={{ scope: "the workspace", value: 50 * M, period: "month" }}
            onChange={(v, p) => {
              setLimit(v);
              setPeriod(p);
            }}
          />
          <LimitField
            label="Workspace limit"
            value={250 * M}
            period="month"
            onChange={() => {}}
            testId="limit-set"
          />
          <LimitField
            label="Agent limit"
            value={null}
            period="day"
            onChange={() => {}}
            disabled
            testId="limit-disabled"
          />
        </div>
      </Section>

      <Section title="Run item: the status, fill and export control under an answer">
        <div className="flex flex-wrap items-center gap-3" data-testid="gallery-run-items">
          {(() => {
            const tree = trees[1];
            const base = tree?.runs[0];
            if (!tree || !base) return null;
            const load = async () => tree;
            return (
              <>
                <RunItem run={{ ...base, status: "accepted" }} load={load} onActivity={setRun} />
                <RunItem
                  run={{ ...base, status: "running", calls: 0 }}
                  load={load}
                  onActivity={setRun}
                />
                <RunItem
                  run={{ ...base, status: "running", lease: 2_000_000, granted: 1_700_000 }}
                  load={load}
                  onActivity={setRun}
                />
                <RunItem
                  run={{ ...base, status: "parked", reason: "approval to deploy" }}
                  load={load}
                  onActivity={setRun}
                />
                <RunItem
                  run={{ ...base, status: "failed", agent: "releaser" }}
                  load={load}
                  onActivity={setRun}
                />
                <RunItem run={base} load={load} onActivity={setRun} />
                <RunItem
                  run={{ ...base, agent: "oncall", lease: 2_000_000, granted: 500_000 }}
                  load={load}
                  onActivity={setRun}
                />
              </>
            );
          })()}
        </div>
      </Section>

      <Section title="Limits in the gear: session bound, parent bound, none, and over">
        <div className="flex flex-wrap items-center gap-6" data-testid="gallery-gauges">
          {[sessionBound(), parentBound(), unlimited(), overLimit()].map((l, i) => (
            // biome-ignore lint/suspicious/noArrayIndexKey: a fixed list of four states
            <SessionGauge key={i} limits={l} onAnalytics={() => {}} onRaise={() => {}} />
          ))}
        </div>
        <div className="grid grid-cols-1 gap-6 md:grid-cols-2 lg:grid-cols-4">
          {[sessionBound(), parentBound(), unlimited(), overLimit()].map((l, i) => (
            // biome-ignore lint/suspicious/noArrayIndexKey: a fixed list of four states
            <div key={i} className="humagen-glass rounded-aui-lg p-1.5">
              <LimitsPanel data={l} onAnalytics={() => {}} onRaise={() => {}} />
            </div>
          ))}
        </div>
      </Section>

      <Section title="A response's activity, from four recorded streams: one agent, two in parallel, two deep waiting on an approval, stopped">
        <ResponseGallery />
      </Section>

      <Section title="A session's Details: running, waiting for you, done">
        <SessionPanelGallery />
      </Section>

      <Section title="Inbox, held in memory with one message of every kind">
        <div
          data-testid="gallery-inbox"
          className="flex h-[44rem] flex-col overflow-hidden rounded-aui-lg border border-[var(--humagen-rule)]"
        >
          <InboxPage signal={0} viewer="You" via={inbox} onOpen={() => {}} />
        </div>
      </Section>

      <Section title="Artifacts, held in memory, then its over-limit, loading and failed states">
        <div
          data-testid="gallery-storage"
          className="overflow-hidden rounded-aui-lg border border-[var(--humagen-rule)]"
        >
          <Storage
            signal={0}
            agents={["lead", "billing", "oncall", "releaser"]}
            projects={[{ name: "Launch", title: "Launch" }]}
            canDelete
            via={files}
            onOpenRun={() => {}}
            onOpenThread={() => {}}
          />
        </div>
        <div className="@container grid grid-cols-1 gap-6 md:grid-cols-3">
          <StorageUsed use={sampleUse({ used_bytes: 6 * 1024 ** 2, by_project: [] })} />
          <StoredList
            files={[]}
            selected={null}
            state="loading"
            narrowed={false}
            onSelect={() => {}}
          />
          <StoredList
            files={[]}
            selected={null}
            state="failed"
            narrowed={false}
            onSelect={() => {}}
          />
        </div>
      </Section>

      <Section title="Policy badge">
        <div className="flex flex-wrap gap-2">
          <PolicyBadge scope="Workspace" action="block" />
          <PolicyBadge scope="Project" name="Launch" action="approve" />
          <PolicyBadge scope="Agent" name="oncall" action="block" />
        </div>
      </Section>
    </main>
  );
}

const root = document.getElementById("root");
if (!root) throw new Error("missing #root");
createRoot(root).render(
  <StrictMode>
    <Gallery />
  </StrictMode>,
);
