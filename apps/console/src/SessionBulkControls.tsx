import { defaultCopy } from "@humagen/components";
import { ArchiveIcon, PinIcon, ProjectIcon, TrashIcon } from "@humagen/renderweb";
import { Button } from "@humagen/renderweb/ui/button";
import { Modal, SelectionBar, UndoNote, useMedia } from "@humagen/web";
import { type ReactNode, useRef, useState } from "react";
import type { ProjectView } from "./api.ts";
import { ProjectChoices } from "./ProjectPicker.tsx";
import { StopMark } from "./sessionStops.tsx";
import { MoreMenu, Problem } from "./ui.tsx";

const words = defaultCopy.sessionSelection;
type Action = "archive" | "restore" | "pin" | "move" | "delete" | "stop";

export type BulkSessionAction = (
  action: Action,
  id: string,
  destination?: string,
) => Promise<unknown>;

export interface SessionBulk {
  /** The view it acts on: another one drops what the last action said. */
  scope: string;
  visible: boolean;
  picked: string[];
  all: boolean;
  projects: ProjectView[];
  canWrite: boolean;
  canPin: boolean;
  onAll: () => void;
  onClear: () => void;
  onComplete: (ids: string[]) => void;
  onBusy: (busy: boolean) => void;
  act: BulkSessionAction;
  /**
   * Which sessions still have work going. Given, with `canWrite`, the menu
   * offers Stop for the picked ones that do; each row says Stopping itself.
   */
  live?: (id: string) => boolean;
  /**
   * The bar has no room for Archive's name beside a finger's 44px targets, so
   * Archive is under ⋮, where it is named: touch has no hover to say it.
   */
  tight?: boolean;
}

/**
 * The shared selection bar with what can be done to sessions, Archive in
 * reach and the rest under ⋮, and apart from it what the last action did,
 * with its Undo, which stays when the bar goes.
 */
export function useSessionBulk({
  scope,
  visible,
  picked,
  all,
  projects,
  canWrite,
  canPin,
  onAll,
  onClear,
  onComplete,
  onBusy,
  act,
  live,
  tight = false,
}: SessionBulk): { bar: ReactNode; notes: ReactNode } {
  const [busy, setBusy] = useState(false);
  const inFlight = useRef(false);
  const [prompt, setPrompt] = useState<{ action: "move" | "delete"; ids: string[] }>();
  const [notice, setNotice] = useState<string>();
  const [problem, setProblem] = useState<string>();
  const [undo, setUndo] = useState<string[]>([]);
  const latest = useRef(scope);
  latest.current = scope;
  const [of, setOf] = useState(scope);
  if (of !== scope) {
    setOf(scope);
    setPrompt(undefined);
    setNotice(undefined);
    setProblem(undefined);
    setUndo([]);
  }
  const run = async (action: Action, ids = picked, destination?: string) => {
    if (inFlight.current || ids.length === 0) return;
    inFlight.current = true;
    setBusy(true);
    onBusy(true);
    setPrompt(undefined);
    setNotice(undefined);
    setProblem(undefined);
    setUndo([]);
    const succeeded: string[] = [];
    const failed: string[] = [];
    let reason = "";
    for (const id of ids) {
      try {
        await act(action, id, destination);
        succeeded.push(id);
      } catch (error) {
        failed.push(id);
        if (!reason && error instanceof Error) reason = error.message;
      }
    }
    if (action !== "restore") onComplete(succeeded);
    if (latest.current === scope) {
      if (action === "archive") setUndo(succeeded);
      if (action === "restore") setUndo(failed);
      if (succeeded.length) setNotice(words.result[action](succeeded.length));
      if (failed.length) setProblem(words.failed(failed.length, reason));
    }
    inFlight.current = false;
    setBusy(false);
    onBusy(false);
  };
  const count = picked.length;
  const going = live && canWrite ? picked.filter(live) : [];
  const archive = {
    label: words.archive,
    icon: <ArchiveIcon size={16} />,
    onSelect: () => void run("archive"),
  };
  const more = [
    ...(tight ? [{ ...archive, disabled: busy }] : []),
    ...(going.length
      ? [
          {
            label: words.stop(going.length),
            disabled: busy,
            icon: <StopMark />,
            onSelect: () => void run("stop", going),
          },
        ]
      : []),
    ...(canPin
      ? [
          {
            label: words.pin(count),
            disabled: busy,
            icon: <PinIcon size={16} />,
            onSelect: () => void run("pin"),
          },
        ]
      : []),
    ...(canWrite && projects.length
      ? [
          {
            label: words.move(count),
            disabled: busy,
            icon: <ProjectIcon size={16} />,
            onSelect: () => setPrompt({ action: "move", ids: picked }),
          },
        ]
      : []),
    ...(canWrite
      ? [
          {
            label: words.remove(count),
            disabled: busy,
            icon: <TrashIcon size={16} />,
            destructive: true,
            onSelect: () => setPrompt({ action: "delete", ids: picked }),
          },
        ]
      : []),
  ];
  const bar = visible ? (
    <SelectionBar
      label={words.actions}
      prompt={words.prompt}
      count={count}
      all={all}
      allLabel={words.selectLoaded}
      busy={busy}
      status={words.updating}
      onAll={onAll}
      onClear={onClear}
      actions={tight ? [] : [archive]}
      more={more.length > 0 && count > 0 ? <MoreMenu label={words.more} items={more} /> : undefined}
    />
  ) : null;
  const notes = (
    <>
      {notice && (
        <UndoNote
          busy={busy}
          onUndo={undo.length > 0 ? () => void run("restore", undo) : undefined}
          onDismiss={() => {
            setNotice(undefined);
            setUndo([]);
          }}
        >
          {notice}
        </UndoNote>
      )}
      <Problem message={problem ?? null} />
      {prompt?.action === "move" && (
        <Modal title={words.move(prompt.ids.length)} onClose={() => setPrompt(undefined)}>
          <div className="p-4">
            <ProjectChoices
              projects={projects}
              value={null}
              canCreate={false}
              onCreated={() => {}}
              close={() => setPrompt(undefined)}
              onChange={(project) => void run("move", prompt.ids, project)}
            />
          </div>
        </Modal>
      )}
      {prompt?.action === "delete" && (
        <Modal title={words.remove(prompt.ids.length)} onClose={() => setPrompt(undefined)}>
          <div className="flex flex-col gap-4 p-5">
            <p className="text-aui-sm">{words.deletionApproval}</p>
            <div className="flex flex-wrap justify-end gap-2">
              <Button variant="outline" onClick={() => setPrompt(undefined)}>
                {words.cancel}
              </Button>
              <Button variant="destructive" onClick={() => void run("delete", prompt.ids)}>
                {words.confirmDelete}
              </Button>
            </div>
          </div>
        </Modal>
      )}
    </>
  );
  return { bar, notes };
}

/** Both together, for the sidebar, which reads this file when a selection starts. */
export function SessionBulkControls(props: SessionBulk) {
  // A phone's bar is along the bottom edge, with room for each name.
  const tight = useMedia("(pointer: coarse) and (min-width: 48rem)");
  const { bar, notes } = useSessionBulk({ ...props, tight });
  return (
    <>
      {bar}
      {notes}
    </>
  );
}
