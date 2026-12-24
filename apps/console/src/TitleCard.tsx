import { HumagenMark } from "@humagen/web/HumagenMark";
import { type CSSProperties, type ReactNode, useEffect } from "react";
import type { Branding } from "./api.ts";
import { BrandMark } from "./BrandMark.tsx";
import { CARD_LIFT, CARD_MARK, CARD_NAME, CARD_NAME_GAP } from "./boot.ts";
import { servedBranding } from "./branding.ts";
import { SignedOut, TitleIntro } from "./pages.ts";
import { syncThemeColor } from "./standalone.ts";

const cardName =
  "text-[calc(var(--splash-mark)*var(--splash-name))] leading-none font-semibold tracking-tight text-aui-fg";

/*
 * The title card: every page in place of the console (no role, signed out,
 * a sign-in that did not finish, the platform not reachable), one layout:
 * the mark, the name and one line on the centre line, what to do under them.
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
      className="relative flex h-full flex-col items-center justify-center-safe overflow-x-hidden overflow-y-auto px-6 text-center"
      // The line keeps room for two lines, so the mark stays at CARD_LIFT.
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
      {/* Above the moving card. */}
      <div
        className={`splash-way relative z-10 mt-6 flex h-9 items-center justify-center gap-3 text-aui-muted ${line ? "" : "mb-16"}`}
      >
        {children}
      </div>
    </main>
  );
}

/** Read what Sign Out ends at, ahead of it: the card, and the intro where one plays. */
export function preloadSignOut(branding?: Branding | null) {
  void SignedOut.preload();
  import("./signOut.ts").catch(() => {});
  if (
    !branding?.logo &&
    !servedBranding().logo &&
    !window.matchMedia("(prefers-reduced-motion: reduce)").matches
  )
    void TitleIntro.preload();
}
