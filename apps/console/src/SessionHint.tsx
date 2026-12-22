import { XIcon } from "@humagen/renderweb";
import { titled } from "./branding.ts";
import { href } from "./route.ts";
import { type SessionHints, suggestion } from "./sessionHints.ts";
import { composerIconControl } from "./ui.tsx";

// Session-only UI stays out of the shared home composer.
export function hintFor(hints: SessionHints, draft: string) {
  const hint = suggestion(hints, draft);
  if (!hint) return;
  return {
    ...hint,
    render: (acceptHint: () => void, dismiss: () => void) => (
      <div
        className="flex min-w-0 items-center gap-2 px-2 text-aui-xs text-aui-muted"
        data-session-hint={hint.kind}
      >
        {hint.kind === "connect" ? (
          <a
            className="flex min-h-11 min-w-0 flex-1 items-center hover:text-aui-fg"
            onMouseDown={(event) => event.preventDefault()}
            href={href({ page: "connections", provider: `cred:${hint.text}` })}
          >
            <span>
              <span className="font-medium text-aui-fg underline">Connect {titled(hint.text)}</span>{" "}
              to use it in this session.
            </span>
          </a>
        ) : (
          <button
            type="button"
            className="flex min-h-11 min-w-0 flex-1 items-center gap-2 text-left hover:text-aui-fg"
            // Keep the phone composer expanded until the click lands.
            onMouseDown={(event) => event.preventDefault()}
            onClick={acceptHint}
          >
            <span className="line-clamp-2 break-words">
              <span className="font-medium text-aui-fg">
                {hint.kind === "history" ? "Use again" : "Next step"} ·{" "}
              </span>
              {hint.text}
            </span>
            {hint.kind === "history" && (
              <kbd className="ml-auto hidden rounded border border-aui-border px-1 md:block">
                Tab
              </kbd>
            )}
          </button>
        )}
        <button
          type="button"
          aria-label="Dismiss suggestion"
          className={`${composerIconControl} text-aui-muted hover:text-aui-fg`}
          onMouseDown={(event) => event.preventDefault()}
          onClick={dismiss}
        >
          <XIcon size={14} />
        </button>
      </div>
    ),
  };
}
