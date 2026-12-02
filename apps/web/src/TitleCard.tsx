import { defaultCopy } from "@humagen/components";
import { HumagenMark } from "@humagen/web/HumagenMark";
import { type CSSProperties, type ReactNode, useEffect } from "react";
import type { Branding } from "./api.ts";
import { BrandMark } from "./BrandMark.tsx";
import { CARD_LIFT, CARD_MARK } from "./boot.ts";
import { syncThemeColor } from "./standalone.ts";
import { primary } from "./ui.tsx";

/*
 * The title card: every page Humagen shows in place of the console. The
 * person has no role yet (Splash), has signed out or could not sign in
 * (SignedOut), or the platform is not reachable. One layout for all of
 * them, so they read as one family: the mark, the name and one line stand
 * on the page's centre line, and what to do is at its foot.
 *
 * The mark stands still, where the first paint's mark landed (boot.ts): the
 * card continues from that frame and never plays it again. A card waits on
 * a person, so nothing on it moves; Splash alone reveals its name once
 * (`reveal`, in its own file, so the shell carries none of it).
 *
 * A workspace with a logo of its own shows that logo, still, and never
 * Humagen's mark. Where its logo cannot be drawn (`markless`: signed out of
 * a workspace whose logo is behind sign-in, or the platform not reachable),
 * the place is kept empty.
 */
export function TitleCard({
  branding,
  line,
  markless = false,
  reveal,
  children,
}: {
  branding: Branding;
  line: string;
  markless?: boolean;
  /** Splash's one reveal of its name: its stylesheet, and the parts take its classes. */
  reveal?: string;
  children: ReactNode;
}) {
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

  const own = Boolean(branding.logo);
  const moving = reveal !== undefined && !own;
  return (
    <main
      className="relative flex h-full flex-col items-center justify-center overflow-clip px-6 text-center"
      // The mark is 6rem on a phone and grows with the page to 8.5rem. The
      // line keeps room for two lines, so a longer one never moves the mark:
      // every card puts it where the first paint's mark stands (CARD_LIFT).
      style={{ "--splash-mark": CARD_MARK, "--splash-lift": CARD_LIFT } as CSSProperties}
    >
      {moving && <style>{reveal}</style>}
      <div className="flex flex-col items-center">
        <span className="grid size-[var(--splash-mark)] place-items-center [&>svg]:size-full">
          {markless ? null : own ? <BrandMark branding={branding} prominent /> : <HumagenMark />}
        </span>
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
        className={`${moving ? "splash-foot" : ""} absolute inset-x-6 bottom-8 flex flex-wrap items-center justify-center gap-3 text-aui-sm text-aui-muted`}
      >
        {children}
      </div>
    </main>
  );
}

/**
 * The card once a person has signed out, or when a sign-in did not finish:
 * the name, the line that says which, and the way back in, still.
 */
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
  return (
    <TitleCard branding={branding} line={line ?? words.signedOut} markless={markless}>
      <a className={primary} href={signIn}>
        {words.signIn}
      </a>
    </TitleCard>
  );
}
