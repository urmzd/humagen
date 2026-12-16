import { ReplyIcon } from "@humagen/renderweb/icons";
import { useId, useRef, useState } from "react";
import type { ThreadSurface } from "../../../packages/client/src/generated/types.ts";
import { connectionApi } from "./connectionApi.ts";
import type { Place } from "./trace.ts";

export function OriginReply({
  place,
  session,
  surface,
}: {
  place: Place;
  session: string;
  surface: ThreadSurface;
}) {
  const modal = useRef<HTMLDialogElement>(null);
  const heading = useId();
  const [text, setText] = useState("");
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);
  const slack = place.kind === "slack";
  const service = slack ? "Slack" : "GitHub";
  const provider = slack ? "slack-account" : "github-account";
  const title = "Reply as me on " + service;
  const target = slack
    ? "Slack thread in " + surface.channel
    : surface.channel + " #" + surface.ts.split("/")[1];
  async function post() {
    if (busy || !text.trim()) return;
    setFailed(false);
    setBusy(true);
    try {
      const auth = await connectionApi.authorize(provider, {
        origin_reply: {
          session,
          client: surface.client,
          channel: surface.channel,
          thread: surface.ts,
          text,
        },
      });
      sessionStorage.setItem("humagen.connection.provider", `reply:${provider}:${session}`);
      window.location.assign(auth.url);
    } catch {
      setBusy(false);
      setFailed(true);
    }
  }
  return (
    <>
      <button
        type="button"
        aria-label={title}
        title={title}
        className="inline-flex size-9 shrink-0 items-center justify-center rounded-aui text-aui-muted hover:bg-aui-hover hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent pointer-coarse:size-11"
        onClick={() => modal.current?.showModal()}
      >
        <ReplyIcon size={18} />
      </button>
      <dialog
        ref={modal}
        aria-labelledby={heading}
        className="m-auto w-[min(30rem,calc(100vw-2rem))] rounded-xl border border-aui-border bg-aui-bg p-5 text-aui-fg shadow-xl backdrop:bg-black/50"
        onCancel={(e) => {
          if (busy) e.preventDefault();
        }}
      >
        <form
          className="flex flex-col gap-4"
          onSubmit={(e) => {
            e.preventDefault();
            void post();
          }}
        >
          <div>
            <h2 id={heading} className="text-lg font-semibold">
              {title}
            </h2>
            <a
              target="_blank"
              rel="noreferrer"
              className="break-all text-sm underline underline-offset-4"
              href={place.url}
            >
              {target}
            </a>
          </div>
          <p className="text-sm text-aui-muted">
            After authorization, everyone with access to{" "}
            {slack
              ? "the thread"
              : "this " + (surface.ts.startsWith("pull/") ? "pull request" : "issue")}{" "}
            can see your message under your name.{" "}
            {!slack && surface.ts.startsWith("pull/") && "This is a general comment. "}
            {slack
              ? "Humagen may answer if it’s listening in this thread."
              : "Include the app’s trigger to ask Humagen for an answer."}
          </p>
          <textarea
            aria-label="Message to post"
            placeholder={slack ? "Write a thread reply" : "@humagen Can you check this?"}
            required
            maxLength={4000}
            rows={4}
            value={text}
            disabled={busy}
            onChange={(e) => setText(e.target.value)}
            className="w-full resize-y rounded-lg border border-aui-border bg-aui-surface p-3 text-base focus-visible:outline-2 focus-visible:outline-aui-accent"
          />
          {failed && (
            <p role="alert" className="text-sm">
              Nothing was sent. Check your linked account and the workspace’s posting permissions.
            </p>
          )}
          <div className="flex flex-wrap justify-end gap-2">
            <button
              type="button"
              disabled={busy}
              className="min-h-11 rounded-lg px-3 hover:bg-aui-hover"
              onClick={() => {
                modal.current?.close();
                setFailed(false);
                setText("");
              }}
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={busy || !text.trim()}
              className="min-h-11 rounded-lg bg-aui-fg px-4 text-aui-bg disabled:opacity-50"
            >
              {busy ? "Opening authorization…" : "Authorize and post"}
            </button>
          </div>
        </form>
      </dialog>
    </>
  );
}
