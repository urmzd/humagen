import { defaultCopy } from "@humagen/components";
import { configureAgentHues } from "./agentHues.ts";
import { ApiError, api, type Branding } from "./api.ts";
import { servedBranding } from "./branding.ts";
import { pushDevice } from "./browserReach.ts";
import { clearDrafts } from "./drafts.ts";
import type { SignedOutCard } from "./SignedOut.tsx";

/**
 * End the session, and say what the signed-out card needs to. Null when the
 * session may still stand, so nobody is told that it ended. Read when the
 * account menu opens, since Home has no use for it.
 */
export async function signOut(branding: Branding): Promise<SignedOutCard | null> {
  // While they are still signed in, this device stops getting their updates.
  if (pushDevice())
    await import("./pushDevice.ts").then((push) => push.leavePush()).catch(() => {});
  let line: string | undefined;
  try {
    await api.logout();
  } catch (e) {
    if (!(e instanceof ApiError && e.code === "session_not_removed")) return null;
    line = defaultCopy.splash.sessionKept;
  }
  clearDrafts();
  configureAgentHues(undefined);
  return { line, out: true, markless: Boolean(branding.logo) && !servedBranding().logo };
}
