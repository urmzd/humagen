import { defaultCopy } from "@humagen/components";
import { XIcon } from "@humagen/renderweb";
import { useId } from "react";
import { Fold } from "./Fold.tsx";
import type { HomeSuggestion } from "./HomePage.tsx";
import { button, MoreMenu, Problem } from "./ui.tsx";

/**
 * The coordinator's suggested next steps on Home, read only when there are
 * some (pages.ts). Each step's controls are described by the step itself, so
 * a screen reader tells one step's ⋯ from the next. A step dismissed and
 * refused is put back (useMarks), and the steps say it could not be dismissed
 * (`refused`, kept by HomePage while the steps are put away).
 */
export function HomeSteps({
  suggestions,
  onDraft,
  onDismiss,
  refused = false,
}: {
  suggestions: readonly HomeSuggestion[];
  onDraft: (suggestion: HomeSuggestion) => void;
  onDismiss?: (suggestion: HomeSuggestion) => void;
  refused?: boolean;
}) {
  const id = useId();
  const first = suggestions[0];
  if (!first) return null;
  const copy = defaultCopy.home;
  return (
    <>
      <Fold
        spread
        className="w-full max-w-lg rounded-aui-lg border border-aui-border bg-aui-surface text-left"
        summaryClassName="px-4 py-3"
        label={
          <>
            {copy.suggestedActions}
            <span className="block truncate pt-1 text-aui-muted [details[open]>summary_&]:hidden">
              {first.action}
            </span>
          </>
        }
      >
        <ul className="divide-y divide-aui-border border-aui-border border-t">
          {suggestions.map((suggestion, at) => (
            <li key={suggestion.thread} className="flex min-w-0 flex-col items-start gap-2 p-4">
              <p id={`${id}-${at}`} className="w-full break-words font-medium text-aui-sm">
                {suggestion.action}
              </p>
              <p className="w-full break-words text-aui-xs text-aui-muted">{suggestion.summary}</p>
              <span className="flex items-center gap-2">
                <button
                  type="button"
                  aria-describedby={`${id}-${at}`}
                  className={`${button} pointer-coarse:min-h-11`}
                  onClick={() => onDraft(suggestion)}
                >
                  {copy.draftAction}
                </button>
                {onDismiss && (
                  <MoreMenu
                    label={copy.stepMore}
                    describedBy={`${id}-${at}`}
                    items={[
                      {
                        label: copy.dismissStep,
                        icon: <XIcon size={16} />,
                        onSelect: () => onDismiss(suggestion),
                      },
                    ]}
                  />
                )}
              </span>
            </li>
          ))}
        </ul>
      </Fold>
      {refused && <Problem message={copy.dismissStepFailed} />}
    </>
  );
}
