import { useCallback, useRef, useState } from "react";

/**
 * Choosing several in any list (DES-176). `ids` are the rows in the order on
 * screen, so Shift picks everything between two of them. A choice belongs to
 * one view, named by `scope`: another filter or view ends it, a live refresh
 * does not, and a row that leaves the list leaves the choice.
 *
 * Picking a row starts it and unpicking the last one ends it. `start` opens
 * it with nothing picked, for a Select button or menu item, and then only
 * `clear` ends it.
 */
export function useSelection(ids: string[], scope = "") {
  const [started, setStarted] = useState(false);
  const [chosen, setChosen] = useState<Set<string>>(() => new Set());
  const anchor = useRef<string | undefined>(undefined);
  // The view on screen now, for an action that finishes after it changed.
  const latest = useRef(scope);
  latest.current = scope;
  // Reset while rendering, not in an effect: an effect also runs after the
  // first render, and one still pending as a person picks a row wipes it.
  const [of, setOf] = useState(scope);
  if (of !== scope) {
    setOf(scope);
    setStarted(false);
    setChosen(new Set());
    anchor.current = undefined;
  }
  const clear = useCallback(() => {
    anchor.current = undefined;
    setChosen(new Set());
    setStarted(false);
  }, []);
  const picked = of === scope ? ids.filter((id) => chosen.has(id)) : [];
  const active = of === scope && (started || picked.length > 0);
  const all = picked.length > 0 && picked.length === ids.length;
  const remember = (id: string) => {
    anchor.current = id;
  };
  const select = (id: string, range = false, checked = !chosen.has(id)) => {
    const end = ids.indexOf(id);
    if (end === -1) return;
    const start = range && anchor.current ? ids.indexOf(anchor.current) : -1;
    if (start === -1) remember(id);
    const next = new Set(picked);
    if (start !== -1) {
      for (const item of ids.slice(Math.min(start, end), Math.max(start, end) + 1)) {
        next.add(item);
      }
    } else if (checked) next.add(id);
    else next.delete(id);
    setChosen(next);
  };
  const selectAll = () => {
    anchor.current = undefined;
    setChosen(new Set(all ? [] : ids));
  };
  /** Drops what an action finished with, and ends the choice when nothing is left. */
  const complete = (succeeded: string[]) => {
    if (latest.current !== scope) return;
    const remaining = picked.filter((id) => !succeeded.includes(id));
    if (remaining.length > 0) setChosen(new Set(remaining));
    else clear();
  };
  return {
    active,
    all,
    picked,
    has: (id: string) => of === scope && chosen.has(id),
    clear,
    complete,
    remember,
    select,
    selectAll,
    start: () => setStarted(true),
  };
}
