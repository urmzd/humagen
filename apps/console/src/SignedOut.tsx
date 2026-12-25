import { defaultCopy } from "@humagen/components";
import { useEffect, useState } from "react";
import type { SignInProvider } from "../../../packages/client/src/generated/types.ts";
import type { Branding } from "./api.ts";
import { takeInviteLink } from "./inviteLink.ts";
import { keepLastSignIn, lastSignIn } from "./lastSignIn.ts";
import { TitleIntro } from "./pages.ts";
import { providerIcon } from "./providerIcon.tsx";
import { TitleCard } from "./TitleCard.tsx";
import { button, primary } from "./ui.tsx";

export type SignedOutCard = {
  /** The ways to sign in, when there are several; the first is the server's own. */
  providers?: SignInProvider[];
  /** What went wrong, said at once. */
  line?: string;
  /** They signed out just now, so the card says so. */
  out?: boolean;
  /** The workspace had a logo of its own that cannot be drawn signed out. */
  markless?: boolean;
};

/** What to say to someone who just signed out: here, but perhaps not at the provider. */
function signedOutLine(providers: SignInProvider[], last: string | null): string {
  const words = defaultCopy.splash;
  // A code by email leaves nothing signed in elsewhere.
  if (last === "email") return words.signedOut;
  return words.signedOutHere(providers.find(({ id }) => id === last)?.name);
}

/**
 * Signed out: the page a person lands on, and the one Sign Out ends at.
 * Still after a failed sign-in, with a logo, or before the intro is read.
 */
export function SignedOut({
  branding,
  signIn,
  providers = [],
  line,
  out = false,
  markless = false,
}: { branding: Branding; signIn: string } & SignedOutCard) {
  const words = defaultCopy.splash;
  // A late read must not replace the focused link on the still card.
  const [intro] = useState(TitleIntro.loaded);
  const [last] = useState(lastSignIn);
  // An invite's link is kept before the person leaves to sign in.
  useEffect(() => takeInviteLink(), []);
  useEffect(() => {
    if (line !== undefined && !out) keepLastSignIn(null);
  }, [line, out]);
  const way =
    providers.length > 0 ? (
      <ul className="flex w-72 max-w-full flex-col gap-2">
        {providers.map(({ id, name }, i) => (
          <li key={id}>
            <a
              className={`${i === 0 ? primary : button} w-full`}
              href={`${signIn}${signIn.includes("?") ? "&" : "?"}provider=${encodeURIComponent(id)}`}
              onClick={() => keepLastSignIn(id)}
            >
              <span className="grid w-full grid-cols-[1fr_auto_1fr] items-center gap-2">
                <span>{providerIcon(id)}</span>
                {words.continueWith(name)}{" "}
                {line === undefined && id === last && (
                  <span className="justify-self-end text-aui-xs font-normal opacity-75">
                    {words.lastUsed}
                  </span>
                )}
              </span>
            </a>
          </li>
        ))}
      </ul>
    ) : (
      <a className={primary} href={signIn}>
        {words.signIn}
      </a>
    );
  const card = (
    // Under the row's top, so the mark stands where it does with one way in.
    // What Sign Out did is said there too, in the room a card with no line
    // keeps: under the name it would wait for the intro to end.
    <div className="flex max-w-full flex-col items-center gap-4 self-start pb-6">
      {way}
      {out && line === undefined && (
        <p role="status" className="max-w-72 text-aui-sm text-balance text-aui-muted">
          {signedOutLine(providers, last)}
        </p>
      )}
    </div>
  );
  if (!intro || line !== undefined || markless || branding.logo)
    return (
      <TitleCard branding={branding} line={line} markless={markless}>
        {card}
      </TitleCard>
    );
  return <TitleIntro branding={branding}>{card}</TitleIntro>;
}
