import { defaultCopy } from "@humagen/components";
import { HumagenMark } from "@humagen/web/HumagenMark";
import { type CSSProperties, type ReactNode, useEffect, useState } from "react";
import type { Branding } from "./api.ts";
import { BrandMark } from "./BrandMark.tsx";
import { CARD_LIFT, CARD_MARK, CARD_NAME, CARD_NAME_GAP } from "./boot.ts";
import { servedBranding } from "./branding.ts";
import { TitleIntro } from "./pages.ts";
import { syncThemeColor } from "./standalone.ts";
import { primary } from "./ui.tsx";

const cardName =
  "text-[calc(var(--splash-mark)*var(--splash-name))] leading-none font-semibold tracking-tight text-aui-fg";

/*
 * The title card: every page in place of the console (no role, signed out,
 * a sign-in that did not finish, the platform not reachable), one layout:
 * the mark, the name and one line on the centre line, what to do right under
 * them. What to do stands still from the first frame: it is outside the part
 * the intro moves. A card with no line puts it under the name, and keeps the
 * line's room below it, so the mark stands where it does on every card.
 * The mark stands still where the first paint's landed (boot.ts); after Sign
 * Out and on Splash it plays the friendly intro (TitleIntro.tsx). A logo of
 * the workspace's own is drawn still; one that cannot be (`markless`) leaves
 * its place empty.
 */
export function TitleCard({
  branding,
  line,
  markless = false,
  children,
}: {
  branding: Branding;
  line?: string;
  markless?: boolean;
  children: ReactNode;
}) {
  const mark = markless ? null : branding.logo ? (
    <BrandMark branding={branding} fill />
  ) : (
    <HumagenMark />
  );
  return (
    <CardFrame branding={branding} line={line} mark={mark}>
      {children}
    </CardFrame>
  );
}

/** The card's layout. With `reveal`, the intro's stylesheet, its parts move. */
export function CardFrame({
  branding,
  line,
  mark,
  reveal,
  children,
}: {
  branding: Branding;
  line?: string;
  mark: ReactNode;
  reveal?: string;
  children: ReactNode;
}) {
  // No settings to read here: the page follows the device.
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

  const moving = reveal !== undefined;
  return (
    <main
      className="relative flex h-full flex-col items-center justify-center overflow-clip px-6 text-center"
      // The line keeps room for two lines, and a card without one keeps that
      // room under what to do, so the mark stays at CARD_LIFT.
      style={
        {
          "--splash-mark": CARD_MARK,
          "--splash-lift": CARD_LIFT,
          "--splash-name": CARD_NAME,
          "--splash-name-gap": CARD_NAME_GAP,
        } as CSSProperties
      }
    >
      {moving && <style>{reveal}</style>}
      <div className={`${moving ? "splash-card" : ""} flex flex-col items-center`}>
        <span className="grid size-[var(--splash-mark)] place-items-center [&>svg]:size-full">
          {mark}
        </span>
        <div
          className={`${moving ? "splash-name-flight relative" : ""} mt-[calc(var(--splash-mark)*var(--splash-name-gap))]`}
        >
          <h1 className={`${moving ? "splash-name" : ""} ${cardName}`}>{branding.name}</h1>
          {moving && (
            <span
              aria-hidden="true"
              className={`splash-name-soft pointer-events-none absolute inset-0 hidden opacity-0 blur-[0.2rem] motion-safe:block ${cardName}`}
            >
              {branding.name}
            </span>
          )}
        </div>
        {line && (
          <p
            className={`${moving ? "splash-soon" : ""} mt-4 min-h-12 max-w-md text-aui-base leading-6 text-balance text-aui-muted`}
          >
            {line}
          </p>
        )}
      </div>
      {/* There from the first frame, still while the intro plays, and above
          the card the intro moves, whose name and line pass over it unseen. */}
      <div className="splash-way relative z-10 mt-6 flex h-9 items-center justify-center gap-3 text-aui-sm text-aui-muted">
        {children}
      </div>
      {!line && <div aria-hidden="true" className="h-16 shrink-0" />}
    </main>
  );
}

export function preloadSignOutIntro(branding?: Branding | null) {
  if (
    !branding?.logo &&
    !servedBranding().logo &&
    !window.matchMedia("(prefers-reduced-motion: reduce)").matches
  )
    void TitleIntro.preload();
}

/** Signed out. Still after a failed sign-in, with a logo, or before the intro is read. */
export function SignedOut({
  branding,
  signIn,
  line,
  markless = false,
}: {
  branding: Branding;
  signIn: string;
  line?: string;
  markless?: boolean;
}) {
  const words = defaultCopy.splash;
  // A late read must not replace the focused link on the still card.
  const [intro] = useState(TitleIntro.loaded);
  // Signed out, the card says nothing the page and Sign In do not: only a
  // sign-in that did not finish has a line, which says why.
  const said = line;
  const way = (
    <a className={primary} href={signIn}>
      {words.signIn}
    </a>
  );
  if (!intro || line !== undefined || markless || branding.logo)
    return (
      <TitleCard branding={branding} line={said} markless={markless}>
        {way}
      </TitleCard>
    );
  return (
    <TitleIntro branding={branding} line={said}>
      {way}
    </TitleIntro>
  );
}
