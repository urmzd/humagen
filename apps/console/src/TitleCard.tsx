import { defaultCopy } from "@humagen/components";
import { GitHubIcon, GoogleIcon, MailIcon, SlackIcon } from "@humagen/renderweb";
import { HumagenMark } from "@humagen/web/HumagenMark";
import { type CSSProperties, type ReactNode, useEffect, useState } from "react";
import type { Branding, SignInProvider } from "./api.ts";
import { BrandMark } from "./BrandMark.tsx";
import { CARD_LIFT, CARD_MARK, CARD_NAME, CARD_NAME_GAP } from "./boot.ts";
import { servedBranding } from "./branding.ts";
import { TitleIntro } from "./pages.ts";
import { syncThemeColor } from "./standalone.ts";
import { button, primary } from "./ui.tsx";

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

export function preloadSignOutIntro(branding?: Branding | null) {
  if (
    !branding?.logo &&
    !servedBranding().logo &&
    !window.matchMedia("(prefers-reduced-motion: reduce)").matches
  )
    void TitleIntro.preload();
}

/** A provider's own mark, for the ones the console knows. */
export function providerIcon(id: string, size = 16): ReactNode {
  if (id === "google") return <GoogleIcon size={size} />;
  if (id === "github") return <GitHubIcon size={size} />;
  if (id === "slack") return <SlackIcon size={size} />;
  if (id === "email") return <MailIcon size={size} />;
  return null;
}

/** Signed out. Still after a failed sign-in, with a logo, or before the intro is read. */
export function SignedOut({
  branding,
  signIn,
  providers = [],
  line,
  markless = false,
}: {
  branding: Branding;
  signIn: string;
  /** The ways to sign in, when there are several; the first is the server's own. */
  providers?: SignInProvider[];
  line?: string;
  markless?: boolean;
}) {
  const words = defaultCopy.splash;
  // A late read must not replace the focused link on the still card.
  const [intro] = useState(TitleIntro.loaded);
  const way =
    providers.length > 0 ? (
      // Under the row's top, so the mark stands where it does with one.
      <ul className="flex w-64 flex-col gap-2 self-start pb-6">
        {providers.map(({ id, name }, i) => (
          <li key={id}>
            <a
              className={`${i === 0 ? primary : button} w-full`}
              href={`${signIn}${signIn.includes("?") ? "&" : "?"}provider=${encodeURIComponent(id)}`}
            >
              {providerIcon(id)}
              {words.continueWith(name)}
            </a>
          </li>
        ))}
      </ul>
    ) : (
      <a className={primary} href={signIn}>
        {words.signIn}
      </a>
    );
  if (!intro || line !== undefined || markless || branding.logo)
    return (
      <TitleCard branding={branding} line={line} markless={markless}>
        {way}
      </TitleCard>
    );
  return (
    <TitleIntro branding={branding} line={line}>
      {way}
    </TitleIntro>
  );
}
