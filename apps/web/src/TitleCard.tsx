import { HumagenMark } from "@humagen/web/HumagenMark";
import { type CSSProperties, type ReactNode, useEffect } from "react";
import type { Branding } from "./api.ts";
import { BrandMark } from "./BrandMark.tsx";
import { dismissBoot } from "./boot.ts";
import { syncThemeColor } from "./standalone.ts";

/*
 * The title card: every page Humagen shows in place of the console. The
 * person has no role yet (Splash), has signed out or could not sign in
 * (SignedOut), or the platform is not reachable. One layout for all of
 * them, so they read as one family: the mark, the name and one line stand
 * on the page's centre line, and what to do is at its foot.
 *
 * It is here, apart from the cards' own code, so a card that must show when
 * nothing else loads (the platform is not reachable) needs no other file.
 */

/*
 * The card's motion, timed from when the mark stands (rest, in
 * milliseconds). It is here, not in the console's stylesheet, so it is read
 * only by someone who sees a card that moves. Every rule is inside the
 * no-preference query: without it the page is its last frame.
 */
const motion = (REST: number) => `
@media (prefers-reduced-motion: no-preference) {
  .splash-card { animation: splash-settle 1100ms cubic-bezier(0.65, 0, 0.35, 1) ${REST + 150}ms both; }
  .splash-rule {
    animation:
      splash-rule 520ms cubic-bezier(0.65, 0, 0.35, 1) ${REST + 200}ms both,
      splash-edge 620ms cubic-bezier(0.5, 0, 0.2, 1) ${REST + 780}ms forwards;
  }
  .splash-name { animation: splash-flip 620ms cubic-bezier(0.5, 0, 0.2, 1) ${REST + 780}ms both; }
  .splash-soon { animation: splash-rise 700ms cubic-bezier(0.22, 1, 0.36, 1) ${REST + 1500}ms both; }
  .splash-foot { animation: splash-rise 700ms cubic-bezier(0.22, 1, 0.36, 1) ${REST + 2000}ms both; }
}
@keyframes splash-settle { from { translate: 0 var(--splash-shift); } }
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

/**
 * The card. intro is Humagen's mark arriving (MarkIntro), with rest the
 * moment it stands; the name and line follow it. Without intro the mark, or
 * the workspace's own logo, stands still and nothing moves. lateFoot holds
 * the foot back until the card has settled; otherwise what to do is there
 * from the start.
 */
export function TitleCard({
  branding,
  line,
  intro,
  lateFoot = false,
  children,
}: {
  branding: Branding;
  line: string;
  intro?: { mark: ReactNode; rest: number };
  lateFoot?: boolean;
  children: ReactNode;
}) {
  // The card is drawn: the mark from the first paint can go (boot.ts).
  useEffect(() => dismissBoot(document), []);
  // The console sets the theme from a person's settings. Nobody here has
  // any to read, so the page follows the device.
  useEffect(() => {
    const root = document.documentElement;
    const media = window.matchMedia("(prefers-color-scheme: dark)");
    const apply = () => {
      root.dataset.theme = media.matches ? "dark" : "light";
      syncThemeColor(document, media.matches ? "dark" : "light");
    };
    apply();
    media.addEventListener("change", apply);
    return () => media.removeEventListener("change", apply);
  }, []);

  // Humagen's own mark may arrive. A workspace's logo is shown as it is.
  const moving = intro && !branding.logo ? intro : undefined;
  return (
    // --splash-shift is half of what stands under the mark, so the card can
    // begin with the mark alone at the centre of the page. The line keeps
    // room for two lines, so a longer one never moves the mark: every card
    // puts it at one height.
    <main
      className="relative flex h-full flex-col items-center justify-center overflow-clip px-6 text-center"
      style={
        {
          // The mark is 6rem on a phone and grows with the page to 8.5rem.
          "--splash-mark": "clamp(6rem, 4rem + 6vw, 8.5rem)",
          "--splash-shift": "calc(var(--splash-mark) * 0.45 + 2.25rem)",
        } as CSSProperties
      }
    >
      {moving && <style>{motion(moving.rest)}</style>}
      <div className={`${moving ? "splash-card" : ""} flex flex-col items-center`}>
        {moving ? (
          moving.mark
        ) : (
          <span className="grid size-[var(--splash-mark)] place-items-center [&>svg]:size-full">
            {branding.logo ? <BrandMark branding={branding} prominent /> : <HumagenMark />}
          </span>
        )}
        <div className="relative mt-[calc(var(--splash-mark)*0.36)]">
          <h1
            className={`${moving ? "splash-name" : ""} text-[calc(var(--splash-mark)*0.54)] leading-none font-semibold tracking-tight text-aui-fg`}
          >
            {branding.name}
          </h1>
          {moving && (
            <span
              aria-hidden="true"
              className="splash-rule pointer-events-none absolute inset-x-0 top-1/2 -mt-px h-0.5 rounded-full bg-aui-fg opacity-0"
            />
          )}
        </div>
        <p
          className={`${moving ? "splash-soon" : ""} mt-6 min-h-12 max-w-md text-aui-base leading-6 text-balance text-aui-muted`}
        >
          {line}
        </p>
      </div>
      <div
        className={`${moving && lateFoot ? "splash-foot" : ""} absolute inset-x-6 bottom-8 flex flex-wrap items-center justify-center gap-3 text-aui-sm text-aui-muted`}
      >
        {children}
      </div>
    </main>
  );
}
