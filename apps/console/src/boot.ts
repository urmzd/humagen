/*
 * The first paint's mark at run time: its overlay's id, where it stands, and
 * the two things the console does to it. The overlay itself is written into
 * index.html by the build (bootPage.ts), so none of it is in the shell.
 */

/** The overlay's id, in index.html and here. */
export const BOOT_ID = "boot";

/**
 * The title card's mark size (TitleCard.tsx): 6rem on a phone, growing with
 * the page to 8.5rem. The first paint's mark is the same size.
 */
export const CARD_MARK = "clamp(6rem, 4rem + 6vw, 8.5rem)";

/** The name's size and distance from the mark, as fractions of the mark's size. */
export const CARD_NAME = 0.46;
export const CARD_NAME_GAP = 0.09;

/**
 * How far above the page's centre a title card's mark stands: half of what
 * stands under it (the name and its gap, then 1rem and two lines of 1.5rem,
 * then what to do: 1.5rem and a 2.25rem button). The first paint's mark
 * lands there so the card can continue from it.
 */
export const CARD_LIFT = `calc(var(--splash-mark) * ${(CARD_NAME + CARD_NAME_GAP) / 2} + 3.875rem)`;

/** How long the overlay takes to go, in milliseconds. */
export const BOOT_LEAVE_MS = 160;

/** Hide Humagen's mark and keep the empty page: the workspace has a logo of its own. */
export function plainBoot(doc: Document): void {
  doc.getElementById(BOOT_ID)?.setAttribute("data-plain", "");
}

/**
 * Take the overlay away, now that the console has something to show. It
 * fades out quickly, or goes at once for someone who asked for less motion.
 * The console is drawn underneath already, so nothing waits for this.
 */
export function dismissBoot(doc: Document): void {
  const el = doc.getElementById(BOOT_ID);
  if (!el || el.hasAttribute("data-leaving")) return;
  const still = doc.defaultView?.matchMedia?.("(prefers-reduced-motion: reduce)").matches ?? true;
  if (still) {
    el.remove();
    return;
  }
  el.setAttribute("data-leaving", "");
  el.removeAttribute("role");
  const gone = () => el.remove();
  el.addEventListener("transitionend", gone, { once: true });
  // A transition that never ends, as in a background tab, still lets it go.
  doc.defaultView?.setTimeout(gone, BOOT_LEAVE_MS + 100);
}
