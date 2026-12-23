import { defaultCopy } from "@humagen/components";
import { XIcon } from "@humagen/renderweb";
import { type ReactNode, useState } from "react";
import type { Run } from "./adapter.ts";
import { BrandMark } from "./BrandMark.tsx";
import type { Branding } from "./branding.ts";
import { HomeSteps, NotReady } from "./pages.ts";
import { useReadiness } from "./readiness.ts";

export type HomeSuggestion = { thread: string; run: string; summary: string; action: string };

/** Use the latest coordinator reply in each of the reader's own conversations but dismissed ones. */
export function coordinatorSuggestions(
  runs: readonly Run[],
  coordinator: string,
  subject: string,
  dismissed: readonly string[] = [],
): HomeSuggestion[] {
  const own = runs
    .filter(
      (run) =>
        run.agent === coordinator &&
        run.actor?.user === subject &&
        !run.parent &&
        run.origin === "api",
    )
    .sort((a, b) => b.updated_at.localeCompare(a.updated_at));
  const seen = new Set<string>();
  const suggestions: HomeSuggestion[] = [];
  for (const run of own) {
    if (!run.thread || seen.has(run.thread)) continue;
    seen.add(run.thread);
    const outcome = run.outcome;
    const action = outcome?.next_action?.trim();
    if (run.status !== "completed" || outcome?.kind !== "recommendation" || !action) continue;
    if (dismissed.includes(run.id)) continue;
    suggestions.push({ thread: run.thread, run: run.id, summary: outcome.summary, action });
    if (suggestions.length === 3) break;
  }
  return suggestions;
}

/**
 * Before the first message, the prompt is the page. Chat owns its controls and submission.
 *
 * The headline mark is the product at rest: Humagen's mark, in the brand's
 * own ink, makes one shallow wave about every 7 seconds, and it thinks from
 * Send until the conversation opens (`sending`). It is the one thing on Home
 * that moves while Home waits on the person, by the owner's exception
 * (DES-094). A workspace's own logo is still, and so is reduced motion.
 */
export function HomePage({
  greeting,
  branding,
  sending = false,
  canRun,
  hasAgents,
  banner,
  below,
  suggestions = [],
  onSuggestion,
  onDismissSuggestion,
  children,
}: {
  banner?: HomeAnnouncement;
  greeting: string;
  branding?: Branding;
  /** A first message is on its way: the mark thinks until its conversation opens. */
  sending?: boolean;
  canRun: boolean;
  hasAgents: boolean;
  /** Optional project and artifact shortcuts under the prompt. */
  below?: ReactNode;
  suggestions?: readonly HomeSuggestion[];
  onSuggestion?: (suggestion: HomeSuggestion) => void;
  /** Leaves a step off Home; a refusal puts it back, and the steps say so. */
  onDismissSuggestion?: (suggestion: HomeSuggestion) => Promise<unknown>;
  children: ReactNode;
}) {
  // Agents cannot answer yet: the composer's slot says so instead (RFC 0019).
  // A sandbox that cannot start only takes their tools, so the composer stays
  // and a line under it says so.
  const ready = useReadiness();
  const toolsOff = ready?.ok === false && ready.cause === "sandbox_down";
  const [refused, setRefused] = useState(false);
  return (
    <section
      aria-label="New session"
      className="humagen-home aui-scroll humagen-fade relative min-h-0 flex-1 overflow-y-auto"
    >
      <div className="humagen-home-layout mx-auto flex w-full max-w-2xl flex-col md:max-w-3xl">
        <div className="humagen-home-stage">
          {banner && <AnnouncementBanner announcement={banner} />}
          <div className="humagen-home-greeting flex flex-col items-center justify-center gap-4 px-4 pb-7">
            {branding && (
              <span aria-hidden className="flex shrink-0 text-aui-fg">
                <BrandMark branding={branding} size={44} motion={sending ? "thinking" : "idle"} />
              </span>
            )}
            <h1 className="humagen-display text-balance text-center text-[clamp(1.5rem,3vw,2.25rem)] font-medium leading-tight text-aui-fg">
              {greeting}
            </h1>
            {canRun && onSuggestion && suggestions.length > 0 && (
              <HomeSteps
                suggestions={suggestions}
                onDraft={onSuggestion}
                refused={refused}
                onDismiss={
                  onDismissSuggestion &&
                  ((s) => {
                    setRefused(false);
                    onDismissSuggestion(s).catch(() => setRefused(true));
                  })
                }
              />
            )}
          </div>
          <div className="humagen-home-prompt">
            {!canRun ? (
              <p className="px-6 text-center text-aui-sm text-aui-muted">
                You do not have permission to start conversations in this workspace.
              </p>
            ) : ready?.ok === false && !toolsOff ? (
              <NotReady ready={ready} />
            ) : !hasAgents ? (
              <p className="px-6 text-center text-aui-sm text-aui-muted">
                An agent needs to be configured before you can start a conversation.
              </p>
            ) : (
              <>
                {children}
                {toolsOff && <NotReady ready={ready} />}
              </>
            )}
          </div>
          {below}
        </div>
      </div>
    </section>
  );
}

/** A retained inbox announcement with that reader's own read/hide actions. */
export interface HomeAnnouncement {
  id: string;
  source: string;
  title: string;
  text: string;
  unread: boolean;
  busy?: boolean;
  onRead: () => void;
  onHide: () => void;
  onOpen?: () => void;
}
/**
 * A company announcement on Home: one quiet card at the top of the page,
 * its title, a link to open it, and X to hide it for the reader. It sits
 * over the page's top edge, so the greeting and prompt never move for it.
 */
export function AnnouncementBanner({ announcement: a }: { announcement: HomeAnnouncement }) {
  const c = defaultCopy.home.banner;
  return (
    <section
      aria-label={c.label}
      className="absolute inset-x-0 top-16 z-10 mx-auto flex w-[calc(100%_-_2rem)] max-w-xl items-center gap-3 rounded-aui-lg bg-aui-hover/70 py-1.5 pr-1.5 pl-4 text-aui-sm md:top-4"
    >
      <p className="min-w-0 flex-1 truncate text-aui-fg">{a.title}</p>
      {a.onOpen && (
        <button
          type="button"
          onClick={a.onOpen}
          className="shrink-0 rounded-aui-sm text-aui-xs text-aui-muted underline underline-offset-4 hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent"
        >
          {c.open}
        </button>
      )}
      <button
        type="button"
        aria-label={c.hide}
        title={c.hide}
        disabled={a.busy}
        onClick={() => {
          if (!a.busy) a.onHide();
        }}
        className="inline-flex size-8 pointer-coarse:size-11 shrink-0 items-center justify-center rounded-aui text-aui-muted hover:bg-aui-hover hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent disabled:opacity-50"
      >
        <XIcon size={14} aria-hidden="true" />
      </button>
    </section>
  );
}
