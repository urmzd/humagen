import { defaultCopy } from "@humagen/components";
import { useCallback, useEffect, useState } from "react";
import { ApiError, api, type OwnSignIn } from "./api.ts";
import { SettingRow } from "./SettingsParts.tsx";
import { signInNotAdded } from "./signInProblem.ts";
import { providerIcon } from "./TitleCard.tsx";
import { boxedRows, button, Problem } from "./ui.tsx";

/**
 * The ways a person signs in, on their profile. A server that offers one
 * shows nothing. Adding one leaves the console for a fresh sign-in, and comes
 * back here (signInProblem.ts).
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
    api.signIns().then(
      (next) => {
        setWays(next);
        setBusy(false);
      },
      (e) => {
        // A server without the route offers one way to sign in.
        if (!(e instanceof ApiError && e.status === 404)) fail(words.unread, e);
      },
    );
  }, [fail, words]);
  useEffect(() => {
    const said = signInNotAdded();
    if (said) setProblem(said);
    read();
  }, [read]);

  if (ways.length === 0) return problem ? <Problem message={problem} /> : null;
  const main = ways.find((way) => way.main);
  const add = (id: string) => {
    setProblem(null);
    setBusy(true);
    api.addSignIn(id).then(leave, (e) => fail(words.addFailed, e));
  };
  const remove = (id: string) => {
    setProblem(null);
    setBusy(true);
    api.removeSignIn(id).then(read, (e) => fail(words.removeFailed, e));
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
