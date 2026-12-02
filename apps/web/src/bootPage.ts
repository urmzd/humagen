/*
 * What a person sees before the console's script has run: Humagen's mark,
 * landing on an empty page where a title card's mark stands. The build
 * writes it into index.html (vite.config.ts), so it is there at the first
 * paint, while the console's script is still on its way. It stands over the page the console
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

import { BOOT_ID, BOOT_LEAVE_MS, CARD_LIFT, CARD_MARK } from "./boot.ts";

const style = `
#${BOOT_ID}{position:fixed;inset:0;z-index:2147483000;display:grid;place-items:center;background:var(--aui-bg,Canvas);--splash-mark:${CARD_MARK};--mark-intro-size:var(--splash-mark);--mark-intro-ink:var(--aui-fg,CanvasText);--mark-intro-ground:var(--aui-bg,Canvas);transition:opacity ${BOOT_LEAVE_MS}ms ease-out}
#${BOOT_ID}[data-leaving]{opacity:0;pointer-events:none}
#${BOOT_ID}>.mark-intro{translate:0 calc(-1 * ${CARD_LIFT})}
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
