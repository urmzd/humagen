import assert from "node:assert/strict";
import { test } from "node:test";
import type { Corpus } from "./api.ts";
import {
  deliverableFilter,
  deliverablesMatch,
  type FileItem,
  filterOf,
  keepCorpus,
  keepFile,
  kindOfPath,
  type MaterialsFilter,
  narrowed,
  reachOf,
} from "./materials.ts";

const all: MaterialsFilter = { q: "", where: "", project: "", by: "", kind: "" };
const corpus = (c: Partial<Corpus>): Corpus => ({
  name: "c",
  owner: "dev",
  readers: [],
  members: [],
  agents: [],
  label: "internal",
  links: "isolated",
  created_at: "",
  updated_at: "",
  version: 1,
  mine: true,
  ...c,
});
const file = (f: Partial<FileItem>): FileItem => ({
  key: f.path ?? "f",
  path: "notes.md",
  where: "mine",
  kind: "document",
  ...f,
});

test("an older Files tab reads as the filter it became", () => {
  assert.deepEqual(filterOf({ page: "files" }), all);
  assert.equal(filterOf({ page: "files", tab: "mine" }).where, "mine");
  assert.equal(filterOf({ page: "files", tab: "shared" }).where, "shared");
  assert.deepEqual(filterOf({ page: "files", tab: "project", project: "Sales" }), {
    ...all,
    where: "project",
    project: "Sales",
  });
  assert.equal(filterOf({ page: "files", tab: "deliverables" }).by, "agents");
  // A project counts only under a project.
  assert.equal(filterOf({ page: "files", where: "mine", project: "Sales" }).project, "");
  assert.equal(narrowed(all), false);
  assert.equal(narrowed({ ...all, q: "  " }), false);
  assert.equal(narrowed({ ...all, kind: "knowledge" }), true);
});

test("a file's kind is the platform's, by its extension", () => {
  assert.equal(kindOfPath("notes/plan.md"), "document");
  assert.equal(kindOfPath("README"), "document");
  assert.equal(kindOfPath("Q4 budget.XLSX"), "spreadsheet");
  assert.equal(kindOfPath("rows.csv"), "spreadsheet");
  assert.equal(kindOfPath("deck.pptx"), "presentation");
  assert.equal(kindOfPath("logo.png"), "image");
  assert.equal(kindOfPath("report.pdf"), "pdf");
  assert.equal(kindOfPath("src/main.go"), "code");
  assert.equal(kindOfPath("export.zip"), "archive");
  assert.equal(kindOfPath("blob.bin"), "data");
  // A leading dot is a hidden name, not an extension.
  assert.equal(kindOfPath(".env"), "document");
});

test("a corpus's tag says who reads it", () => {
  assert.equal(reachOf({ mine: true, readers: [] }), "onlyYou");
  assert.equal(reachOf({ mine: true, readers: [{ kind: "workspace" }] }), "everyone");
  assert.equal(reachOf({ mine: false, readers: [{ kind: "workspace" }] }), "everyone");
  assert.equal(reachOf({ mine: true, readers: [{ kind: "project", name: "sales" }] }), "shared");
  assert.equal(
    reachOf({ mine: false, readers: [{ kind: "person", name: "dev" }] }),
    "sharedWithYou",
  );
});

test("the filters keep corpora by where they live, who made them, their kind and name", () => {
  const mine = corpus({ name: "notes", title: "My notes" });
  const sent = corpus({ name: "handbook", readers: [{ kind: "workspace" }] });
  const theirs = corpus({
    name: "sales",
    title: "Sales playbook",
    mine: false,
    readers: [{ kind: "project", name: "sales" }],
  });
  const keep = (f: Partial<MaterialsFilter>) =>
    [mine, sent, theirs].filter(keepCorpus({ ...all, ...f })).map((c) => c.name);
  assert.deepEqual(keep({}), ["notes", "handbook", "sales"]);
  assert.deepEqual(keep({ where: "mine" }), ["notes", "handbook"]);
  assert.deepEqual(keep({ where: "shared" }), ["sales"]);
  assert.deepEqual(keep({ where: "sent" }), ["handbook"]);
  assert.deepEqual(keep({ where: "project", project: "sales" }), ["sales"]);
  assert.deepEqual(keep({ where: "project" }), ["sales"]);
  assert.deepEqual(keep({ by: "me" }), ["notes", "handbook"]);
  // No agent makes a corpus, and a corpus is no kind of file.
  assert.deepEqual(keep({ by: "agents" }), []);
  assert.deepEqual(keep({ by: "agent:writer" }), []);
  assert.deepEqual(keep({ kind: "knowledge" }), ["notes", "handbook", "sales"]);
  assert.deepEqual(keep({ kind: "document" }), []);
  assert.deepEqual(keep({ q: "PLAYBOOK" }), ["sales"]);
});

test("the filters keep files by where they live, who made them, their kind and name", () => {
  const items = [
    file({ path: "plan.md" }),
    file({ path: "budget.xlsx", kind: "spreadsheet" }),
    file({ path: "brief.docx", where: "project", project: "sales" }),
    file({ path: "pricing.pdf", where: "shared", person: "alice", kind: "pdf" }),
    file({ path: "plan.md", where: "sent", person: "bob" }),
  ];
  const keep = (f: Partial<MaterialsFilter>) =>
    items.filter(keepFile({ ...all, ...f })).map((i) => `${i.where}:${i.path}`);
  // Everywhere leaves out a copy you shared: the file itself is listed.
  assert.deepEqual(keep({}), [
    "mine:plan.md",
    "mine:budget.xlsx",
    "project:brief.docx",
    "shared:pricing.pdf",
  ]);
  assert.deepEqual(keep({ where: "sent" }), ["sent:plan.md"]);
  assert.deepEqual(keep({ where: "shared" }), ["shared:pricing.pdf"]);
  assert.deepEqual(keep({ where: "project", project: "sales" }), ["project:brief.docx"]);
  assert.deepEqual(keep({ where: "project", project: "ops" }), []);
  assert.deepEqual(keep({ by: "me" }), ["mine:plan.md", "mine:budget.xlsx"]);
  assert.deepEqual(keep({ by: "agents" }), []);
  assert.deepEqual(keep({ kind: "spreadsheet" }), ["mine:budget.xlsx"]);
  assert.deepEqual(keep({ kind: "knowledge" }), []);
  assert.deepEqual(keep({ q: "PRIC" }), ["shared:pricing.pdf"]);
});

test("deliverables are asked for only where one can match, with the platform's filters", () => {
  assert.equal(deliverablesMatch(all), true);
  assert.equal(deliverablesMatch({ ...all, kind: "knowledge" }), false);
  assert.equal(deliverablesMatch({ ...all, by: "me" }), false);
  assert.equal(deliverablesMatch({ ...all, where: "shared" }), false);
  assert.equal(deliverablesMatch({ ...all, where: "sent" }), false);
  // Yours are your personal project's, when there is one.
  assert.equal(deliverablesMatch({ ...all, where: "mine" }), false);
  assert.equal(deliverablesMatch({ ...all, where: "mine" }, "personal-dev"), true);
  assert.deepEqual(deliverableFilter({ ...all, where: "mine" }, " deck ", "personal-dev"), {
    project: "personal-dev",
    agent: "",
    kind: "",
    q: "deck",
  });
  assert.deepEqual(
    deliverableFilter(
      { ...all, where: "project", project: "sales", by: "agent:writer", kind: "presentation" },
      "",
    ),
    { project: "sales", agent: "writer", kind: "presentation", q: "" },
  );
});
