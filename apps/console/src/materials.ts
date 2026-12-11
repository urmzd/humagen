import type { Corpus } from "./api.ts";
import { readerMode } from "./corpora.ts";
import type { FilesWhere, Route } from "./route.ts";
import type { Filter, Stored } from "./storage.ts";

/**
 * The one list of files, deliverables and knowledge (FilesPage.tsx): what
 * each filter keeps, read from what the API already returns. Nothing here
 * calls the API.
 */

type FilesRoute = Extract<Route, { page: "files" }>;
export type FileKind = Stored["kind"];

/** A search and three filters, from the page's address. */
export interface MaterialsFilter {
  q: string;
  where: "" | FilesWhere;
  /** The project `where: "project"` names; empty for any project. */
  project: string;
  /** Empty for anyone, `me`, `agents`, or one agent as `agent:<name>`. */
  by: string;
  /** Empty for any kind, `knowledge`, or a kind of file. */
  kind: string;
}

/** The filters an address names. An older link's tab reads as the filter it became. */
export function filterOf(route: FilesRoute): MaterialsFilter {
  const legacy =
    route.tab === "mine" || route.tab === "shared" || route.tab === "project"
      ? route.tab
      : undefined;
  const where = route.where ?? legacy ?? "";
  return {
    q: route.q ?? "",
    where,
    project: where === "project" ? (route.project ?? "") : "",
    by: route.by ?? (route.tab === "deliverables" ? "agents" : ""),
    kind: route.kind ?? "",
  };
}

/** A search or a filter is on, so an empty list is "nothing matches", not "nothing yet". */
export const narrowed = (f: MaterialsFilter) => !!(f.q.trim() || f.where || f.by || f.kind);

/** The agent `by` names, or empty. */
export const agentOf = (by: string) => (by.startsWith("agent:") ? by.slice(6) : "");

const has = (text: string, q: string) => text.toLowerCase().includes(q.trim().toLowerCase());

/** Who reads a corpus, as its card's tag says it. */
export type Reach = "onlyYou" | "everyone" | "shared" | "sharedWithYou";
export function reachOf(c: Pick<Corpus, "mine" | "readers">): Reach {
  const mode = readerMode(c.readers);
  if (mode === "workspace") return "everyone";
  if (!c.mine) return "sharedWithYou";
  return mode === "me" ? "onlyYou" : "shared";
}

/** The corpora a filter keeps. A person makes a corpus; no agent does. */
export function keepCorpus(f: MaterialsFilter): (c: Corpus) => boolean {
  return (c) => {
    if (f.kind && f.kind !== "knowledge") return false;
    if (f.by && f.by !== "me") return false;
    if (f.by === "me" && !c.mine) return false;
    if (f.where === "mine" && !c.mine) return false;
    if (f.where === "shared" && c.mine) return false;
    if (f.where === "sent" && !(c.mine && readerMode(c.readers) !== "me")) return false;
    if (
      f.where === "project" &&
      !c.readers.some((r) => r.kind === "project" && (!f.project || r.name === f.project))
    )
      return false;
    return !f.q.trim() || has(`${c.title ?? ""} ${c.name} ${c.description ?? ""}`, f.q);
  };
}

/** One file on the list: in My Files, a project's files, or a version shared with or by you. */
export interface FileItem {
  key: string;
  path: string;
  where: FilesWhere;
  project?: string;
  /** Who shared it with you, or whom you shared it with. */
  person?: string;
  size?: number;
  version?: number;
  /** The share, for a file shared with or by you. */
  share?: string;
  kind: FileKind;
}

// The platform's kinds by type (internal/platform/sandbox.go artifactKind), by extension here.
const BY_EXTENSION: Record<string, FileKind> = {
  doc: "document",
  docx: "document",
  odt: "document",
  rtf: "document",
  md: "document",
  markdown: "document",
  txt: "document",
  ppt: "presentation",
  pptx: "presentation",
  odp: "presentation",
  key: "presentation",
  xls: "spreadsheet",
  xlsx: "spreadsheet",
  ods: "spreadsheet",
  csv: "spreadsheet",
  tsv: "spreadsheet",
  pdf: "pdf",
  html: "html",
  htm: "html",
  png: "image",
  jpg: "image",
  jpeg: "image",
  gif: "image",
  webp: "image",
  svg: "image",
  avif: "image",
  json: "data",
  xml: "data",
  yaml: "data",
  yml: "data",
  zip: "archive",
  gz: "archive",
  tgz: "archive",
  tar: "archive",
  "7z": "archive",
  js: "code",
  jsx: "code",
  ts: "code",
  tsx: "code",
  py: "code",
  go: "code",
  rs: "code",
  java: "code",
  rb: "code",
  sh: "code",
  css: "code",
  sql: "code",
  c: "code",
  h: "code",
  cpp: "code",
};

/** A file's kind by its extension. A name with none is a document, as the platform reads it. */
export function kindOfPath(path: string): FileKind {
  const name = path.split("/").pop() ?? path;
  const dot = name.lastIndexOf(".");
  if (dot <= 0) return "document";
  return BY_EXTENSION[name.slice(dot + 1).toLowerCase()] ?? "data";
}

/**
 * The files a filter keeps. Everywhere is your files, your projects' and
 * those shared with you; a version you shared shows under Shared by me.
 */
export function keepFile(f: MaterialsFilter): (item: FileItem) => boolean {
  return (item) => {
    if (f.kind && f.kind !== item.kind) return false;
    if (f.by && f.by !== "me") return false;
    if (f.by === "me" && item.where !== "mine" && item.where !== "sent") return false;
    if (!f.where ? item.where === "sent" : f.where !== item.where) return false;
    if (f.where === "project" && f.project && item.project !== f.project) return false;
    return !f.q.trim() || has(item.path, f.q);
  };
}

/** Whether any deliverable can match: an agent makes each, in a project. */
export function deliverablesMatch(f: MaterialsFilter, personalProject?: string): boolean {
  if (f.kind === "knowledge" || f.by === "me") return false;
  if (f.where === "shared" || f.where === "sent") return false;
  return f.where !== "mine" || !!personalProject;
}

/** The platform's deliverable filter for these filters. Yours are those of your personal project. */
export function deliverableFilter(f: MaterialsFilter, q: string, personalProject?: string): Filter {
  return {
    project: f.where === "mine" ? (personalProject ?? "") : f.where === "project" ? f.project : "",
    agent: agentOf(f.by),
    kind: f.kind,
    q: q.trim(),
  };
}
