/*
 * One way a list moves to somewhere else in itself, for the ways back to the
 * end and to what is new. The browser's own smooth scroll aims at where the
 * place was when it began: in a conversation several agents write in, that
 * place moves while it is on its way.
 */

/** How quickly it closes in, per second. Tuned in the session gallery, with three agents writing. */
export const GLIDE_RATE = 16;
/** Near enough to have arrived, in pixels. */
const THERE_PX = 1;
/**
 * A frame is never taken as longer than this. On a display that draws slowly it
 * still arrives in about the same time, in fewer steps; only after a real
 * pause does it go on from where it was and not leap.
 */
const LONGEST_FRAME_S = 1 / 8;

/**
 * One frame of a spring with no overshoot. It starts from rest, eases into
 * place, and takes a target that moved without a step in speed.
 */
export function glideStep(
  at: { x: number; v: number },
  target: number,
  seconds: number,
  rate = GLIDE_RATE,
): { x: number; v: number } {
  const off = at.x - target;
  const pull = (at.v + rate * off) * seconds;
  const left = Math.exp(-rate * seconds);
  return { x: target + (off + pull) * left, v: (at.v - rate * pull) * left };
}

/**
 * Words can arrive faster than it closes in, and it would follow them for as
 * long as they do. Past this long it is there once it is a line or so away.
 */
const CHASE_MS = 900;
const CHASE_PX = 48;

const reduced = () =>
  !!window.matchMedia?.("(prefers-reduced-motion: reduce)").matches ||
  typeof requestAnimationFrame !== "function";

/** What a reader does to take the list back. */
const TAKEN = ["wheel", "touchstart", "pointerdown", "keydown"] as const;

/**
 * Moves `list` to where `to` says, asked again every frame. With reduced
 * motion it is simply there. A reader who touches the list has it at once,
 * where it is: `onEnd` is told whether it arrived. Returns a way to stop.
 */
export function glideTo(
  list: HTMLElement,
  to: () => number,
  onEnd: (arrived: boolean) => void = () => {},
): () => void {
  const target = () => Math.max(0, Math.min(to(), list.scrollHeight - list.clientHeight));
  if (reduced()) {
    list.scrollTo({ top: target(), behavior: "auto" });
    onEnd(true);
    return () => {};
  }
  let frame = 0;
  let last: number | undefined;
  let began: number | undefined;
  let at = { x: list.scrollTop, v: 0 };
  const end = (arrived: boolean) => {
    if (!frame) return;
    cancelAnimationFrame(frame);
    frame = 0;
    for (const type of TAKEN) list.removeEventListener(type, taken);
    onEnd(arrived);
  };
  const taken = () => end(false);
  const step = (now: number) => {
    if (!frame) return;
    const goal = target();
    const seconds = last === undefined ? 1 / 60 : Math.min((now - last) / 1000, LONGEST_FRAME_S);
    last = now;
    began ??= now;
    // Words that arrive above move the list under it: it goes on from where it is.
    if (Math.abs(list.scrollTop - at.x) > 2) at = { x: list.scrollTop, v: at.v };
    at = glideStep(at, goal, seconds);
    const near = now - began > CHASE_MS ? CHASE_PX : THERE_PX;
    const there = Math.abs(at.x - goal) < near;
    list.scrollTop = there ? goal : at.x;
    if (there) return end(true);
    frame = requestAnimationFrame(step);
  };
  for (const type of TAKEN) list.addEventListener(type, taken, { passive: true });
  frame = requestAnimationFrame(step);
  return () => end(false);
}
