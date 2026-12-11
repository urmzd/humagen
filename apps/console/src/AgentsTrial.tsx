import "./agentsTrial.css";
import type { ResponseTool } from "@humagen/core";
import { useEffect, useId, useRef, useState } from "react";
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
    <span className="shrink-0 text-aui-xs tabular-nums text-aui-muted">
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
export function AgentsTrial({ row, cost }: { row: ResponseTool; cost?: string }) {
  const [open, setOpen] = useState(false);
  const drawer = useRef<HTMLDialogElement>(null);
  const id = useId();
  const name = row.agent ?? "";
  const failed = row.status === "error";
  const live = row.status === "running";
  function close() {
    drawer.current?.close();
  }
  return (
    <>
      <div className="ml-3 border-l border-aui-border pl-3">
        <button
          aria-controls={id}
          aria-haspopup="dialog"
          type="button"
          aria-expanded={open}
          onClick={() => {
            drawer.current?.showModal();
            setOpen(true);
          }}
          className="-ml-2 flex max-w-full min-h-9 items-center whitespace-nowrap gap-2 rounded-lg px-2 text-sm text-aui-muted hover:bg-aui-hover hover:text-aui-fg pointer-coarse:min-h-11"
        >
          <AgentMark name={name} size={22} state={failed ? "error" : live ? "calling" : "done"} />
          <span className="ml-2 font-medium text-aui-fg">{agentShown(name)}</span>
          <span className="min-w-0 truncate">{row.title}</span>
          {failed && <span>Failed</span>}
          {live ? <span className="text-aui-xs">Working</span> : null}
          <Elapsed ms={row.elapsedMs ?? 0} live={live} />
          <span aria-hidden="true">›</span>
        </button>
      </div>
      <dialog
        id={id}
        ref={drawer}
        aria-label={agentShown(name)}
        closedby="any"
        onClose={() => setOpen(false)}
        className="agents-drawer bg-aui-bg text-aui-fg"
      >
        <header className="sticky top-0 z-10 flex h-14 items-center justify-between border-b border-aui-border bg-aui-bg pl-5 pr-2 font-medium">
          Agent activity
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
        <div className="flex w-full items-start gap-4 px-5 py-5 text-left">
          <AgentMark name={name} size={30} state={failed ? "error" : live ? "calling" : "done"} />
          <span className="min-w-0 flex-1">
            <span className="flex items-baseline justify-between gap-2 text-sm font-medium">
              {agentShown(name)}
              <Elapsed ms={row.elapsedMs ?? 0} live={live} />
            </span>
            <span className="mt-0.5 block text-[13px] text-aui-muted">{row.title}</span>
            <span className="block mt-4 text-sm text-aui-muted">
              Cost · {cost ?? "Unavailable"}
            </span>
            {typeof row.input.brief === "string" && row.input.brief !== row.title && (
              <span className="block mt-4 text-sm">
                <strong className="block font-medium">Input</strong>
                {row.input.brief}
              </span>
            )}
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
                    {step.elapsedMs !== undefined && <Elapsed live={false} ms={step.elapsedMs} />}
                  </span>
                  {step.decidedBy && step.decision === "approve" && (
                    <span className="block text-aui-muted">Approved by {step.decidedBy}</span>
                  )}
                  {step.result?.text}
                </span>
              ) : null,
            )}
            <span className="mt-1 block text-sm leading-5">
              <strong className="block mt-4 font-medium">
                {failed ? "Failure" : live ? "Progress" : "Output"}
              </strong>
              {row.content.map((part) => (part.type === "text" ? part.text : "")).join("") ||
                row.result?.text ||
                "No output yet"}
            </span>
          </span>
        </div>
      </dialog>
    </>
  );
}
