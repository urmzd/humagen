import { describe, expect, it } from "vitest";
import {
  bestPath,
  graphOfResult,
  layoutGraph,
  MAX_EDGES,
  MAX_LABEL,
  MAX_NODES,
  pathCaption,
  webUrl,
} from "./resultGraph";

// A tool result that is a graph: JSON with a `graph` object of nodes and
// edges, as a knowledge-graph search returns, read into what a call draws.

const kg = {
  mode: "path",
  query: "How is Ledger connected to the api-proxy?",
  graph: {
    nodes: [
      { id: "e1", label: "Ledger", type: "Service", role: "endpoint", score: 1 },
      { id: "e2", label: "api-proxy", type: "Service", role: "endpoint", score: 1 },
      {
        id: "gh:o/r#21",
        label: "Read Ledger through the api-proxy",
        type: "pull_request",
        url: "https://github.com/o/r/pull/21",
        role: "path",
        score: 0.9,
      },
      { id: "e3", label: "Relay", type: "Service", url: "javascript:alert(1)", score: 0.4 },
    ],
    edges: [
      {
        from: "e2",
        to: "e1",
        type: "depends_on",
        layer: "semantic",
        fact: "api-proxy forwards to Ledger.",
        path: 0,
      },
      { from: "gh:o/r#21", to: "e1", type: "mentions", layer: "mention", path: 1 },
      { from: "gh:o/r#21", to: "e2", type: "mentions", layer: "mention", path: 1 },
      { from: "gh:o/r#21", to: "gone", type: "mentions" },
      { from: "e3", to: "e3", type: "self" },
    ],
    paths: [
      { nodes: ["e1", "e2"], cost: 2.6 },
      { nodes: ["e1", "gh:o/r#21", "e2"], cost: 6.1 },
      { nodes: ["e1"] },
    ],
    view_url: "http://127.0.0.1:8392/graph#trace=ab12",
  },
  items: [],
};

describe("graphOfResult", () => {
  it("reads a result's graph with its paths, links only to the web, and no edge to a missing node", () => {
    const g = graphOfResult(JSON.stringify(kg));
    expect(g).not.toBeNull();
    expect(g?.nodes).toHaveLength(4);
    expect(g?.edges).toHaveLength(3); // edges to unknown nodes and self-loops are dropped
    expect(g?.paths).toEqual([
      { rank: 0, nodes: ["e1", "e2"] },
      { rank: 1, nodes: ["e1", "gh:o/r#21", "e2"] },
    ]); // a one-node path is no path
    expect(g?.edges.map((e) => e.path)).toEqual([0, 1, 1]);
    expect(g?.edges[0]?.fact).toBe("api-proxy forwards to Ledger.");
    expect(g?.nodes[2]?.url).toBe("https://github.com/o/r/pull/21");
    expect(g?.nodes[3]?.url).toBeUndefined(); // a script URL is not a link
    expect(g?.viewUrl).toBe("http://127.0.0.1:8392/graph#trace=ab12");
  });

  it("does not confuse distinct edges when node IDs contain a newline", () => {
    const graph = graphOfResult(
      JSON.stringify({
        nodes: ["a", "b\nc", "a\nb", "c"].map((id) => ({ id })),
        edges: [{ from: "a", to: "b\nc" }],
        paths: [{ nodes: ["a\nb", "c"] }, { nodes: ["a", "b\nc"] }],
      }),
    );
    expect(graph?.paths).toEqual([{ rank: 1, nodes: ["a", "b\nc"] }]);
    expect(graph?.edges[0]?.path).toBe(1);
  });

  it("reads a bare graph object too", () => {
    const g = graphOfResult(JSON.stringify({ nodes: kg.graph.nodes, edges: kg.graph.edges }));
    expect(g?.paths).toEqual([]);
  });

  it("finds no graph in nodes and edges that hold no drawable edge", () => {
    // A GraphQL connection: its edges are cursors, not links between nodes.
    const connection = {
      nodes: [{ id: "I_1" }, { id: "I_2" }],
      edges: [{ cursor: "Y3", node: { id: "I_1" } }],
    };
    // JSON Graph Format: edges name their ends `source` and `target`.
    const jgf = {
      graph: {
        nodes: [{ id: "a" }, { id: "b" }, { id: "c" }],
        edges: [
          { source: "a", target: "b" },
          { source: "b", target: "c" },
        ],
      },
    };
    expect(graphOfResult(JSON.stringify(connection))).toBeNull();
    expect(graphOfResult(JSON.stringify(jgf))).toBeNull();
  });

  it("finds no graph in text, other JSON, broken JSON or a one-node graph", () => {
    for (const text of [
      "",
      "plain words",
      "[1, 2]",
      '{"facts": []}',
      '{"graph": {"nodes": "x", "edges": []}}',
      '{"graph": {"nodes": [{"id": "a"}], "edges": []}}',
      '{"graph": ',
    ]) {
      expect(graphOfResult(text), text).toBeNull();
    }
  });

  it("caps a large graph at what a call can draw", () => {
    const nodes = Array.from({ length: MAX_NODES + 40 }, (_, i) => ({
      id: `n${i}`,
      label: `n${i}`,
    }));
    const edges = chain(nodes.map((n) => n.id));
    expect(graphOfResult(JSON.stringify({ graph: { nodes, edges } }))?.nodes).toHaveLength(
      MAX_NODES,
    );
  });
});

