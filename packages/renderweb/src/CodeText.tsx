import type { ReactNode } from "react";
import type { Token } from "./highlight";

/** A stretch of a line to set apart, from `start` up to `end`, in characters. */
export interface Mark {
  start: number;
  end: number;
}

/**
 * One line of code: coloured when its tokens are read, with the marked
 * stretches set apart. The text is exactly the line, and is one text node
 * while there is nothing to tell apart in it.
 */
export function CodeText({
  text,
  tokens,
  marks,
  markClass,
}: {
  text: string;
  tokens?: Token[];
  marks?: readonly Mark[];
  markClass?: string;
}) {
  // An empty line keeps its height.
  if (!text) return " ";
  const marked = marks?.length ? marks : undefined;
  if (!tokens?.some((t) => t.color) && !marked) return text;
  const out: ReactNode[] = [];
  let at = 0;
  let next = 0;
  const push = (piece: string, color: string | undefined, isMarked: boolean) => {
    if (!piece) return;
    if (!color && !isMarked) {
      out.push(piece);
      return;
    }
    out.push(
      <span
        key={at}
        data-mark={isMarked || undefined}
        className={isMarked ? markClass : undefined}
        style={color ? { color } : undefined}
      >
        {piece}
      </span>,
    );
  };
  for (const token of tokens ?? [{ text }]) {
    let rest = token.text;
    while (rest) {
      while (marked && next < marked.length && (marked[next] as Mark).end <= at) next++;
      const mark = marked?.[next];
      const inside = !!mark && mark.start <= at;
      const until = mark ? (inside ? mark.end : mark.start) : Number.POSITIVE_INFINITY;
      const piece = rest.slice(0, until - at);
      push(piece, token.color, inside);
      at += piece.length;
      rest = rest.slice(piece.length);
    }
  }
  return out;
}
