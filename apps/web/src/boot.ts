/*
 * What a person sees before the console's script has run: Humagen's mark,
 * landing, at the centre of an empty page. The build writes it into
 * index.html (vite.config.ts), so it is there at the first paint, while the
 * console's script is still on its way. It stands over the page the console
 * draws underneath, and goes once the console knows who is here (App.tsx).
 *
 * It is markup and a stylesheet, with no script: the console's content
 * security policy allows no inline script. The page follows the device's
 * theme until the console reads the person's own (theme.css does that with
 * no data-theme on the page).
 *
 * A deployment with a logo of its own never shows Humagen's mark: the server
 * hides it as it serves the page (internal/branding). A workspace's own logo
 * is known only once the console has read the workspace's branding, and the
 * mark is hidden then (main.tsx).
 */

/** The overlay's id, in index.html and here. */
export const BOOT_ID = "boot";

/** The mark's size: the splash's, so the two stand in the same place. */
const SIZE = "clamp(6rem, 4rem + 6vw, 8.5rem)";

/** How long the overlay takes to go, in milliseconds. */
export const BOOT_LEAVE_MS = 160;

const style = `
#${BOOT_ID}{position:fixed;inset:0;z-index:2147483000;display:grid;place-items:center;background:var(--aui-bg,Canvas);--mark-intro-size:${SIZE};--mark-intro-ink:var(--aui-fg,CanvasText);--mark-intro-ground:var(--aui-bg,Canvas);transition:opacity ${BOOT_LEAVE_MS}ms ease-out}
#${BOOT_ID}[data-leaving]{opacity:0;pointer-events:none}
#${BOOT_ID}[data-plain] .mark-intro{visibility:hidden}
#${BOOT_ID}>.boot-said{position:absolute;width:1px;height:1px;overflow:hidden;clip-path:inset(50%);white-space:nowrap}
@media (prefers-reduced-motion: reduce){#${BOOT_ID}{transition:none}}
`
  .trim()
  .replaceAll("\n", "");

/**
 * The overlay's markup around the mark's (MarkIntro, landing alone, rendered
 * to static markup), and the word a screen reader hears.
 */
export function bootMarkup(mark: string, loading: string): string {
  return `<div id="${BOOT_ID}" role="status"><style>${style}</style><span class="boot-said">${escapeText(loading)}</span>${mark}</div>`;
}

function escapeText(s: string): string {
  return s.replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;");
}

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
