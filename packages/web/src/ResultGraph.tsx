import type { Copy } from "@humagen/components";
import { type ResultGraph as Graph, layoutGraph, pathCaption } from "@humagen/core";
import { useEffect, useMemo, useRef, useState } from "react";

/** Labels are drawn at the type scale's floor; the drawing is laid out at its real width so they stay that size. */
const LABEL_PX = 12;
const CHAR_PX = 6.6;

/** Hues by node type; other types get a stable hue from their name. */
const HUES: Record<string, number> = {
  pull_request: 290,
  issue: 150,
  issue_or_pr: 290,
  document: 250,
  page: 210,
  slack_thread: 45,
  repository: 260,
  Person: 350,
  Service: 70,
  Project: 130,
  Decision: 200,
  Incident: 25,
  Team: 320,
  Customer: 0,
};

function fillOf(type: string): string {
  if (type === "Topic" || !type) return "var(--aui-muted)";
  let hue = HUES[type];
  if (hue === undefined) {
    hue = 0;
    for (const c of type) hue = (hue * 31 + c.charCodeAt(0)) % 360;
  }
  return `oklch(0.64 0.14 ${hue})`;
}

const short = (s: string, n: number) => (s.length > n ? `${s.slice(0, n - 1)}…` : s);

/**
 * A graph a tool returned, drawn inside its call: nodes coloured by type,
 * the best path in the accent colour across the middle, other paths fainter
 * in lanes of their own, a node's name and an edge's fact on hover, a node's
 * source a click away, and a link to the tool's own full view when it gives
 * one.
 */
