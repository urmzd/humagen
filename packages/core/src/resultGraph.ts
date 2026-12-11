/**
 * A tool result that is a graph: JSON whose `graph` object (or the result
 * itself) has `nodes` and `edges`. Any tool may return one; a knowledge-graph
 * search does, with the paths that explain its answer. This module reads it
 * and lays it out; ResultGraph draws it.
 *
 *   { "graph": { "nodes": [{ "id", "label", "type"?, "url"?, "role"?, "score"? }],
 *                "edges": [{ "from", "to", "type"?, "layer"?, "fact"? }],
 *                "paths": [{ "nodes": [id, ...] }]?, "view_url"? } }
 *
 * Path 0 is the best. A path is kept whole or not at all: it is drawn only
 * when every node and an edge for every hop survive the caps, so a capped
 * graph never shows a shorter path than the tool found.
 */

export interface ResultGraphNode {
  id: string;
  label: string;
  type: string;
  url?: string;
  role?: string;
  score: number;
}

export interface ResultGraphEdge {
  from: string;
  to: string;
  type: string;
  layer?: string;
  fact?: string;
  /** The rank of the best kept path this edge is a hop of; 0 is the tool's best path. */
  path?: number;
}

export interface ResultGraphPath {
  /** Where the tool ranked it; 0 is its best path. */
  rank: number;
  nodes: string[];
}

export interface ResultGraph {
  nodes: ResultGraphNode[];
  edges: ResultGraphEdge[];
  /** Only complete paths, best first. */
  paths: ResultGraphPath[];
  viewUrl?: string;
}

/** The most a tool call draws: more is unreadable at its size. */
export const MAX_NODES = 60;
export const MAX_EDGES = 120;
export const MAX_PATHS = 6;
/** Longer names and facts are cut, so a result cannot make the drawing's text unbounded. */
export const MAX_LABEL = 160;
export const MAX_FACT = 400;
/** How much of a result is read at all; the rest is ignored. */
const MAX_READ = 10_000;

const str = (v: unknown) => (typeof v === "string" ? v : "");
const isObj = (v: unknown): v is Record<string, unknown> =>
  typeof v === "object" && v !== null && !Array.isArray(v);
const cut = (s: string, n: number) => (s.length > n ? `${s.slice(0, n - 1)}…` : s);
const hop = (a: string, b: string) => JSON.stringify(a < b ? [a, b] : [b, a]);

/** Only web links open from a drawn node; anything else stays text. */
export function webUrl(v: unknown): string | undefined {
  const s = str(v);
  return /^https?:\/\/[^\s]+$/i.test(s) ? s : undefined;
}

/** The tool's best path, when it survived whole. */
export function bestPath(g: ResultGraph): string[] | undefined {
  const p = g.paths[0];
  return p && p.rank === 0 ? p.nodes : undefined;
}

