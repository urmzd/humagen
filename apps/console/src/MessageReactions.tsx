import { defaultCopy } from "@humagen/components";
import type { MoreEmoji } from "@humagen/web";
import { type ReactNode, useCallback, useEffect, useRef, useState } from "react";
import type { MessageReaction } from "../../../packages/client/src/generated/types.ts";
import { call } from "./api.ts";
import { agentShown } from "./branding.ts";
import { Problem } from "./ui.tsx";

const words = defaultCopy.reactions;
const emojis = [
  ["👍", words.like],
  ["👀", words.seen],
  ["🎉", words.celebrate],
  ["❤️", words.love],
  ["✅", words.confirmed],
  ["🚩", words.flag],
] as const;

const reactionPath = (thread: string) => `/api/v1/sessions/${encodeURIComponent(thread)}/reactions`;
function readReactions(thread: string, turns: string[]) {
  const query = new URLSearchParams();
  for (const turn of turns) query.append("turn", turn);
  return call<Record<string, MessageReaction[]>>("GET", `${reactionPath(thread)}?${query}`);
}

export function useMessageReactions(thread: string, targets: string[]) {
  const key = targets.filter(Boolean).slice(-100).join(",");
  const [state, setState] = useState<{
    thread: string;
    items: Record<string, MessageReaction[]>;
  }>();
  const [revision, refresh] = useState(0);
  const writes = useRef(0);
  useEffect(() => {
    if (!thread || !key) return;
    let live = true;
    let reading = false;
    const read = () => {
      if (reading || document.hidden) return;
      reading = true;
      const version = writes.current;
      readReactions(thread, key.split(","))
        .then((items) => {
          if (live && version === writes.current) setState({ thread, items });
        })
        .catch(() => {})
        .finally(() => {
          reading = false;
        });
    };
    read();
    const interval = window.setInterval(read, 6000);
    document.addEventListener("visibilitychange", read);
    return () => {
      live = false;
      window.clearInterval(interval);
      document.removeEventListener("visibilitychange", read);
    };
  }, [thread, key, revision]);
  const change = useCallback(
    async (id: string, emoji: string, present: boolean) => {
      await call<void>("PUT", reactionPath(thread), { turn: id, emoji, present });
      writes.current += 1;
      setState((value) => {
        const items = value?.thread === thread ? value.items : {};
        const others = (items[id] ?? []).filter(
          (reaction) => !reaction.mine || reaction.emoji !== emoji,
        );
        const mine: MessageReaction = { emoji, by: "", kind: "person", mine: true };
        return { thread, items: { ...items, [id]: present ? [...others, mine] : others } };
      });
      refresh((n) => n + 1);
    },
    [thread],
  );
  return { items: state?.thread === thread ? state.items : {}, change };
}

/**
 * A message's reactions: the ones given, drawn as small counts at the end of
 * its row, and the ones to give, for its menu. A count the reader is part of
 * takes theirs back.
 */
export function useReactions({
  id,
  items = [],
  canReact,
  onChange,
}: {
  id: string;
  items?: MessageReaction[];
  canReact: boolean;
  onChange?: (id: string, emoji: string, present: boolean) => Promise<void>;
}): { give: MoreEmoji[]; given: ReactNode } {
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  const set = async (emoji: string) => {
    if (pending || !canReact || !onChange) return;
    setPending(true);
    setError("");
    try {
      const present = !items.some((reaction) => reaction.emoji === emoji && reaction.mine);
      await onChange(id, emoji, present);
    } catch {
      setError(words.failed);
    } finally {
      setPending(false);
    }
  };
  const shown = emojis.filter(([emoji]) => items.some((reaction) => reaction.emoji === emoji));
  return {
    give:
      canReact && onChange
        ? emojis.map(([emoji, label]) => ({
            emoji,
            label,
            mine: items.some((reaction) => reaction.emoji === emoji && reaction.mine),
            onSelect: () => void set(emoji),
          }))
        : [],
    given: (shown.length > 0 || error) && (
      <>
        {shown.map(([emoji, name]) => {
          const group = items.filter((reaction) => reaction.emoji === emoji);
          const mine = group.some((reaction) => reaction.mine);
          const by = group
            .map((reaction) =>
              reaction.mine
                ? words.you
                : reaction.kind === "agent"
                  ? agentShown(reaction.by)
                  : reaction.by,
            )
            .join(", ");
          const label = `${name}, ${group.length}, ${by}`;
          const content = (
            <>
              <span aria-hidden>{emoji}</span>
              {group.length > 1 && <span aria-hidden>{group.length}</span>}
            </>
          );
          const className =
            "aui-pop-in mx-0.5 inline-flex h-7 min-w-7 items-center justify-center gap-1 rounded-full bg-aui-hover px-1.5 text-aui-xs text-aui-muted tabular-nums pointer-coarse:h-8 pointer-coarse:min-w-8";
          return canReact ? (
            <button
              key={emoji}
              type="button"
              aria-label={label}
              data-reaction=""
              aria-pressed={mine}
              title={by}
              disabled={pending}
              onClick={() => void set(emoji)}
              className={`${className} aria-pressed:text-aui-fg aria-pressed:ring-1 aria-pressed:ring-aui-accent`}
            >
              {content}
            </button>
          ) : (
            <span key={emoji} role="img" aria-label={label} title={by} className={className}>
              {content}
            </span>
          );
        })}
        {error && <Problem message={error} />}
      </>
    ),
  };
}
