import { useEffect, useRef } from "react";

/** How long a finger rests before it is a hold: under the 500ms in which a phone starts to select text. */
export const HOLD_MS = 450;
/** A finger that moves this far is scrolling. */
const MOVED = 10;
/** What does something of its own when pressed keeps the press. */
const OWN_PRESS =
  "a,button,input,textarea,select,summary,video,audio,[role=button],[role=slider],[contenteditable=true]";

/**
 * A finger held on an element, which is how a phone asks what can be done
 * with it. A mouse never holds: it has the same choices behind a button. The
 * element is marked `data-holds`, under which a finger does not select its
 * text (theme.css), and `data-held` while what was asked for is open.
 */
export function useHold(
  target: () => HTMLElement | null | undefined,
  onHold: ((at: { x: number; y: number }) => void) | undefined,
) {
  const held = useRef(onHold);
  held.current = onHold;
  const find = useRef(target);
  find.current = target;
  const on = !!onHold;
  useEffect(() => {
    const el = on ? find.current() : null;
    if (!el) return;
    el.setAttribute("data-holds", "");
    let timer = 0;
    let from: { x: number; y: number } | null = null;
    let fired = false;
    const end = () => {
      window.clearTimeout(timer);
      from = null;
    };
    // The finger that held also lifts. That is not a tap on what is under it.
    const swallow = (event: Event) => {
      event.preventDefault();
      event.stopPropagation();
    };
    const down = (event: PointerEvent) => {
      end();
      fired = false;
      if (event.pointerType === "mouse" || !event.isPrimary) return;
      const at = event.target as Element;
      // The innermost message a finger is on is the one it holds.
      if (at.closest("[data-holds]") !== el || el.hasAttribute("data-selecting")) return;
      const own = at.closest(OWN_PRESS);
      if (own && own !== el && el.contains(own)) return;
      from = { x: event.clientX, y: event.clientY };
      timer = window.setTimeout(() => {
        if (!from) return;
        fired = true;
        window.addEventListener("click", swallow, { capture: true, once: true });
        held.current?.(from);
      }, HOLD_MS);
    };
    const move = (event: PointerEvent) => {
      if (from && Math.hypot(event.clientX - from.x, event.clientY - from.y) > MOVED) end();
    };
    const up = () => {
      end();
      if (fired) window.setTimeout(() => window.removeEventListener("click", swallow, true), 60);
    };
    const menu = (event: Event) => {
      if (from || fired) event.preventDefault();
    };
    el.addEventListener("pointerdown", down);
    el.addEventListener("pointermove", move);
    el.addEventListener("contextmenu", menu);
    window.addEventListener("pointerup", up);
    window.addEventListener("pointercancel", up);
    return () => {
      end();
      el.removeAttribute("data-holds");
      el.removeEventListener("pointerdown", down);
      el.removeEventListener("pointermove", move);
      el.removeEventListener("contextmenu", menu);
      window.removeEventListener("pointerup", up);
      window.removeEventListener("pointercancel", up);
      window.removeEventListener("click", swallow, true);
    };
  }, [on]);
}
