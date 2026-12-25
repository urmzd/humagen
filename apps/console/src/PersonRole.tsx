import { defaultCopy } from "@humagen/components";
import { UndoNote } from "@humagen/web";
import { useState } from "react";
import { ApiError } from "./api.ts";
import { setRole } from "./rolesApi.ts";
import { Menu, type Option } from "./ui.tsx";

const words = defaultCopy.directory;

/** One person's role, changed or about to be. */
export type RoleChange = {
  /** Their person ID, which sign-in gave them. */
  id: string;
  name: string;
  /** The role an admin gave them before, if any. */
  was?: string;
  /** The role they are given now, or none. */
  role?: string;
};

/**
 * Whether an admin may be offered a role for someone: only a person sign-in
 * gave an ID to is given one, and never a role that allows more than the
 * admin's own, given now or before.
 */
export function mayGive(toGive: string[] | undefined, id?: string, given?: string): boolean {
  return !!toGive?.length && !!id?.startsWith("person:") && (!given || toGive.includes(given));
}

/**
 * Changes roles for a list of people, one at a time: whose is being changed,
 * why the last change was refused, and what was just done, with the way back.
 */
export function useRoleChange(onChanged: (change: RoleChange) => void) {
  const [busy, setBusy] = useState<string | null>(null);
  const [problem, setProblem] = useState<{ id: string; message: string } | null>(null);
  const [done, setDone] = useState<(RoleChange & { mine?: boolean }) | null>(null);
  const change = (next: RoleChange, mine = false, undoing = false) => {
    if (busy) return;
    setBusy(next.id);
    setProblem(null);
    setRole(next.id, next.role)
      .then(() => {
        setDone(undoing ? null : { ...next, mine });
        onChanged(next);
      })
      .catch((e) =>
        setProblem({
          id: next.id,
          message: e instanceof ApiError ? e.message : words.give.failed,
        }),
      )
      .finally(() => setBusy(null));
  };
  const note = done && (
    <UndoNote
      busy={busy !== null}
      // An admin who gave up their own role may no longer put it back.
      onUndo={
        done.mine
          ? undefined
          : () => change({ ...done, was: done.role, role: done.was }, false, true)
      }
      onDismiss={() => setDone(null)}
    >
      {words.give.done(done.name, done.role && words.role([done.role]))}
    </UndoNote>
  );
  return { busy, problem, change, note };
}

/** Picks the role an admin gives a person: the ones they may give, and none once one is given. */
export function RolePicker({
  name,
  given,
  toGive,
  busy,
  onPick,
}: {
  name: string;
  given?: string;
  toGive: string[];
  busy: boolean;
  onPick: (role?: string) => void;
}) {
  const options: Option[] = toGive.map((role) => ({ value: role, label: words.role([role]) }));
  if (given) options.push({ value: "", label: words.give.remove });
  return (
    <Menu
      label={words.give.label(name)}
      value={given ?? ""}
      options={options}
      shows={given ? undefined : words.give.none}
      onChange={(role) => onPick(role || undefined)}
      disabled={busy}
      align="right"
      className="w-28 shrink-0"
    />
  );
}
