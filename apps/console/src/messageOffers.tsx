import { defaultCopy } from "@humagen/components";
import { BringBackIcon } from "@humagen/renderweb";
import type { MoreChoice, MoreOffers } from "@humagen/web";
import type { ReactNode } from "react";
import type { MessageReaction } from "../../../packages/client/src/generated/types.ts";
import type { Run } from "./adapter.ts";
import { useReactions } from "./MessageReactions.tsx";
import { useOutcomeActions } from "./OutcomeActions.tsx";
import { useSideThread } from "./sideThreadOffer.tsx";

/** What a conversation lets the reader do with one message in it. */
export interface MessageHost {
  /** Reactions given so far. */
  items?: MessageReaction[];
  canReact: boolean;
  onReact: (id: string, emoji: string, present: boolean) => Promise<void>;
  /** The reader may save an outcome as a skill or a memory. */
  canLearn?: boolean;
  /** In a side thread: puts an answer of it in the session it came from. */
  onShare?: (run: string) => void;
}

/**
 * Everything a message offers besides Copy and its rating, for the one menu
 * at the end of its row: reactions, a side thread from it, and what an
 * answer's outcome is worth keeping. A message with no host offers nothing.
 */
export function useMessageOffers(
  id: string,
  host: MessageHost | undefined,
  run?: Run,
): {
  offers: MoreOffers;
  marks: ReactNode;
  /** What can be done with the agent that answered, under its name. */
  withAgent: MoreChoice[];
  form: ReactNode;
} {
  const reactions = useReactions({
    id,
    items: host?.items,
    canReact: !!host?.canReact,
    onChange: host?.onReact,
  });
  const side = useSideThread(host && id, run && { name: run.agent, own: false });
  const learned = useOutcomeActions({ run: host && run, canWrite: !!host?.canLearn });
  const share = host?.onShare;
  return {
    offers: {
      emojis: reactions.give,
      choices: [
        ...side.choices,
        ...(share && run
          ? [
              {
                label: defaultCopy.sideThread.postBack,
                icon: <BringBackIcon size={16} />,
                onSelect: () => share(run.id),
              },
            ]
          : []),
        ...learned.choices,
      ],
    },
    marks:
      reactions.given || side.mark ? (
        <>
          {side.mark}
          {reactions.given}
        </>
      ) : null,
    withAgent: side.withAgent,
    form: learned.form,
  };
}
