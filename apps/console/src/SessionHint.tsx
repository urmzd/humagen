import { XIcon } from "@humagen/renderweb";
import { useState } from "react";
import { titled } from "./branding.ts";
import type { ComposerHints } from "./composerTypes.ts";
import { href } from "./route.ts";
import { type SessionHints, suggestion } from "./sessionHints.ts";
import { composerIconControl } from "./ui.tsx";

// Session-only UI stays out of the shared home composer.
export function useSessionHint(hints?: SessionHints): ComposerHints | undefined {
  const [dismissed, setDismissed] = useState<string>();
  if (!hints) return;
  return (draft, focus) => {
    const hint = suggestion(hints, draft);
    if (!hint || hint.text === dismissed) return;
    const dismiss = () => {
      setDismissed(hint.text);
      focus();
    };
    const acceptHint = () => focus(hint.text);
    return {
      onKeyDown(e) {
        if (e.nativeEvent.isComposing || e.ctrlKey || e.metaKey || e.altKey || e.shiftKey)
          return false;
        if (e.key === "Escape") {
          e.preventDefault();
          dismiss();
          return true;
        }
        if (
          e.key !== "Tab" ||
          hint.kind !== "history" ||
          e.currentTarget.selectionStart !== draft.length ||
          e.currentTarget.selectionEnd !== draft.length
        )
          return false;
        e.preventDefault();
        acceptHint();
        return true;
      },
      content: (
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
                <span className="font-medium text-aui-fg underline">
                  Connect {titled(hint.text)}
                </span>{" "}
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
  };
}
