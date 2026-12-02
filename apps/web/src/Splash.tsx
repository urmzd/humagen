import { defaultCopy } from "@humagen/components";
import { MarkIntro, markIntroLandingRest, markIntroRest } from "@humagen/web/MarkIntro";
import type { Branding, Me } from "./api.ts";
import { TitleCard } from "./TitleCard.tsx";
import { button, primary } from "./ui.tsx";

/*
 * What a person sees in place of the console when they are signed in and no
 * rule grants them a role: a title card (TitleCard.tsx). The mark, the
 * product's name and one line stand on the page's centre line, and the way
 * out is at its foot.
 *
 * Humagen's own mark arrives first, once, as a film title does (MarkIntro:
 * four cubes with eyes fly in, look at each other, go round, and land as the
 * mark). It arrives at the centre of the page.
 *
 * Then the name. A line is drawn under the mark, from its middle out. The
 * line is the name seen edge on: it turns over, and the name is on it. The
 * card settles, and after that nothing moves. A workspace with a logo of its
 * own shows that logo, still. So does anyone who asked for less motion.
 */

const size = "[--mark-intro-size:var(--splash-mark)]";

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
    <TitleCard
      branding={branding}
      line={words.soon}
      intro={{ mark: <MarkIntro className={size} />, rest: markIntroRest }}
      lateFoot
    >
      <span>{words.signedInAs(who)}</span>
      <button type="button" className={button} onClick={onSignOut}>
        {words.signOut}
      </button>
    </TitleCard>
  );
}

/**
 * The same card once a person has signed out, or when a sign-in did not
 * finish: the name, the line that says which, and the way back in. Here the
 * mark plays its landing alone, and the way back in is there from the start,
 * since signing in is what this page is for.
 */
export function SignedOut({
  branding,
  signIn,
  line,
}: {
  branding: Branding;
  signIn: string;
  line?: string;
}) {
  const words = defaultCopy.splash;
  return (
    <TitleCard
      branding={branding}
      line={line ?? words.signedOut}
      intro={{ mark: <MarkIntro className={size} landing />, rest: markIntroLandingRest }}
    >
      <a className={primary} href={signIn}>
        {words.signIn}
      </a>
    </TitleCard>
  );
}
