import { type Copy, defaultCopy } from "@humagen/components";
import { CopyButton, CopyIcon, TextSelectIcon } from "@humagen/renderweb";
import { type ReactNode, useRef } from "react";
import { MoreMenu, type MoreOffers, selectText } from "./MoreMenu";

export const messageActionButton =
  "inline-flex size-8 pointer-coarse:size-11 shrink-0 items-center justify-center rounded-aui-sm text-aui-muted transition-colors hover:bg-aui-hover hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent aria-pressed:text-aui-accent";

/**
 * The same row under a person's message and an agent's answer: Copy, the
 * rating of an answer, and one ⋮ for everything else. Reactions given are
 * drawn after it, where they move no control. It is always shown, and its
 * controls are small so that it stays quiet (theme.css): nothing in it
 * appears or fades on hover. The first mark, not its button, lines up with
 * the message's edge. Holding the message opens what the ⋮ holds,
 * with Copy first.
 */
export function MessageActionRow({
  text,
  copy = defaultCopy,
  copyLabel,
  copyControl,
  offers = {},
  marks,
  end = false,
  children,
}: {
  text: string;
  copy?: Copy;
  copyLabel: string;
  copyControl?: ReactNode;
  /** What the ⋮ holds: reactions, then choices. */
  offers?: MoreOffers;
  /** What is true of the message already: reactions given, the reader's side thread from it. */
  marks?: ReactNode;
  /** The row ends at the message's right edge, so what is added goes before it. */
  end?: boolean;
  /** The rating of an answer. */
  children?: ReactNode;
}) {
  const row = useRef<HTMLDivElement>(null);
  return (
    <div
      ref={row}
      role="toolbar"
      aria-label={copy.conversation.messageActions}
      className={`aui-message-actions flex min-w-0 flex-wrap items-center gap-0.5 empty:hidden ${end ? "ml-2 justify-end pointer-fine:-mr-[7px]" : "pointer-fine:-ml-[7px]"}`}
      data-end={end || undefined}
    >
      {end && marks}
      {text && (copyControl ?? <CopyButton text={text} label={copyLabel} note="above" />)}
      {children}
      <MoreMenu
        copy={copy}
        offers={offers}
        holds="[data-turn-id]"
        holdFirst={(held) =>
          text
            ? [
                {
                  label: copy.conversation.copyShort,
                  icon: <CopyIcon size={16} />,
                  // The row's own Copy, which also says that it copied.
                  onSelect: () =>
                    [...(row.current?.querySelectorAll("button") ?? [])]
                      .find((b) => b.getAttribute("aria-label") === copyLabel)
                      ?.click(),
                },
                {
                  label: copy.conversation.selectText,
                  icon: <TextSelectIcon size={16} />,
                  onSelect: () => selectText(held),
                },
              ]
            : []
        }
      />
      {!end && marks}
    </div>
  );
}