/** The graph in a tool result's text, or null when it holds none. */
export function graphOfResult(text: string | undefined): ResultGraph | null {
  if (!text || text.length > 4_000_000) return null;
  const start = text.trimStart();
  if (!start.startsWith("{")) return null;
  let parsed: unknown;
  try {
    parsed = JSON.parse(start);
  } catch {
    return null;
  }
  if (!isObj(parsed)) return null;
  const g = isObj(parsed.graph) ? parsed.graph : parsed;
  if (!Array.isArray(g.nodes) || !Array.isArray(g.edges)) return null;

  // Everything well formed, before any cap.
  const all = new Map<string, ResultGraphNode>();
  for (const n of g.nodes.slice(0, MAX_READ)) {
    if (!isObj(n)) continue;
    const id = str(n.id);
    if (!id || all.has(id)) continue;
    all.set(id, {
      id,
      label: cut(str(n.label) || id, MAX_LABEL),
      type: str(n.type),
      url: webUrl(n.url),
      role: str(n.role) || undefined,
      score: typeof n.score === "number" && Number.isFinite(n.score) ? n.score : 0,
    });
  }
  if (all.size < 2) return null;
  const allEdges: ResultGraphEdge[] = [];
  const hops = new Map<string, number[]>();
  for (const e of g.edges.slice(0, MAX_READ)) {
    if (!isObj(e)) continue;
    const from = str(e.from);
    const to = str(e.to);
    if (!all.has(from) || !all.has(to) || from === to) continue;
    const fact = str(e.fact);
    hops.set(hop(from, to), [...(hops.get(hop(from, to)) ?? []), allEdges.length]);
    allEdges.push({
      from,
      to,
      type: str(e.type),
      layer: str(e.layer) || undefined,
      fact: fact ? cut(fact, MAX_FACT) : undefined,
    });
  }
  // A path the tool gave that could be drawn at all: known nodes, no node
  // twice, an edge for every hop.
  const candidates: ResultGraphPath[] = [];
  if (Array.isArray(g.paths)) {
    g.paths.slice(0, MAX_PATHS).forEach((p, rank) => {
      const raw = isObj(p) && Array.isArray(p.nodes) ? p.nodes : [];
      if (raw.length < 2 || raw.length > MAX_NODES) return;
      const ids = raw.filter((id): id is string => typeof id === "string" && all.has(id));
      if (ids.length !== raw.length || new Set(ids).size !== ids.length) return;
      if (ids.some((id, i) => i > 0 && !hops.has(hop(ids[i - 1] as string, id)))) return;
      candidates.push({ rank, nodes: ids });
    });
  }

  // Paths first, best first, each whole or not at all; then anchors; then
  // the rest in the tool's order.
  const keep = new Set<string>();
  const kept = new Set<number>();
  const paths: ResultGraphPath[] = [];
  for (const p of candidates) {
    const nodes = new Set([...keep, ...p.nodes]);
    const edges = new Set(kept);
    p.nodes.forEach((id, i) => {
      if (i > 0) edges.add((hops.get(hop(p.nodes[i - 1] as string, id)) as number[])[0] as number);
    });
    if (nodes.size > MAX_NODES || edges.size > MAX_EDGES) continue;
    for (const id of nodes) keep.add(id);
    for (const i of edges) kept.add(i);
    paths.push(p);
  }
  for (const n of all.values()) {
    if (keep.size >= MAX_NODES) break;
    if (n.role === "anchor" || n.role === "endpoint") keep.add(n.id);
  }
  for (const id of all.keys()) {
    if (keep.size >= MAX_NODES) break;
    keep.add(id);
  }
  allEdges.forEach((e, i) => {
    if (kept.size < MAX_EDGES && keep.has(e.from) && keep.has(e.to)) kept.add(i);
  });

  // An edge's path is the best kept path it is a hop of.
  const rankOf = new Map<string, number>();
  for (const p of [...paths].reverse()) {
    p.nodes.forEach((id, i) => {
      if (i > 0) rankOf.set(hop(p.nodes[i - 1] as string, id), p.rank);
    });
  }
  const nodes = [...all.values()].filter((n) => keep.has(n.id));
  const edges = allEdges
    .filter((_, i) => kept.has(i))
    .map((e) => {
      const rank = rankOf.get(hop(e.from, e.to));
      return rank === undefined ? e : { ...e, path: rank };
    });
  // Nodes with no edge between them are a list, not a graph: a GraphQL
  // connection's `nodes` and `edges`, or edges written another way.
  if (edges.length === 0) return null;
  return { nodes, edges, paths, viewUrl: webUrl(g.view_url) };
}

/**
 * The best path as a line of text that stays short however long the path or
 * its names: at most `steps` names of at most `chars` characters, the middle
 * left out first. `hidden` says how many names were left out.
 */
export function pathCaption(
  g: ResultGraph,
  steps = 6,
  chars = 34,
): { text: string; hidden: number } | undefined {
  const best = bestPath(g);
  if (!best) return undefined;
  const label = (id: string) => cut(g.nodes.find((n) => n.id === id)?.label ?? id, chars);
  const show = Math.max(2, steps);
  if (best.length <= show) return { text: best.map(label).join(" → "), hidden: 0 };
  const head = best.slice(0, Math.ceil(show / 2)).map(label);
  const tail = best.slice(best.length - Math.floor(show / 2)).map(label);
  return { text: [...head, "…", ...tail].join(" → "), hidden: best.length - show };
}

export interface Point {
  x: number;
  y: number;
}

/** A small deterministic generator, so a graph is drawn the same way every time. */
function random(seed: string) {
  let h = 2166136261;
  for (let i = 0; i < seed.length; i++) h = Math.imul(h ^ seed.charCodeAt(i), 16777619);
  return () => {
    h = Math.imul(h ^ (h >>> 15), 2246822507);
    h = Math.imul(h ^ (h >>> 13), 3266489909);
    h ^= h >>> 16;
    return (h >>> 0) / 4294967296;
  };
}

/**
 * Positions inside width × height. The best path runs left to right across
 * the middle and stays put; everything else settles around it by a short
 * force layout. With no path, the anchor (or first node) is the centre.
 */