export function ResultGraph({ graph, words }: { graph: Graph; words: Copy["trace"]["graph"] }) {
  // The drawing's width is the space it is given, so one unit is one pixel.
  const box = useRef<HTMLElement>(null);
  const [W, setW] = useState(560);
  useEffect(() => {
    const el = box.current;
    if (!el || typeof ResizeObserver === "undefined") return;
    const watch = new ResizeObserver(([entry]) => {
      const w = Math.round(entry?.contentRect.width ?? 0);
      if (w > 0) setW(Math.min(Math.max(w, 280), 720));
    });
    watch.observe(el);
    return () => watch.disconnect();
  }, []);
  const H = W < 480 ? 300 : 280;
  const maxChars = W < 480 ? 22 : 34;
  const pos = useMemo(() => layoutGraph(graph, W, H), [graph, W, H]);
  const byId = useMemo(() => new Map(graph.nodes.map((n) => [n.id, n])), [graph]);
  const onPath = useMemo(() => new Set(graph.paths.flatMap((p) => p.nodes)), [graph]);
  // Labels for what explains the result, most important first: anchors,
  // path nodes, then the ten best others. Each takes the first free place
  // beside, above or below its node; one that would cover another label or
  // a node, or leave the drawing, is left to the node's hover title.
  const labels = useMemo(() => {
    const rank = (n: Graph["nodes"][number]) =>
      n.role === "anchor" || n.role === "endpoint" ? 0 : onPath.has(n.id) ? 1 : 2;
    const order = [...graph.nodes].sort((a, b) => rank(a) - rank(b) || b.score - a.score);
    type Box = { x0: number; x1: number; y0: number; y1: number };
    const hits = (a: Box, b: Box) => a.x0 < b.x1 && b.x0 < a.x1 && a.y0 < b.y1 && b.y0 < a.y1;
    const dots = new Map<string, Box>();
    for (const n of graph.nodes) {
      const p = pos.get(n.id);
      if (p) dots.set(n.id, { x0: p.x - 8, x1: p.x + 8, y0: p.y - 8, y1: p.y + 8 });
    }
    const placed: Box[] = [];
    const out = new Map<string, { x: number; y: number; anchor: "start" | "middle" | "end" }>();
    const half = LABEL_PX * 0.7;
    let others = 0;
    for (const n of order) {
      if (rank(n) === 2 && others >= 10) break;
      const p = pos.get(n.id);
      if (!p) continue;
      const w = Math.min(n.label.length, maxChars) * CHAR_PX;
      const gap = 10;
      const right = {
        x: p.x + gap,
        y: p.y,
        anchor: "start" as const,
        x0: p.x + gap,
        x1: p.x + gap + w,
      };
      const left = {
        x: p.x - gap,
        y: p.y,
        anchor: "end" as const,
        x0: p.x - gap - w,
        x1: p.x - gap,
      };
      // Above or below: centred on the node, or starting or ending at it
      // when centred would leave the drawing.
      const over = (dy: number) =>
        [
          { x: p.x, anchor: "middle" as const, x0: p.x - w / 2, x1: p.x + w / 2 },
          { x: p.x - 4, anchor: "start" as const, x0: p.x - 4, x1: p.x - 4 + w },
          { x: p.x + 4, anchor: "end" as const, x0: p.x + 4 - w, x1: p.x + 4 },
        ].map((t) => ({ ...t, y: p.y + dy }));
      const above = over(-18);
      const below = over(18);
      // A node on a path's line is labelled off the line, so the line never runs through its name.
      const tries = onPath.has(n.id)
        ? [...above, ...below, right, left]
        : p.x < W * 0.72
          ? [right, left, ...above, ...below]
          : [left, right, ...above, ...below];
      for (const t of tries) {
        const b = { x0: t.x0, x1: t.x1, y0: t.y - half, y1: t.y + half };
        if (b.x0 < 2 || b.x1 > W - 2 || b.y0 < 2 || b.y1 > H - 2) continue;
        if (placed.some((q) => hits(b, q))) continue;
        if ([...dots].some(([id, d]) => id !== n.id && hits(b, d))) continue;
        placed.push(b);
        out.set(n.id, { x: t.x, y: t.y, anchor: t.anchor });
        if (rank(n) === 2) others++;
        break;
      }
    }
    return out;
  }, [graph, onPath, pos, W, H, maxChars]);
  // At most six names of at most maxChars each, whatever the path holds.
  const caption = useMemo(() => pathCaption(graph, 6, maxChars), [graph, maxChars]);
  const more = caption?.hidden ? ` (${words.more(caption.hidden)})` : "";
  const chain = caption ? `${caption.text}${more}` : "";
  const summary = `${words.label(graph.nodes.length, graph.edges.length)}${chain ? `. ${words.bestPath}: ${chain}` : ""}`;
  // Plain edges first, then other paths, then the best path on top.
  const edges = [...graph.edges].sort((a, b) => (b.path ?? 99) - (a.path ?? 99));
  return (
    <figure ref={box} className="m-0 max-w-[720px]" data-testid="tool-result-graph">
      {/* biome-ignore lint/a11y/useSemanticElements: a fieldset is for form controls; this groups an SVG drawing and the links inside it. */}
      <svg
        viewBox={`0 0 ${W} ${H}`}
        role="group"
        aria-label={summary}
        className="h-auto w-full rounded-aui border border-aui-border bg-aui-bg"
      >
        {edges.map((e, i) => {
          const a = pos.get(e.from);
          const b = pos.get(e.to);
          if (!a || !b) return null;
          const primary = e.path === 0;
          const onAny = e.path !== undefined;
          const said = words.edge(
            byId.get(e.from)?.label ?? e.from,
            e.type.replaceAll("_", " "),
            byId.get(e.to)?.label ?? e.to,
          );
          const title = e.fact ? `${said}\n${e.fact}` : said;
          return (
            <g key={`${e.from}|${e.to}|${e.type}|${i}`} data-path={e.path}>
              <title>{title}</title>
              <line
                x1={a.x}
                y1={a.y}
                x2={b.x}
                y2={b.y}
                stroke={onAny ? "var(--aui-accent)" : "var(--aui-muted)"}
                strokeOpacity={primary ? 1 : onAny ? 0.55 : 0.28}
                strokeWidth={primary ? 2.6 : onAny ? 1.6 : 1}
                strokeDasharray={!onAny && e.layer === "mention" ? "3 3" : undefined}
              />
              {/* A wider, invisible line makes the fact easy to hover. */}
              <line x1={a.x} y1={a.y} x2={b.x} y2={b.y} stroke="transparent" strokeWidth={8} />
            </g>
          );
        })}
        {graph.nodes.map((n) => {
          const p = pos.get(n.id);
          if (!p) return null;
          const key = n.role === "anchor" || n.role === "endpoint";
          const r = key ? 6.5 : onPath.has(n.id) ? 5.5 : 4;
          const label = labels.get(n.id);
          const body = (
            <g key={n.id} data-node={n.id}>
              <title>{words.node(n.label, n.type.replaceAll("_", " "))}</title>
              <circle
                cx={p.x}
                cy={p.y}
                r={r}
                fill={fillOf(n.type)}
                stroke={onPath.has(n.id) ? "var(--aui-accent)" : "var(--aui-bg)"}
                strokeWidth={onPath.has(n.id) ? 2 : 1}
              />
              {label && (
                <text
                  x={label.x}
                  y={label.y}
                  dominantBaseline="middle"
                  textAnchor={label.anchor}
                  fontSize={LABEL_PX}
                  fill="var(--aui-fg)"
                  stroke="var(--aui-bg)"
                  strokeWidth={3}
                  paintOrder="stroke"
                  fontWeight={key ? 600 : 400}
                >
                  {short(n.label, maxChars)}
                </text>
              )}
            </g>
          );
          return n.url ? (
            <a
              key={n.id}
              href={n.url}
              target="_blank"
              rel="noopener noreferrer"
              aria-label={n.label}
            >
              {body}
            </a>
          ) : (
            <g key={n.id}>{body}</g>
          );
        })}
      </svg>
      <figcaption className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-aui-2xs text-aui-muted">
        {chain && (
          <span className="inline-flex min-w-0 items-center gap-1.5">
            <span
              aria-hidden
              className="inline-block h-0.5 w-4 shrink-0 rounded-full bg-aui-accent"
            />
            <span className="min-w-0 break-words" data-testid="tool-result-graph-path">
              {words.bestPath}: {chain}
            </span>
          </span>
        )}
        {graph.viewUrl && (
          <a
            href={graph.viewUrl}
            target="_blank"
            rel="noopener noreferrer"
            className="text-aui-accent underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:outline-aui-accent"
          >
            {words.open}
          </a>
        )}
      </figcaption>
    </figure>
  );
}
