import type { ThreadTurn, ToolCredential } from "./api.ts";

export type SessionHints = { history: string[]; next?: string; providers: string[] };

// Keep suggestions local to this conversation. Never complete from another
// person's message, a command, a quoted reply or an approval answer.
export function sessionHints(
  turns: readonly ThreadTurn[],
  me: string,
  coordinator: string,
  handle?: string,
): Omit<SessionHints, "providers"> {
  const history: string[] = [];
  let next: string | undefined;
  if (!me) return { history };
  for (const { message } of turns.slice(-100).reverse()) {
    if (
      message &&
      (message.by === me || (!!handle && message.by === handle)) &&
      !message.command &&
      !message.answers &&
      !message.attachments?.length &&
      (!message.via || message.via === "console") &&
      /^[\p{L}\p{N}]/u.test(message.text) &&
      !/[\r\n]/.test(message.text) &&
      message.text.length <= 240 &&
      !message.text.startsWith("Replying to ")
    )
      history.push(message.text);
  }
  const last = turns.at(-1)?.run;
  if (
    last?.agent === coordinator &&
    !last.parent &&
    (last.actor?.user === me || (!!handle && last.actor?.user === handle)) &&
    last.status === "completed" &&
    last.outcome?.kind === "recommendation"
  )
    next = last.outcome.next_action?.trim();
  return { history, next };
}

export function availableConnections(providers: ToolCredential[]) {
  return providers.filter((p) => !p.connected && p.tools > 0).map((p) => p.provider);
}

export function suggestion(hints: SessionHints | undefined, draft: string) {
  if (!hints) return;
  if (!draft) return hints.next ? ({ kind: "next", text: hints.next } as const) : undefined;
  if (draft.trim().length < 3 || /^[!/@]/.test(draft) || /[\r\n]/.test(draft)) return;
  const lower = draft.toLowerCase();
  const match = hints.history.find(
    (text) => text.length > draft.length && text.toLowerCase().startsWith(lower),
  );
  if (match) return { kind: "history", text: match } as const;
  const words = lower.split(/[^a-z0-9]+/).filter(Boolean);
  const service = hints.providers.find((p) => p.length > 2 && words.includes(p.toLowerCase()));
  if (service) return { kind: "connect", text: service } as const;
}
