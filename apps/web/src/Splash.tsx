import { defaultCopy } from "@humagen/components";
import type { Branding, Me } from "./api.ts";
import { TitleCard } from "./TitleCard.tsx";
import { button } from "./ui.tsx";

/*
 * What a person sees in place of the console when they are signed in and no
 * rule grants them a role: a title card (TitleCard.tsx). The mark, the
 * product's name and one line stand on the page's centre line, and the way
 * out is at its foot.
 *
 * Humagen's mark has already landed on the first paint (boot.ts), where the
 * card's mark stands, so the card continues from that frame: a line is drawn
 * under the mark, from its middle out. The line is the name seen edge on: it
 * turns over, and the name is on it. Then the line under the name and the
 * way out rise, and after that nothing moves. A workspace with a logo of its
 * own shows that logo, still. So does anyone who asked for less motion.
 */

/*
 * The name's reveal. It is here, not in the console's stylesheet, so it is
 * read only by someone who sees this page. Every rule is inside the
 * no-preference query: without it the page is its last frame.
 */
const reveal = `
@media (prefers-reduced-motion: no-preference) {
  .splash-rule {
    animation:
      splash-rule 520ms cubic-bezier(0.65, 0, 0.35, 1) 200ms both,
      splash-edge 620ms cubic-bezier(0.5, 0, 0.2, 1) 780ms forwards;
  }
  .splash-name { animation: splash-flip 620ms cubic-bezier(0.5, 0, 0.2, 1) 780ms both; }
  .splash-soon { animation: splash-rise 700ms cubic-bezier(0.22, 1, 0.36, 1) 1500ms both; }
  .splash-foot { animation: splash-rise 700ms cubic-bezier(0.22, 1, 0.36, 1) 2000ms both; }
}
/* The line is drawn from its middle out. */
@keyframes splash-rule { from { opacity: 1; scale: 0 1; } to { opacity: 1; scale: 1 1; } }
/* It turns over about its own length, away from the viewer, and is edge on to nothing. */
@keyframes splash-edge {
  from { opacity: 1; transform: perspective(40rem) rotateX(0deg); }
  to { opacity: 0; transform: perspective(40rem) rotateX(90deg); }
}
/* The name turns up about the same line, from edge on to face on. */
@keyframes splash-flip {
  0% { opacity: 0; transform: perspective(40rem) rotateX(-90deg); }
  1% { opacity: 1; transform: perspective(40rem) rotateX(-89deg); }
  100% { opacity: 1; transform: perspective(40rem) rotateX(0deg); }
}
@keyframes splash-rise { from { opacity: 0; translate: 0 6px; } }
`;

export function Splash({
  me,
  branding,
  onSignOut,
}: {
  me: Me;
  branding: Branding;
  onSignOut: () => void;
}) {
  const words = defaultCopy.splash;
  const who = me.principal.name || me.principal.email || me.principal.subject;
  return (
    <TitleCard branding={branding} line={words.soon} reveal={reveal}>
      <span>{words.signedInAs(who)}</span>
      <button type="button" className={button} onClick={onSignOut}>
        {words.signOut}
      </button>
    </TitleCard>
  );
}