export function layoutGraph(
  g: ResultGraph,
  width: number,
  height: number,
  margin = 24,
): Map<string, Point> {
  const pos = new Map<string, Point>();
  const fixed = new Set<string>();
  const cx = width / 2;
  const cy = height / 2;
  const best = bestPath(g) ?? [];
  if (best.length >= 2) {
    const span = width - margin * 4;
    best.forEach((id, i) => {
      pos.set(id, { x: margin * 2 + (span * i) / (best.length - 1), y: cy });
      fixed.add(id);
    });
  } else {
    const centre = g.nodes.find((n) => n.role === "anchor" || n.role === "endpoint") ?? g.nodes[0];
    if (centre) {
      pos.set(centre.id, { x: cx, y: cy });
      fixed.add(centre.id);
    }
  }
  // Each other path gets a lane of its own, alternating above and below the
  // best one, so alternatives do not land on each other. The lanes share
  // the room on each side, so the outermost still sits inside the margin.
  if (best.length >= 2) {
    const x0 = pos.get(best[0] as string)?.x ?? margin * 2;
    const x1 = pos.get(best[best.length - 1] as string)?.x ?? width - margin * 2;
    const levels = Math.ceil((g.paths.length - 1) / 2);
    const step = Math.min(height * 0.28, (cy - margin) / Math.max(levels, 1));
    g.paths.slice(1).forEach(({ nodes: p }, i) => {
      const lane = Math.ceil((i + 1) / 2) * (i % 2 === 0 ? -1 : 1);
      const y = cy + lane * step;
      const inner = p.filter((id) => !pos.has(id));
      inner.forEach((id, j) => {
        pos.set(id, { x: x0 + ((x1 - x0) * (j + 1)) / (inner.length + 1), y });
        fixed.add(id);
      });
    });
  }
  const rnd = random(g.nodes.map((n) => n.id).join("\n"));
  for (const n of g.nodes) {
    if (pos.has(n.id)) continue;
    const a = rnd() * Math.PI * 2;
    const r = (0.25 + 0.6 * rnd()) * Math.min(width, height) * 0.5;
    pos.set(n.id, { x: cx + Math.cos(a) * r * (width / height), y: cy + Math.sin(a) * r });
  }
  const ids = g.nodes.map((n) => n.id);
  const ideal = Math.max(36, Math.sqrt((width * height) / Math.max(ids.length, 1)) * 0.7);
  for (let iter = 0; iter < 220; iter++) {
    const t = 1 - iter / 220;
    const force = new Map<string, Point>(ids.map((id) => [id, { x: 0, y: 0 }]));
    for (let i = 0; i < ids.length; i++) {
      const idA = ids[i] as string;
      for (let j = i + 1; j < ids.length; j++) {
        const idB = ids[j] as string;
        const a = pos.get(idA) as Point;
        const b = pos.get(idB) as Point;
        let dx = a.x - b.x;
        let dy = a.y - b.y;
        let d2 = dx * dx + dy * dy;
        if (d2 < 0.01) {
          dx = 0.1 * (i - j);
          dy = 0.1;
          d2 = 0.02;
        }
        const f = (ideal * ideal) / d2;
        const fa = force.get(idA) as Point;
        const fb = force.get(idB) as Point;
        fa.x += dx * f * 0.05;
        fa.y += dy * f * 0.05;
        fb.x -= dx * f * 0.05;
        fb.y -= dy * f * 0.05;
      }
    }
    for (const e of g.edges) {
      const a = pos.get(e.from) as Point;
      const b = pos.get(e.to) as Point;
      const dx = b.x - a.x;
      const dy = b.y - a.y;
      const d = Math.sqrt(dx * dx + dy * dy) || 1;
      const f = ((d - ideal) / d) * 0.08;
      const fa = force.get(e.from) as Point;
      const fb = force.get(e.to) as Point;
      fa.x += dx * f;
      fa.y += dy * f;
      fb.x -= dx * f;
      fb.y -= dy * f;
    }
    for (const id of ids) {
      if (fixed.has(id)) continue;
      const p = pos.get(id) as Point;
      const f = force.get(id) as Point;
      const step = Math.min(12 * t + 1, Math.hypot(f.x, f.y));
      const len = Math.hypot(f.x, f.y) || 1;
      p.x = Math.min(width - margin, Math.max(margin, p.x + (f.x / len) * step));
      p.y = Math.min(height - margin, Math.max(margin, p.y + (f.y / len) * step));
    }
  }
  return pos;
}
