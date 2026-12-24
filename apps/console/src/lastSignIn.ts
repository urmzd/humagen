/*
 * Which way to sign in this browser last chose: its id and nothing of who
 * signed in. The sign-in card marks it, and Sign Out names the provider the
 * person may still be signed in to.
 */

const KEY = "humagen.signin.last";

export function lastSignIn(): string | null {
  try {
    return window.localStorage.getItem(KEY);
  } catch {
    return null;
  }
}

/** Remember the way chosen, or forget it with null: a sign-in that failed is no way to come back. */
export function keepLastSignIn(id: string | null): void {
  try {
    if (id === null) window.localStorage.removeItem(KEY);
    else window.localStorage.setItem(KEY, id);
  } catch {
    // Storage is off: the card marks none.
  }
}
