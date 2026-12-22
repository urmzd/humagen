import { defaultCopy } from "@humagen/components";
import { useState } from "react";
import { ApiError, api } from "./api.ts";
import { follow } from "./cards.tsx";
import { type Readiness, rereadReadiness } from "./readiness.ts";
import { href } from "./route.ts";
import { button, primary, textLink } from "./ui.tsx";

/**
 * In the composer's place while agents cannot answer: one title and one
 * action. Set Up opens the page that fixes it for someone who may fix it
 * there; anyone else may Tell an Admin, once a day, and is told once it is
 * done. It is still: it waits on a person. Read on demand (pages.ts): only
 * a workspace whose agents cannot answer needs it.
 *
 * While only the sandbox is down the composer stays, since a question still
 * gets an answer, and this is one quiet line under it.
 */
export function NotReady({ ready }: { ready: Readiness }) {
  const tell = defaultCopy.supervision.fix;
  const [state, setState] = useState<"busy" | "told" | "failed">();
  const quiet = ready.cause === "sandbox_down";
  return (
    <div
      className={
        quiet
          ? "flex flex-wrap items-center justify-center gap-x-2 gap-y-1 px-6 pt-4 text-center text-aui-muted text-aui-sm"
          : "flex flex-col items-center gap-3 px-6 text-center"
      }
    >
      <p className={quiet ? undefined : "font-medium text-aui-base text-aui-fg"}>
        {quiet ? defaultCopy.home.toolsOff : defaultCopy.home.notReady}
      </p>
      {ready.fix ? (
        <a
          href={href(ready.fix)}
          onClick={(event) => follow(event)}
          className={quiet ? textLink : primary}
        >
          {quiet ? defaultCopy.home.toolsOffWhy : defaultCopy.home.setUp}
        </a>
      ) : state === "told" ? (
        <output className="text-aui-sm text-aui-muted">{tell.told}</output>
      ) : (
        <>
          <button
            type="button"
            className={quiet ? textLink : button}
            disabled={state === "busy"}
            onClick={() => {
              setState("busy");
              api.tellAdmin().then(
                () => setState("told"),
                (error) => {
                  // 409: they can answer by now. Read it again, and the composer comes back.
                  const answers = error instanceof ApiError && error.status === 409;
                  if (answers) void rereadReadiness(true);
                  setState(answers ? undefined : "failed");
                },
              );
            }}
          >
            {tell.tellAdmin}
          </button>
          {state === "failed" && (
            <p role="alert" className="text-aui-bad text-aui-xs">
              {tell.tellFailed}
            </p>
          )}
        </>
      )}
    </div>
  );
}
