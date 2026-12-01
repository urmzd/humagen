import { defaultCopy } from "@humagen/components";
import type { AlertTriage } from "../../../packages/client/src/generated/types.ts";
import { Pill, Reference, type Tone } from "./cards.tsx";

const words = defaultCopy.attention.triage;

/** How a suggested severity is drawn: only Critical is red, as only Urgent is. */
const triageTone: Record<AlertTriage["severity"], Tone> = {
  critical: "bad",
  warning: "warn",
  info: "neutral",
};

/**
 * What the rules, or the workspace's triage agent, suggest about one alert,
 * opened under its row: the probable cause, the next step and related alerts.
 * It is a suggestion: nothing here acts on the alert.
 */
export function TriageDetail({
  id,
  triage,
  related,
}: {
  /** The alert's id, so the panel can be named by its row. */
  id: string;
  triage: AlertTriage;
  /** Where a related alert opens. */
  related: (id: string) => { href: string; open: () => void };
}) {
  const by = triage.source === "agent" ? triage.agent : undefined;
  return (
    <section
      id={`triage-${id}`}
      aria-label={words.label}
      className="flex min-w-0 flex-col gap-3 rounded-aui border border-aui-border bg-aui-bg px-3 py-3 text-aui-sm"
    >
      <header className="flex min-w-0 flex-wrap items-center gap-2">
        <span className="font-medium text-aui-fg">{words.label}</span>
        <Pill tone={triageTone[triage.severity]}>{words.severity[triage.severity]}</Pill>
        <span className="min-w-0 truncate text-aui-xs text-aui-muted">{words.by(by)}</span>
      </header>
      {triage.pending && triage.agent && (
        <p className="text-aui-xs text-aui-muted">{words.pending(triage.agent)}</p>
      )}
      <dl className="grid min-w-0 grid-cols-1 gap-x-4 gap-y-1 sm:grid-cols-[8rem_minmax(0,1fr)]">
        <dt className="text-aui-xs text-aui-muted">{words.cause}</dt>
        <dd className="min-w-0 break-words text-aui-fg">{triage.cause}</dd>
        <dt className="pt-2 text-aui-xs text-aui-muted sm:pt-0">{words.next}</dt>
        <dd className="min-w-0 break-words text-aui-fg">{triage.next_step}</dd>
        {!!triage.related?.length && (
          <>
            <dt className="pt-2 text-aui-xs text-aui-muted sm:pt-0">{words.related}</dt>
            <dd className="flex min-w-0 flex-wrap gap-1.5">
              {triage.related.map((r) => {
                const to = related(r.id);
                return (
                  <Reference
                    key={r.id}
                    label={r.title || r.id}
                    title={`${r.id}: ${r.title}`}
                    href={to.href}
                    onOpen={to.open}
                  />
                );
              })}
            </dd>
          </>
        )}
      </dl>
      {triage.note && <p className="text-aui-xs text-aui-muted">{triage.note}</p>}
      <p className="text-aui-2xs text-aui-muted">{words.suggestion}</p>
    </section>
  );
}
