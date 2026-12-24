import { defaultCopy } from "@humagen/components/copy";

/*
 * Why a sign-in did not finish. The server sends a browser to the console's
 * root with ?signin=<reason> (internal/httpapi, signInProblem), and the
 * console shows the reason on the sign-in card instead of starting another
 * sign-in that would end the same way. The reason leaves the address before
 * anything else reads it, so a reload or a shared link does not repeat it.
 */

const param = "signin";

/** How adding a way to sign in ended, for Settings to say once (SignInMethods.tsx). The router drops it from the address. */
export const signInAdded: { end?: string | null } = {};

/** Take the reason out of the address, and say what it means; undefined when there is none. */
export function takeSignInProblem(w: Window = window): string | undefined {
  const url = new URL(w.location.href);
  const code = url.searchParams.get(param);
  if (code === null) return undefined;
  url.searchParams.delete(param);
  w.history.replaceState(w.history.state, "", url.pathname + url.search + url.hash);
  return signInProblemLine(code);
}

/** The line for a reason. One the console does not know still says the sign-in did not finish. */
export function signInProblemLine(code: string): string {
  const said = defaultCopy.splash.problems;
  return Object.hasOwn(said, code) ? said[code as keyof typeof said] : said.unknown;
}
