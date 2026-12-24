import { defaultCopy } from "@humagen/components/copy";

/*
 * Why a sign-in did not finish. The server sends a browser to the console's
 * root with ?signin=<reason> (internal/httpapi, signInProblem), and the
 * console shows the reason on the sign-in card instead of starting another
 * sign-in that would end the same way. The reason leaves the address before
 * anything else reads it, so a reload or a shared link does not repeat it.
 */

const param = "signin";
/** How adding a way to sign in ended, on the way back to Settings (signin_providers.go, linkEnded). */
const addedParam = "sign_in";
let held: string | undefined;

/** Take one value out of the address. */
function take(w: Window, name: string): string | undefined {
  const url = new URL(w.location.href);
  const value = url.searchParams.get(name);
  if (value === null) return undefined;
  url.searchParams.delete(name);
  w.history.replaceState(w.history.state, "", url.pathname + url.search + url.hash);
  return value;
}

/** Hold how adding a way to sign in ended, for Settings to say once. */
export function takeSignInAdded(w: Window = window): void {
  if (w.location.pathname === "/settings/profile") held = take(w, addedParam) ?? held;
}

/** Why the way to sign in was not added; undefined when it was, or none was being added. */
export function signInNotAdded(): string | undefined {
  const end = held;
  held = undefined;
  if (end === undefined || end === "added") return undefined;
  const said = defaultCopy.signInMethods.problems;
  return Object.hasOwn(said, end) ? said[end as keyof typeof said] : said.unknown;
}

/** Take the reason out of the address, and say what it means; undefined when there is none. */
export function takeSignInProblem(w: Window = window): string | undefined {
  const code = take(w, param);
  if (code === undefined) return undefined;
  return signInProblemLine(code);
}

/** The line for a reason. One the console does not know still says the sign-in did not finish. */
export function signInProblemLine(code: string): string {
  const said = defaultCopy.splash.problems;
  return Object.hasOwn(said, code) ? said[code as keyof typeof said] : said.unknown;
}
