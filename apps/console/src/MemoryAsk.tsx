import { defaultCopy } from "@humagen/components";
import { ShimmerVerb, XIcon } from "@humagen/renderweb";
import { useQueue } from "@humagen/web";
import { useRef, useState } from "react";
import { ApiError, type MemoryAnswer } from "./api.ts";
import { Composer } from "./Composer.tsx";
import { Presence, Problem } from "./ui.tsx";

const words = defaultCopy.memoryKeeping.ask;

/**
 * The bar under a memory: ask it a question, or ask it to change, in your
 * own words. The answer shows above the bar with the notes it came from.
 * A change is never made on the answer's word: what it asks to change comes
 * back as proposals, kept or discarded in the memory itself (`onAnswered`
 * reads them in). One answer is shown at a time; the next replaces it.
 */
export function MemoryAsk({
  ask,
  onAnswered,
  placeholder = words.placeholder,
}: {
  ask: (text: string, signal: AbortSignal) => Promise<MemoryAnswer>;
  /** Read the notes again: the answer may have filed proposals. */
  onAnswered: (answer: MemoryAnswer) => void;
  placeholder?: string;
}) {
  const [answer, setAnswer] = useState<MemoryAnswer | null>(null);
  const [problem, setProblem] = useState("");
  const [asking, setAsking] = useState(false);
  const abort = useRef<AbortController | null>(null);
  const queue = useQueue({
    onStart: (message) => {
      const controller = new AbortController();
      abort.current = controller;
      setProblem("");
      setAsking(true);
      ask(message.text, controller.signal)
        .then((reply) => {
          setAnswer(reply);
          onAnswered(reply);
          queue.turnEnded("done");
        })
        .catch((e: unknown) => {
          if (controller.signal.aborted) {
            queue.turnEnded("stopped");
            return;
          }
          // The request stays in the bar to edit and send again.
          queue.reject();
          setProblem(e instanceof ApiError && e.message ? e.message : words.failed);
        })
        .finally(() => setAsking(false));
    },
    onInterrupt: () => abort.current?.abort(),
  });

  return (
    <div className="flex flex-col gap-2" data-testid="memory-ask">
      <Presence when={answer !== null && !asking}>
        {(leaving) =>
          answer && (
            <section
              aria-label={words.label}
              data-leaving={leaving}
              className="humagen-note flex items-start gap-2 rounded-aui-lg border border-aui-border bg-aui-surface px-4 py-3"
            >
              {/* A long answer scrolls in its card, so the memory stays in view above it. */}
              <div className="aui-scroll flex max-h-[min(16rem,40dvh)] min-w-0 flex-1 flex-col gap-2 overflow-y-auto">
                <p className="whitespace-pre-wrap text-aui-sm text-aui-fg">{answer.answer}</p>
                {answer.used.length > 0 && (
                  <div className="flex flex-col gap-1">
                    <p className="text-aui-2xs text-aui-muted">{words.used(answer.used.length)}</p>
                    <ul className="flex flex-col gap-0.5">
                      {answer.used.map((n) => (
                        <li
                          key={n.id}
                          className="flex items-start gap-2 text-aui-xs text-aui-muted"
                        >
                          <span
                            aria-hidden
                            className="mt-[7px] size-1 shrink-0 rounded-full bg-aui-muted"
                          />
                          <span className="min-w-0">{n.text}</span>
                        </li>
                      ))}
                    </ul>
                  </div>
                )}
                {answer.proposals.length > 0 && (
                  <p className="text-aui-xs text-aui-fg">
                    {words.proposed(answer.proposals.length)}
                  </p>
                )}
              </div>
              <button
                type="button"
                aria-label={words.dismiss}
                title={words.dismiss}
                className="inline-flex size-7 shrink-0 items-center justify-center rounded-aui text-aui-muted hover:bg-aui-hover hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent pointer-coarse:size-11"
                onClick={() => setAnswer(null)}
              >
                <XIcon size={14} />
              </button>
            </section>
          )
        }
      </Presence>
      {asking && (
        <output className="humagen-fade block px-1 text-aui-sm text-aui-muted">
          <ShimmerVerb>{`${words.thinking}…`}</ShimmerVerb>
        </output>
      )}
      <Problem message={problem} />
      <Composer attach={false} label={words.label} placeholder={placeholder} queue={queue} />
    </div>
  );
}
