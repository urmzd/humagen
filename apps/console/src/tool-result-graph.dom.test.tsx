import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { defaultCopy } from "@humagen/components";
import { emptyTurn, graphOfResult } from "@humagen/core";
import { WebSurface } from "@humagen/renderweb";
import { AgentMessage, ResultGraph } from "@humagen/web";
import { cleanup, render, screen } from "@testing-library/react";

// A graph a tool returned, drawn in its call: named for what it shows and
// its best path, sources as links in a new tab, and the tool's full view.

afterEach(cleanup);

const graph = graphOfResult(
  JSON.stringify({
    graph: {
      nodes: [
        { id: "e1", label: "Ledger", type: "Service", role: "endpoint" },
        {
          id: "gh:o/r#21",
          label: "Read Ledger through the api-proxy",
          type: "pull_request",
          url: "https://github.com/o/r/pull/21",
        },
        { id: "e2", label: "api-proxy", type: "Service", role: "endpoint" },
      ],
      edges: [
        { from: "gh:o/r#21", to: "e1", type: "mentions", path: 0 },
        { from: "gh:o/r#21", to: "e2", type: "mentions", path: 0 },
      ],
      paths: [{ nodes: ["e1", "gh:o/r#21", "e2"] }],
      view_url: "http://127.0.0.1:8392/graph#trace=ab12",
    },
  }),
);

test("the drawing is named by its size and best path, links its sources, and opens the full graph", () => {
  assert.ok(graph);
  render(<ResultGraph graph={graph} words={defaultCopy.trace.graph} />);
  const img = screen.getByRole("group", { name: /^Graph of/ });
  assert.equal(
    img.getAttribute("aria-label"),
    "Graph of 3 nodes and 2 links. Best path: Ledger → Read Ledger through the api-proxy → api-proxy",
  );
  // The drawing is a group, not an image, so its links are announced as links.
  const source = screen.getByRole("link", { name: "Read Ledger through the api-proxy" });
  assert.equal(source.getAttribute("href"), "https://github.com/o/r/pull/21");
  assert.ok(img.contains(source));
  assert.ok(source);
  assert.equal(source.getAttribute("target"), "_blank");
  assert.equal(source.getAttribute("rel"), "noopener noreferrer");
  const full = screen.getByRole("link", { name: "Open the full graph" });
  assert.equal(full.getAttribute("href"), "http://127.0.0.1:8392/graph#trace=ab12");
  assert.equal(document.querySelectorAll('[data-path="0"]').length, 2);
  assert.equal(
    document.querySelector('[data-path="0"] title')?.textContent,
    "Read Ledger through the api-proxy mentions Ledger",
  );
});

const chainOf = (ids: string[]) =>
  ids.slice(1).map((id, i) => ({ from: ids[i], to: id, type: "next" }));

test("a long best path is captioned by a few short names and says how many it leaves out", () => {
  const ids = Array.from({ length: 40 }, (_, i) => `n${i}`);
  const long = graphOfResult(
    JSON.stringify({
      graph: {
        nodes: ids.map((id) => ({ id, label: `${id} ${"x".repeat(10_000)}` })),
        edges: chainOf(ids),
        paths: [{ nodes: ids }],
      },
    }),
  );
  assert.ok(long);
  render(<ResultGraph graph={long} words={defaultCopy.trace.graph} />);
  const shown = screen.getByTestId("tool-result-graph-path").textContent ?? "";
  const spoken = screen.getByRole("group", { name: /^Graph of/ }).getAttribute("aria-label") ?? "";
  for (const text of [shown, spoken]) {
    assert.match(text, / → … → /);
    assert.match(text, /\(34 more steps not shown\)/);
    assert.ok(text.length < 400, `${text.length} characters`);
  }
});

test("a best path cut by the caps is not drawn or named as the best path", () => {
  const ids = Array.from({ length: 70 }, (_, i) => `n${i}`);
  const cut = graphOfResult(
    JSON.stringify({
      graph: {
        nodes: ids.map((id) => ({ id, label: id })),
        edges: chainOf(ids),
        paths: [{ nodes: ids }],
      },
    }),
  );
  assert.ok(cut);
  render(<ResultGraph graph={cut} words={defaultCopy.trace.graph} />);
  assert.equal(screen.queryByTestId("tool-result-graph-path"), null);
  assert.doesNotMatch(
    screen.getByRole("group", { name: /^Graph of/ }).getAttribute("aria-label") ?? "",
    /Best path/,
  );
  assert.equal(document.querySelectorAll('[data-path="0"]').length, 0);
});

test("a completed tool call displays its graph and its citations in the transcript", () => {
  const turn = emptyTurn("graph-turn", { name: "researcher" });
  turn.status = "done";
  turn.tasks = [
    {
      id: "graph-task",
      status: "complete",
      title: "Search for evidence",
      output: JSON.stringify({
        nodes: [
          { id: "document", label: "Document" },
          { id: "topic", label: "Topic" },
        ],
        edges: [{ from: "document", to: "topic" }],
      }),
      sources: [
        { id: "reference", title: "Reference document", url: "https://example.test/reference" },
      ],
    },
  ];
  render(
    <WebSurface onAction={() => {}}>
      <AgentMessage turn={turn} disclaimer={false} />
    </WebSurface>,
  );
  assert.ok(screen.getByRole("group", { name: "Graph of 2 nodes and 1 link" }));
  assert.ok(screen.getByText("Reference document"));
});
