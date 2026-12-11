import { allTools, type ResponseState } from "@humagen/core";
import { type ReactNode, useEffect, useRef, useState } from "react";
import { agentShown } from "./branding.ts";
import { AgentMark } from "./ui.tsx";

function Elapsed({ seconds, live }: { seconds: number; live: boolean }) {
  const [extra, setExtra] = useState(0);
  useEffect(() => {
    if (!live) return;
    const start = performance.timeOrigin;
    const id = setInterval(() => setExtra(Math.floor((Date.now() - start) / 1000)), 1000);
    return () => clearInterval(id);
  }, [live]);
  const s = seconds + extra;
  return (
    <span className="text-aui-xs tabular-nums text-aui-muted">
      {s >= 60 ? `${Math.floor(s / 60)}m ` : ""}
      {s % 60}s
    </span>
  );
}

// The gallery uses one recorded response. No session data leaves the browser.
export function AgentsTrial({ state, children }: { state: ResponseState; children: ReactNode }) {
  const [open, setOpen] = useState(true);
  const [selected, select] = useState("");
  const transcript = useRef<HTMLDivElement>(null);
  const toggle = useRef<HTMLButtonElement>(null);
  const agents = allTools(state).filter(
    (t) => t.kind === "agent" && !t.hidden && t.agent && t.runId,
  );
  const active = agents.filter((t) => t.status === "running");
  const done = agents.filter((t) => t.status === "done");
  function close() {
    setOpen(false);
    toggle.current?.focus();
  }
  function jump(id: string) {
    const target = transcript.current?.querySelector<HTMLElement>(
      `[data-call-run="${CSS.escape(id)}"]`,
    );
    if (!target) return;
    select(id);
    if (window.matchMedia("(max-width: 767px)").matches) setOpen(false);
    target.tabIndex = -1;
    target.focus({ preventScroll: true });
    target.scrollIntoView({ block: "center" });
    target.animate(
      [
        { backgroundColor: "color-mix(in srgb, currentColor 10%, transparent)" },
        { backgroundColor: "transparent" },
      ],
      { duration: 1100 },
    );
  }
  return (
    <div className="relative flex h-dvh bg-aui-bg text-aui-fg">
      <div ref={transcript} className="flex min-w-0 flex-1 flex-col">
        <header className="flex h-14 shrink-0 items-center justify-between border-b border-aui-border px-5 text-sm font-medium">
          Pull request review
          <button
            ref={toggle}
            type="button"
            aria-expanded={open}
            onClick={() => setOpen(!open)}
            className="flex min-h-11 items-center gap-2 rounded-lg px-2 hover:bg-aui-hover"
          >
            <svg
              aria-hidden="true"
              width="17"
              height="17"
              viewBox="0 0 20 20"
              fill="none"
              stroke="currentColor"
              strokeWidth="1.5"
            >
              <rect x="2" y="3" width="16" height="14" rx="3" />
              <path d="M12 3v14" />
            </svg>
            Agents · {active.length} active
          </button>
        </header>
        {children}
      </div>
      {open && (
        <aside
          aria-label="Agents"
          className="absolute inset-0 z-10 w-full overflow-y-auto border-l border-aui-border bg-aui-bg md:static md:w-80 md:shrink-0"
        >
          <header className="flex h-14 items-center justify-between border-b border-aui-border pl-5 pr-2 font-medium">
            Agents
            <button
              type="button"
              aria-label="Close agents"
              className="size-11 rounded-lg text-xl text-aui-muted hover:bg-aui-hover"
              onClick={close}
            >
              ×
            </button>
          </header>
          {(
            [
              ["Active", active],
              ["Done", done],
            ] as const
          ).map(([title, rows]) => (
            <details
              open
              key={title}
              className="mx-3 border-b border-aui-border py-3 last:border-0"
            >
              <summary className="cursor-pointer px-2 py-2 text-sm font-medium">
                {title} <span className="ml-1 text-aui-muted">{rows.length}</span>
              </summary>
              {rows.map((row) => {
                const name = row.agent ?? "";
                const id = row.runId ?? "";
                const live = row.status === "running";
                return (
                  <button
                    key={id}
                    type="button"
                    onClick={() => jump(id)}
                    aria-current={selected === id}
                    className="flex w-full items-start gap-3 rounded-lg px-2 py-3 text-left hover:bg-aui-hover aria-current:bg-aui-hover"
                  >
                    <AgentMark name={name} size={30} state={live ? "calling" : "done"} />
                    <span className="min-w-0 flex-1">
                      <span className="flex items-baseline justify-between gap-2 text-sm font-medium">
                        {agentShown(name)}
                        <Elapsed seconds={Math.floor((row.elapsedMs ?? 0) / 1000)} live={live} />
                      </span>
                      <span className="mt-0.5 block text-[13px] text-aui-muted">{row.title}</span>
                    </span>
                  </button>
                );
              })}
            </details>
          ))}
        </aside>
      )}
    </div>
  );
}
