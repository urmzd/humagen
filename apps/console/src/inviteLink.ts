/*
 * The token of an invite's link. It comes after the `#`, which a browser sends
 * to no server and in no referrer. The sign-in card and the page for someone
 * with no role take it out of the address, and it waits in this tab alone
 * while the person signs in elsewhere and comes back. A sign-in that failed
 * comes back to another page, so where they are does not matter.
 */

const KEY = "humagen.invite";
/** The address of an invite's link. */
export const JOIN = "/join";
/** Where storage is off the token lasts as long as the page. */
let held: string | null = null;

export function takeInviteLink(w: Window = window): void {
  const token = w.location.hash.slice(1);
  if (w.location.pathname !== JOIN || !token) return;
  w.history.replaceState(w.history.state, "", w.location.pathname);
  held = token;
  try {
    w.sessionStorage.setItem(KEY, token);
  } catch {
    // Kept in `held`.
  }
}

/** The invite this tab was opened with, or null. */
export function heldInvite(): string | null {
  try {
    return window.sessionStorage.getItem(KEY) ?? held;
  } catch {
    return held;
  }
}

export function dropInvite(): void {
  held = null;
  try {
    window.sessionStorage.removeItem(KEY);
  } catch {
    // Nothing was stored.
  }
}
