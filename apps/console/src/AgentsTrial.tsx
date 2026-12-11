import "./agentsTrial.css";
import { allTools, type ResponseState } from "@humagen/core";
import { useEffect, useRef, useState } from "react";
import { agentShown } from "./branding.ts";
import { AgentMark } from "./ui.tsx";

function Elapsed({ ms, live }: { ms: number; live: boolean }) {
  const [extra, setExtra] = useState(0);
  useEffect(() => {
    if (!live) return;
    const start = performance.timeOrigin;
    const id = setInterval(() => setExtra(Math.floor((Date.now() - start) / 1000)), 1000);
    return () => clearInterval(id);
  }, [live]);
  const s = Math.floor(ms / 1000) + extra;
  return (
    <span className="text-aui-xs tabular-nums text-aui-muted">
      {!live && ms < 1000 ? (
        `${ms} ms`
      ) : (
        <>
          {s >= 60 ? `${Math.floor(s / 60)}m ` : ""}
          {s % 60}s
        </>
      )}
    </span>
  );
}

// The gallery uses one recorded response. No session data leaves the browser.
export function AgentsTrial({ state }: { state: ResponseState }) {
  const [open, setOpen] = useState(false);
  const drawer = useRef<HTMLDialogElement>(null);
  const agents = allTools(state).filter(
    (t) => t.kind === "agent" && !t.hidden && t.agent && t.runId,
  );
  const active = agents.filter((t) => t.status === "running");
  const done = agents.filter((t) => t.status === "done");
  function close() {
    drawer.current?.close();
  }
  return (
    <>
      <div>
        <button
          aria-controls="agents-drawer"
          aria-haspopup="dialog"
          type="button"
          aria-expanded={open}
          onClick={() => {
            drawer.current?.showModal();
            setOpen(true);
          }}
          className="-ml-2 flex min-h-8 items-center gap-2 rounded-lg px-2 text-sm text-aui-muted hover:bg-aui-hover hover:text-aui-fg pointer-coarse:min-h-11"
        >
          <span aria-hidden="true" className="flex -space-x-1">
            {[...active, ...done].slice(0, 3).map((row) => (
              <AgentMark key={row.id} name={row.agent ?? ""} size={20} />
            ))}
          </span>
          Agent activity{active.length > 0 && ` · ${active.length} active`}
          {done.length > 0 && ` · ${done.length} done`}
          <span aria-hidden="true">›</span>
        </button>
      </div>
      <dialog
        id="agents-drawer"
        ref={drawer}
        aria-label="Agents"
        closedby="any"
        onClose={() => setOpen(false)}
        className="agents-drawer bg-aui-bg text-aui-fg"
      >
        <header className="sticky top-0 z-10 flex h-14 items-center justify-between border-b border-aui-border bg-aui-bg pl-5 pr-2 font-medium">
          Agents
          <button
            type="button"
            aria-label="Close agents"
            className="size-11 rounded-lg text-xl text-aui-muted hover:bg-aui-hover"
            onClick={close}
          >
            <svg
              aria-hidden="true"
              className="mx-auto"
              width="18"
              height="18"
              viewBox="0 0 20 20"
              fill="none"
              stroke="currentColor"
              strokeWidth="1.6"
              strokeLinecap="round"
            >
              <path d="M5 5l10 10M15 5 5 15" />
            </svg>
          </button>
        </header>
        {(
          [
            ["Active", active],
            ["Done", done],
          ] as const
        ).map(
          ([title, rows]) =>
            rows.length > 0 && (
              <section key={title} className="mx-3 border-b border-aui-border py-3 last:border-0">
                <h2 className="px-2 py-2 text-sm font-medium text-aui-muted">
                  {title} <span className="ml-1 text-aui-muted">{rows.length}</span>
                </h2>
                {rows.map((row) => {
                  const name = row.agent ?? "";
                  const id = row.runId ?? "";
                  const live = row.status === "running";
                  return (
                    <div key={id} className="flex w-full items-start gap-4 px-2 py-3 text-left">
                      <AgentMark name={name} size={30} state={live ? "calling" : "done"} />
                      <span className="min-w-0 flex-1">
                        <span className="flex items-baseline justify-between gap-2 text-sm font-medium">
                          {agentShown(name)}
                          <Elapsed ms={row.elapsedMs ?? 0} live={live} />
                        </span>
                        <span className="mt-0.5 block text-[13px] text-aui-muted">{row.title}</span>
                        {row.content.map((step) =>
                          step.type === "tool" && !step.hidden && step.kind !== "agent" ? (
                            <span
                              key={step.id}
                              className="my-3 block border-l border-aui-border pl-3 text-sm leading-5"
                            >
                              <span className="flex justify-between gap-2 font-medium">
                                {step.title ||
                                  (step.kind === "context"
                                    ? "Read context"
                                    : step.name === "file_write"
                                      ? "Write file"
                                      : step.name)}
                                {step.elapsedMs !== undefined && (
                                  <Elapsed live={false} ms={step.elapsedMs} />
                                )}
                              </span>
                              {step.decidedBy && step.decision === "approve" && (
                                <span className="block text-aui-muted">
                                  Approved by {step.decidedBy}
                                </span>
                              )}
                              {step.result?.text}
                            </span>
                          ) : null,
                        )}
                        <span className="mt-1 block text-sm leading-5">
                          {row.content
                            .map((part) => (part.type === "text" ? part.text : ""))
                            .join("") || row.result?.text}
                        </span>
                      </span>
                    </div>
                  );
                })}
              </section>
            ),
        )}
      </dialog>
    </>
  );
}
