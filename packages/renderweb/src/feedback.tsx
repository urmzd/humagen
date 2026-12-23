import { ActionId, FEEDBACK_CLEAR, type UiAction } from "@humagen/core";
import type { FeedbackPromptLabels, PrimitiveProps } from "@humagen/primitives";
import { createContext, useContext, useEffect, useId, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { ActionContext, buttonClass } from "./buttons";
import { ThumbsDownIcon, ThumbsUpIcon, XIcon } from "./icons";
import { SuppressContext } from "./meta";

/** Set to false to rate without being asked for a comment. On by default. */
export const FeedbackPromptContext = createContext(true);

const DEFAULT_PROMPT: FeedbackPromptLabels = {
  askUp: "What was helpful?",
  askDown: "What went wrong?",
  placeholder: "Add a comment (optional)",
  send: "Send",
  skip: "Skip",
  thanks: "Thanks for the feedback",
  reasons: [
    { id: "wrong", label: "Wrong" },
    { id: "incomplete", label: "Incomplete" },
    { id: "slow", label: "Too slow" },
    { id: "other", label: "Other" },
  ],
};

type Rated = "up" | "down";

/** The surface host supplies durable per-answer and per-finding selections. */
export const RatingSelectionContext = createContext<
  ((action: UiAction) => Rated | undefined) | null
>(null);

/**
 * Thumbs up and down, then an optional comment.
 *
 * The rating is sent on the click, before anything is asked, so closing the
 * prompt can never lose it. The prompt then offers a comment (and, for a
 * thumbs-down, a quick reason); Send adds it as `ActionId.feedbackComment`,
 * while Skip and Escape add nothing. Clicking the selected
 * rating again takes it back and asks nothing.
 */
export function Rating({ up, down, selected, labels, prompt }: PrimitiveProps["Feedback"]) {
  const onAction = useContext(ActionContext);
  const selection = useContext(RatingSelectionContext);
  const saved = selection ? selection(up) : selected;
  const asks = useContext(FeedbackPromptContext) && prompt !== false;
  const words = { ...DEFAULT_PROMPT, ...(prompt || {}) };
  const positiveReasons = [
    { id: "accurate", label: "Accurate" },
    { id: "clear", label: "Clear" },
    { id: "useful", label: "Useful" },
    { id: "other", label: "Other" },
  ];
  // Shows the click at once; the host's own `selected` takes over when it arrives.
  const [local, setLocal] = useState<Rated | null | undefined>(undefined);
  // biome-ignore lint/correctness/useExhaustiveDependencies: reset when the host's value changes
  useEffect(() => setLocal(undefined), [saved]);
  const current = selection ? saved : local === undefined ? saved : (local ?? undefined);
  const [asking, setAsking] = useState<Rated | null>(null);
  const [thanked, setThanked] = useState(false);
  const [comment, setComment] = useState("");
  const [reason, setReason] = useState<string | null>(null);
  const dialog = useRef<HTMLDialogElement>(null);
  const buttons = useRef<Partial<Record<Rated, HTMLButtonElement | null>>>({});
  const title = useId();

  const close = (rating: Rated) => {
    dialog.current?.close();
    setAsking(null);
    setComment("");
    setReason(null);
    setThanked(true);
    // Back to where the person was, so the keyboard doesn't lose its place.
    buttons.current[rating]?.focus();
  };
  const rate = (rating: Rated) => {
    const ref = rating === "up" ? up : down;
    if (current === rating) {
      onAction({ id: ActionId.feedback, payload: { ...ref.payload, target: FEEDBACK_CLEAR } });
      setLocal(null);
      setAsking(null);
      setThanked(false);
      return;
    }
    onAction(ref);
    setLocal(rating);
    setComment("");
    setReason(null);
    if (asks) setAsking(rating);
    else setThanked(true);
  };
  const send = (rating: Rated) => {
    const text = comment.trim();
    if (text || reason) {
      const ref = rating === "up" ? up : down;
      onAction({
        id: ActionId.feedbackComment,
        payload: {
          ...ref.payload,
          ...(text ? { text } : {}),
          ...(reason ? { option: reason } : {}),
        },
      });
    }
    close(rating);
  };

  useEffect(() => {
    if (!asking) return;
    const element = dialog.current;
    element?.showModal();
    return () => {
      if (element?.open) element.close();
    };
  }, [asking]);

  const btn = (on: boolean) =>
    `inline-flex size-8 pointer-coarse:size-11 shrink-0 items-center justify-center rounded-aui-sm transition-colors outline-none focus-visible:ring-2 focus-visible:ring-aui-accent ${
      on ? "bg-aui-hover text-aui-fg" : "text-aui-muted hover:bg-aui-hover hover:text-aui-fg"
    }`;
  const thumb = (rating: Rated) => {
    const label = rating === "up" ? (labels?.up ?? "Helpful") : (labels?.down ?? "Not helpful");
    const Icon = rating === "up" ? ThumbsUpIcon : ThumbsDownIcon;
    return (
      <button
        ref={(el) => {
          buttons.current[rating] = el;
        }}
        type="button"
        aria-pressed={current === rating}
        aria-label={label}
        title={label}
        className={btn(current === rating)}
        onClick={() => rate(rating)}
      >
        <Icon size={16} fill={current === rating ? "currentColor" : "none"} fillOpacity={0.2} />
      </button>
    );
  };

  return (
    <fieldset
      data-aui="feedback"
      aria-label="Rate this answer"
      className="relative m-0 flex min-w-0 items-center gap-0.5 border-0 p-0"
    >
      {thumb("up")}
      {thumb("down")}
      {thanked && !asking && current && <output className="sr-only">{words.thanks}</output>}
      {asking &&
        createPortal(
          <dialog
            ref={dialog}
            aria-modal="true"
            onCancel={(event) => {
              event.preventDefault();
              close(asking);
            }}
            aria-labelledby={title}
            data-aui="feedback-prompt"
            className="aui-glass m-auto w-96 max-w-[calc(100vw-2rem)] rounded-aui-lg p-4 text-aui-fg backdrop:bg-black/35"
            onKeyDown={(e) => {
              if (e.key === "Escape") {
                e.preventDefault();
                e.stopPropagation();
                close(asking);
              }
            }}
          >
            <form
              className="flex flex-col gap-3"
              onSubmit={(event) => {
                event.preventDefault();
                send(asking);
              }}
            >
              <div className="flex items-center justify-between gap-2">
                <p id={title} className="font-medium text-aui-sm">
                  {asking === "up" ? words.askUp : words.askDown}
                </p>
                <button
                  type="button"
                  aria-label={words.skip}
                  title={words.skip}
                  onClick={() => close(asking)}
                  className="inline-flex size-8 shrink-0 items-center justify-center rounded-aui-sm text-aui-muted hover:bg-aui-hover hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-ring pointer-coarse:size-11"
                >
                  <XIcon size={16} />
                </button>
              </div>
              {words.reasons.length > 0 && (
                <div className="flex flex-wrap gap-1">
                  {(asking === "up" ? positiveReasons : words.reasons).map((r) => (
                    <button
                      key={r.id}
                      type="button"
                      aria-pressed={reason === r.id}
                      onClick={() => setReason(reason === r.id ? null : r.id)}
                      className="inline-flex h-8 items-center rounded-full border border-aui-border px-3 text-aui-muted text-aui-xs hover:bg-aui-hover hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-ring aria-pressed:border-aui-fg aria-pressed:bg-aui-fg aria-pressed:text-aui-bg pointer-coarse:min-h-11"
                    >
                      {r.label}
                    </button>
                  ))}
                </div>
              )}
              <textarea
                rows={3}
                value={comment}
                onChange={(e) => setComment(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
                    e.preventDefault();
                    send(asking);
                  }
                }}
                aria-label={asking === "up" ? words.askUp : words.askDown}
                placeholder={words.placeholder}
                className="w-full resize-none rounded-aui border border-aui-border bg-aui-surface px-3 py-2 text-base outline-none placeholder:text-aui-muted focus-visible:border-aui-ring focus-visible:ring-1 focus-visible:ring-aui-ring md:text-aui-sm"
              />
              <div className="flex justify-end">
                <button
                  type="submit"
                  className={`${buttonClass("primary")} min-h-8 px-3 pointer-coarse:min-h-11`}
                >
                  {words.send}
                </button>
              </div>
            </form>
          </dialog>,
          document.body,
        )}
    </fieldset>
  );
}

/** The Feedback primitive on the web. A frame that draws its own rating hides this one. */
export function Feedback(props: PrimitiveProps["Feedback"]) {
  if (useContext(SuppressContext).has("block:feedback")) return null;
  return (
    <div className="-ml-1">
      <Rating {...props} />
    </div>
  );
}
