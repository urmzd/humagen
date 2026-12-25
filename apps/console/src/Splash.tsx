import { defaultCopy } from "@humagen/components";
import { useState } from "react";
import type { Branding } from "./api.ts";
import { heldInvite, JOIN, takeInviteLink } from "./inviteLink.ts";
import { Join } from "./Join.tsx";
import { TitleCard } from "./TitleCard.tsx";
import { IntroCard } from "./TitleIntro.tsx";
import { button } from "./ui.tsx";

/*
 * What a person sees in place of the console when they are signed in and no
 * rule grants them a role: a title card (TitleCard.tsx). The mark, the
 * product's name and one line stand on the page's centre line, and the way
 * out is under them.
 *
 * Humagen's own mark arrives first, once, as a film title does: the friendly
 * intro (TitleIntro.tsx). Then the name and the line; the way out is under
 * them from the first frame. A workspace with a logo of its own shows that
 * logo, still. So does anyone who asked for less motion.
 *
 * Someone who came by an invite's link sees the invite in its place (Join.tsx),
 * whatever page their sign-in came back to.
 */

export function Splash({ branding, onSignOut }: { branding: Branding; onSignOut: () => void }) {
  const words = defaultCopy.splash;
  const [invite] = useState(() => {
    if (typeof window === "undefined") return undefined;
    takeInviteLink();
    return heldInvite() ?? (window.location.pathname === JOIN ? null : undefined);
  });
  if (invite !== undefined)
    return <Join branding={branding} token={invite} onSignOut={onSignOut} />;
  const out = (
    <button type="button" className={button} onClick={onSignOut}>
      {words.signOut}
    </button>
  );
  return branding.logo ? (
    <TitleCard branding={branding} line={words.soon}>
      {out}
    </TitleCard>
  ) : (
    <IntroCard branding={branding} line={words.soon}>
      {out}
    </IntroCard>
  );
}