// A chain n0 → n1 → … with one edge per hop.
const chain = (ids: string[]) =>
  ids.slice(1).map((id, i) => ({ from: ids[i], to: id, type: "next" }));
const ids = (n: number, prefix = "n") => Array.from({ length: n }, (_, i) => `${prefix}${i}`);

describe("graphOfResult keeps a path whole or not at all", () => {
  it("keeps the best path when it runs through a node past the cap, and drops another node instead", () => {
    const nodes = ids(MAX_NODES + 1).map((id) => ({ id, label: id }));
    const best = ["n0", `n${MAX_NODES}`, "n1"];
    const g = graphOfResult(
      JSON.stringify({ graph: { nodes, edges: chain(best), paths: [{ nodes: best }] } }),
    );
    expect(g?.nodes).toHaveLength(MAX_NODES);
    expect(bestPath(g ?? { nodes: [], edges: [], paths: [] })).toEqual(best);
    expect(g?.edges.filter((e) => e.path === 0)).toHaveLength(2);
    expect(g?.nodes.some((n) => n.id === `n${MAX_NODES}`)).toBe(true);
  });

  it("keeps the best path's hops when other edges come first and fill the cap", () => {
    const nodes = ids(20).map((id) => ({ id, label: id }));
    const filler = Array.from({ length: MAX_EDGES + 10 }, (_, i) => ({
      from: `n${2 + (i % 9)}`,
      to: `n${11 + (i % 9)}`,
      type: `r${i}`,
    }));
    const best = ["n0", "n19", "n1"];
    const g = graphOfResult(
      JSON.stringify({
        graph: { nodes, edges: [...filler, ...chain(best)], paths: [{ nodes: best }] },
      }),
    );
    expect(g?.edges).toHaveLength(MAX_EDGES);
    expect(g && bestPath(g)).toEqual(best);
    expect(g?.edges.filter((e) => e.path === 0).map((e) => [e.from, e.to])).toEqual([
      ["n0", "n19"],
      ["n19", "n1"],
    ]);
  });

  it("drops a best path too long to draw, and labels no other path best", () => {
    const long = ids(MAX_NODES + 5);
    const alt = ["n0", "x", `n${MAX_NODES + 4}`];
    const g = graphOfResult(
      JSON.stringify({
        graph: {
          nodes: [...long, "x"].map((id) => ({ id, label: id })),
          edges: [...chain(long), ...chain(alt)],
          paths: [{ nodes: long }, { nodes: alt }],
        },
      }),
    );
    if (!g) throw new Error("no graph");
    expect(bestPath(g)).toBeUndefined();
    expect(g.paths).toEqual([{ rank: 1, nodes: alt }]);
    expect(g.edges.some((e) => e.path === 0)).toBe(false);
    expect(g.edges.filter((e) => e.path === 1)).toHaveLength(2);
    expect(pathCaption(g)).toBeUndefined();
  });

  it("drops a path with an unknown node, a node twice, or a hop with no edge", () => {
    const nodes = ["a", "b", "c"].map((id) => ({ id, label: id }));
    for (const p of [
      ["a", "gone", "b"],
      ["a", "b", "a"],
      ["a", "c"],
    ]) {
      const g = graphOfResult(
        JSON.stringify({ graph: { nodes, edges: chain(["a", "b", "c"]), paths: [{ nodes: p }] } }),
      );
      expect(g?.paths, p.join(",")).toEqual([]);
      expect(g?.edges.some((e) => e.path !== undefined)).toBe(false);
    }
  });
});

