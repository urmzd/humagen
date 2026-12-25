import { useState } from "react";
import type { Opened } from "./lazy.tsx";

/** What a window that opens over the page is given: whether it is open, and how it is put away. */
export type OpenedWindow = Opened & { open: boolean; onClose: () => void };

/**
 * A window its control opens. It is drawn from the first press on, so its code
 * is read then, and kept while it is closed, so what was being written in it
 * is there when it opens again. `show` takes the press: a window gives focus
 * back to what had it, and Safari gives a pressed button none.
 */
export function useWindow(): {
  drawn: boolean;
  show: (press: { currentTarget: HTMLElement }) => void;
  props: OpenedWindow;
} {
  const [state, setState] = useState<"never" | "open" | "closed">("never");
  return {
    drawn: state !== "never",
    show: (press) => {
      press.currentTarget.focus({ preventScroll: true });
      setState("open");
    },
    props: {
      open: state === "open",
      onClose: () => setState("closed"),
      onUnavailable: () => setState("never"),
    },
  };
}
