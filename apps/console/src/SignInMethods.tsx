import { defaultCopy } from "@humagen/components";
import { useCallback, useEffect, useState } from "react";
import type { OwnSignIn } from "../../../packages/client/src/generated/types.ts";
import { ApiError, call } from "./api.ts";
import { providerIcon } from "./providerIcon.tsx";
import { SettingRow } from "./SettingsParts.tsx";
import { signInAdded } from "./signInProblem.ts";
import { boxedRows, button, Problem } from "./ui.tsx";

const path = "/api/v1/me/sign-ins";
const pathOf = (provider: string) => `${path}/${encodeURIComponent(provider)}`;

/** Why one was not added, said once; undefined when it was, or none was being added. */
function takeNotAdded(): string | undefined {
  const { end } = signInAdded;
  signInAdded.end = undefined;
  if (!end || end === "added") return undefined;
  const said = defaultCopy.signInMethods.problems;
  return Object.hasOwn(said, end) ? said[end as keyof typeof said] : said.unknown;
}

/**
 * The ways a person signs in, on their profile. A server that offers one
 * shows nothing. Adding one leaves the console for a fresh sign-in, and comes
 * back here with how it ended.
 */
export function SignInMethods({
  leave = (url: string) => window.location.assign(url),
}: {
  leave?: (url: string) => void;
}) {
  const words = defaultCopy.signInMethods;
  const [ways, setWays] = useState<OwnSignIn[]>([]);
  const [problem, setProblem] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const fail = useCallback((fallback: string, e: unknown) => {
    setProblem(e instanceof ApiError ? e.message : fallback);
    setBusy(false);
  }, []);
  const read = useCallback(() => {
    // None when the server offers one way to sign in.
    call<{ sign_ins: OwnSignIn[] }>("GET", path).then(
      ({ sign_ins }) => {
        setWays(sign_ins ?? []);
        setBusy(false);
      },
      (e) => {
        // Nor has a server without the route another to offer.
        if (!(e instanceof ApiError && e.status === 404)) fail(words.unread, e);
      },
    );
  }, [fail, words]);
  useEffect(() => {
    const said = takeNotAdded();
    if (said) setProblem(said);
    read();
  }, [read]);

  if (ways.length === 0) return problem ? <Problem message={problem} /> : null;
  const main = ways.find((way) => way.main);
  const add = (id: string) => {
    setProblem(null);
    setBusy(true);
    // It answers where the browser goes to add it.
    call<{ url: string }>("POST", pathOf(id)).then(
      ({ url }) => leave(url),
      (e) => fail(words.addFailed, e),
    );
  };
  const remove = (id: string) => {
    setProblem(null);
    setBusy(true);
    call<void>("DELETE", pathOf(id)).then(read, (e) => fail(words.removeFailed, e));
  };
  return (
    <section aria-labelledby="sign-in-methods" className="flex flex-col gap-3">
      <h2 id="sign-in-methods" className="font-medium text-aui-base">
        {words.title}
      </h2>
      <Problem message={problem} />
      <div className={boxedRows}>
        {ways.map((way) => (
          <SettingRow
            key={way.id}
            label={way.name}
            icon={providerIcon(way.id)}
            hint={
              way.current
                ? words.current
                : way.account ||
                  (!way.added && !main?.current && main && words.needsMain(main.name))
            }
            control={
              way.main || way.current ? undefined : way.added ? (
                <button
                  type="button"
                  className={button}
                  aria-label={words.removeNamed(way.name)}
                  disabled={busy}
                  onClick={() => remove(way.id)}
                >
                  {words.remove}
                </button>
              ) : (
                <button
                  type="button"
                  className={button}
                  aria-label={words.addNamed(way.name)}
                  disabled={busy || !main?.current}
                  onClick={() => add(way.id)}
                >
                  {words.add}
                </button>
              )
            }
          />
        ))}
      </div>
    </section>
  );
}