describe("pathCaption", () => {
  it("names at most six steps of bounded length, however long the path and its names", () => {
    const long = ids(40);
    const name = "x".repeat(50_000);
    const g = graphOfResult(
      JSON.stringify({
        graph: {
          nodes: long.map((id) => ({ id, label: `${id} ${name}` })),
          edges: chain(long),
          paths: [{ nodes: long }],
        },
      }),
    );
    if (!g) throw new Error("no graph");
    expect(g.nodes.every((n) => n.label.length <= MAX_LABEL)).toBe(true);
    const c = pathCaption(g, 6, 22);
    expect(c?.hidden).toBe(34);
    expect(c?.text.split(" → ")).toHaveLength(7); // three, the gap, three
    expect(c?.text.split(" → ")[3]).toBe("…");
    expect(c?.text.length).toBeLessThanOrEqual(7 * 22 + 6 * 3);
  });

  it("names a short path in full", () => {
    const g = graphOfResult(JSON.stringify(kg));
    expect(g && pathCaption(g)).toEqual({ text: "Ledger → api-proxy", hidden: 0 });
  });
});

describe("webUrl", () => {
  it("links only http and https", () => {
    expect(webUrl("https://x.test/a")).toBe("https://x.test/a");
    expect(webUrl("HTTP://x.test")).toBe("HTTP://x.test");
    for (const u of ["javascript:alert(1)", "data:text/html,x", "//x.test", 3, undefined]) {
      expect(webUrl(u)).toBeUndefined();
    }
  });
});

describe("layoutGraph", () => {
  it("gives each of five alternative paths its own place inside the box", () => {
    for (const inner of [1, 2])
      for (const [w, h] of [
        [720, 280],
        [560, 280],
        [320, 300],
      ] as const) {
        const alts = Array.from({ length: 5 }, (_, k) => ids(inner, `p${k}_`));
        const paths = [["a", "z"], ...alts.map((mid) => ["a", ...mid, "z"])];
        const g = graphOfResult(
          JSON.stringify({
            graph: {
              nodes: ["a", "z", ...alts.flat()].map((id) => ({ id, label: id })),
              edges: paths.flatMap(chain),
              paths: paths.map((nodes) => ({ nodes })),
            },
          }),
        );
        if (!g) throw new Error("no graph");
        expect(g.paths).toHaveLength(6);
        const pos = layoutGraph(g, w, h);
        const fixed = paths.flat().map((id) => pos.get(id));
        const points = new Set(fixed.map((p) => `${p?.x},${p?.y}`));
        expect(points.size, `${inner} inner at ${w}x${h}`).toBe(new Set(paths.flat()).size);
        for (const p of fixed) expect(p && p.y >= 24 && p.y <= h - 24).toBe(true);
      }
  });

  it("runs the best path left to right across the middle, the same way every time, inside the box", () => {
    const g = graphOfResult(JSON.stringify(kg));
    if (!g) throw new Error("no graph");
    const a = layoutGraph(g, 560, 280);
    expect([...layoutGraph(g, 560, 280)]).toEqual([...a]);
    const ledger = a.get("e1");
    const proxy = a.get("e2");
    expect(ledger?.y).toBe(140);
    expect(proxy?.y).toBe(140);
    expect((ledger?.x ?? 0) < (proxy?.x ?? 0)).toBe(true);
    // The second path has a lane of its own, off the best path's line.
    expect(a.get("gh:o/r#21")?.y).toBeLessThan(140);
    for (const p of a.values()) {
      expect(p.x >= 24 && p.x <= 536 && p.y >= 24 && p.y <= 256).toBe(true);
    }
  });
});
