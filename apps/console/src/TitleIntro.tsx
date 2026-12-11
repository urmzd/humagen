import { MarkIntro, markIntroRest } from "@humagen/web/MarkIntro";
import type { ReactNode } from "react";
import type { Branding } from "./api.ts";
import { CardFrame } from "./TitleCard.tsx";

/*
 * The friendly intro, on a card a person arrives at with no role or signed
 * out (the owner's call on 2026-12-02, restoring #642). Humagen's mark
 * arrives once, as a film title does (MarkIntro): four cubes with eyes fly
 * in, look at each other, go round clockwise, turn so their blank faces
 * land, and are the mark as their shadows fade. No flare; black and white.
 * Once the cubes land, the mark lifts and the name comes into focus as it
 * approaches the mark's plane. The line appears once they settle.
 * The way out or in is under the line, still, from the first frame.
 *
 * Every rule is inside the no-preference query: with less motion the card is
 * its last frame, the mark still.
 */

/** When the act is over and the mark stands, in milliseconds. The reveal is timed from it. */
const REST = markIntroRest;
const SETTLE_MS = 920;
const ARRIVE_EASE = "cubic-bezier(0.24, 0.7, 0.25, 1)";

export const introReveal = `
@media (prefers-reduced-motion: no-preference) {
  .splash-card { animation: splash-settle ${SETTLE_MS}ms ${ARRIVE_EASE} ${REST}ms both; }
  .splash-name-flight { animation: splash-arrive ${SETTLE_MS}ms ${ARRIVE_EASE} ${REST}ms backwards; }
  .splash-name { animation: splash-lettering ${SETTLE_MS}ms linear ${REST}ms backwards; }
  .splash-name-soft { animation: splash-soft-focus ${SETTLE_MS}ms linear ${REST}ms backwards; }
  .splash-soon { animation: splash-rise 440ms cubic-bezier(0.22, 1, 0.36, 1) ${REST + SETTLE_MS + 60}ms backwards; }
}
/* The card begins with the mark alone at the centre of the page. */
@keyframes splash-settle { from { translate: 0 var(--splash-lift); } }
@keyframes splash-arrive {
  from { transform: perspective(36rem) translate3d(0, 0.62rem, -7rem); }
  to { transform: perspective(36rem) translate3d(0, 0, 0); }
}
/* Crossfade aligned layers to change focus while their parent carries the depth move. */
@keyframes splash-lettering { 0%, 18% { opacity: 0; } 55% { opacity: 0.56; } 88%, 100% { opacity: 1; } }
@keyframes splash-soft-focus { 0%, 80%, 100% { opacity: 0; } 32% { opacity: 0.44; } 66% { opacity: 0.08; } }
@keyframes splash-rise { from { opacity: 0; translate: 0 6px; } }
`;

/** A title card that plays the friendly intro once, then stands still. */
export function IntroCard({
  branding,
  line,
  children,
}: {
  branding: Branding;
  line?: string;
  children: ReactNode;
}) {
  return (
    <CardFrame
      branding={branding}
      line={line}
      reveal={introReveal}
      mark={<MarkIntro className="[--mark-intro-size:var(--splash-mark)]" />}
    >
      {children}
    </CardFrame>
  );
}
