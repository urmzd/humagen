import { defaultCopy } from "@humagen/components";
import { FileIcon, ForkIcon, LayersIcon } from "@humagen/renderweb";
import { Button } from "@humagen/renderweb/ui/button";
import { type ComponentType, type ReactNode, useEffect, useRef, useState } from "react";
import { PANE_ICONS } from "./PaneStrip.tsx";
import type { PaneKind } from "./pane.ts";
import { pullsOf } from "./sessionContext.ts";
import { SearchField } from "./ui.tsx";
import { WORKBENCH_TABS, type WorkbenchTabProps } from "./workbench.ts";
import { workspaceFiles } from "./workspace-files.ts";

const words = defaultCopy.workbench.newTab;

/** How many of a list show before the rest wait for a narrower search. */
const SHOWN = 8;
const SECTIONS: PaneKind[] = ["files", "artifacts", "scratchpads", "sandboxes", "memories"];

interface Row {
  key: string;
  label: string;
  /** Read after the label and more quietly: a file's folder. */
  detail?: string;
  icon: ComponentType<{ size?: number }>;
  onOpen: () => void;
}

/**
 * New Tab: everything the session's pane can show, under one search. What it
 * made comes with what it can open, so a file or a pull request is one step
 * away, whichever part of the pane it lives in (DES-188).
 */
export function WorkbenchNewTab({
  thread,
  summary,
  openTab,
  openFile,
  openWorkspace,
  ...session
}: WorkbenchTabProps) {
  const [query, setQuery] = useState("");
  const [files, setFiles] = useState<string[]>();
  const [failed, setFailed] = useState(false);
  const field = useRef<HTMLInputElement>(null);
  const root = useRef<HTMLDivElement>(null);
  useEffect(() => {
    // A keyboard on the glass would cover the list it is meant to search.
    if (!window.matchMedia?.("(pointer: coarse)").matches) field.current?.focus();
  }, []);
  useEffect(() => {
    let live = true;
    workspaceFiles.list(thread).then(
      (list) => live && setFiles(list.files.map((file) => file.path)),
      () => live && setFailed(true),
    );
    return () => {
      live = false;
    };
  }, [thread]);

  const available = { ...session, thread, summary };
  const views: Row[] = [
    ...(openWorkspace
      ? SECTIONS.map((kind) => ({
          key: kind,
          label: defaultCopy.workspace.pane.kind[kind],
          icon: PANE_ICONS[kind],
          onOpen: () => openWorkspace({ kind }),
        }))
      : []),
    ...WORKBENCH_TABS.filter(
      (tab) => tab.id !== "new" && tab.id !== "details" && (tab.available?.(available) ?? true),
    ).map((tab) => ({
      key: tab.id,
      label: tab.label,
      icon: tab.icon,
      onOpen: () => openTab(tab.id),
    })),
  ];
  const artifacts: Row[] = (summary?.outputs ?? []).flatMap((output) => {
    const id = output.artifactId;
    return id && openFile
      ? [
          {
            key: output.key,
            label: output.title,
            detail: output.type,
            icon: LayersIcon,
            onOpen: () => openFile(id),
          },
        ]
      : [];
  });
  const pulls: Row[] = openWorkspace
    ? pullsOf(summary).map((pull) => ({
        key: pull.url,
        label: words.pull(pull.repo, pull.number),
        icon: ForkIcon,
        onOpen: () => openWorkspace({ kind: "pull", ref: `${pull.repo}/${pull.number}` }),
      }))
    : [];
  const working: Row[] = openWorkspace
    ? (files ?? []).map((path) => {
        const cut = path.lastIndexOf("/");
        return {
          key: path,
          label: path.slice(cut + 1),
          detail: cut > 0 ? path.slice(0, cut) : undefined,
          icon: FileIcon,
          onOpen: () => openWorkspace({ kind: "file", ref: path }),
        };
      })
    : [];

  const asked = query.trim().toLowerCase();
  const matching = (rows: Row[]) =>
    asked
      ? rows.filter((row) => `${row.detail ?? ""}/${row.label}`.toLowerCase().includes(asked))
      : rows;
  const groups = [
    { name: words.open, rows: matching(views) },
    { name: words.artifacts, rows: matching(artifacts) },
    { name: words.pulls, rows: matching(pulls) },
    { name: words.files, rows: matching(working) },
  ].filter((group) => group.rows.length > 0);

  /** The arrows go through the results, and up from the first is the search again. */
  const step = (by: 1 | -1) => {
    const rows = [...(root.current?.querySelectorAll<HTMLElement>("[data-row]") ?? [])];
    const at = rows.indexOf(document.activeElement as HTMLElement);
    if (at + by < 0) field.current?.focus();
    else rows[Math.min(at + by, rows.length - 1)]?.focus();
  };
  return (
    // biome-ignore lint/a11y/noNoninteractiveElementInteractions: the arrows move between the controls inside
    <div
      ref={root}
      data-slot="new-tab"
      className="mx-auto flex w-full max-w-xl flex-col gap-6 pt-2"
      onKeyDown={(event) => {
        if (event.key !== "ArrowDown" && event.key !== "ArrowUp") return;
        event.preventDefault();
        step(event.key === "ArrowDown" ? 1 : -1);
      }}
    >
      <SearchField
        label={words.search}
        placeholder={words.search}
        value={query}
        onChange={setQuery}
        inputRef={field}
        inputProps={{
          onKeyDown: (event) => {
            if (event.key !== "Enter") return;
            event.preventDefault();
            groups[0]?.rows[0]?.onOpen();
          },
        }}
      />
      {groups.map((group) => (
        <Group key={group.name} name={group.name}>
          {group.rows.slice(0, SHOWN).map((row) => (
            <li key={row.key} className="min-w-0">
              <Button
                variant="ghost"
                data-row
                onClick={row.onOpen}
                className="h-auto min-h-9 w-full min-w-0 justify-start gap-2.5 px-2 font-normal pointer-coarse:min-h-11"
              >
                <span aria-hidden className="shrink-0 text-aui-muted">
                  <row.icon size={16} />
                </span>
                <span className="min-w-0 truncate">{row.label}</span>
                {row.detail && (
                  <span className="min-w-0 flex-1 truncate text-aui-muted text-aui-xs">
                    {row.detail}
                  </span>
                )}
              </Button>
            </li>
          ))}
          {group.rows.length > SHOWN && (
            <li className="px-2 pt-1 text-aui-muted text-aui-xs">
              {words.more(group.rows.length - SHOWN)}
            </li>
          )}
        </Group>
      ))}
      {asked && groups.length === 0 && (
        <p role="status" className="px-2 text-aui-muted text-aui-sm">
          {words.none(query.trim())}
        </p>
      )}
      {failed && <p className="px-2 text-aui-muted text-aui-xs">{words.filesFailed}</p>}
    </div>
  );
}

function Group({ name, children }: { name: string; children: ReactNode }) {
  return (
    <section aria-label={name} className="flex min-w-0 flex-col gap-1">
      <h3 className="px-2 font-medium text-aui-muted text-aui-xs">{name}</h3>
      <ul className="flex min-w-0 flex-col">{children}</ul>
    </section>
  );
}
