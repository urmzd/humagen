import { defaultCopy } from "@humagen/components";
import { ForkIcon } from "@humagen/renderweb";
import { messageActionButton } from "@humagen/web";
import { useMyWork } from "./myWork.tsx";

const words = defaultCopy.sideThread;

/**
 * On a message, an answer or an agent's work: branches the conversation at
 * that point, in a side thread beside it, or opens the one the reader already
 * has from there. It is on the turn itself, since the turn is what a side
 * thread goes on from. Drawn only where one may be opened.
 */
export function SideThreadButton({ turn, bare = false }: { turn: string; bare?: boolean }) {
  const { open, threads } = useMyWork();
  if (!open) return null;
  const has = threads.some((t) => t.through === turn);
  const label = has ? words.reopen : words.open;
  return (
    <button
      type="button"
      data-side-thread={has ? "open" : "new"}
      className={`${messageActionButton} ${bare ? "" : "w-auto gap-1.5 px-2"} ${has ? "text-aui-accent" : ""}`}
      aria-label={label}
      title={label}
      onClick={() => open(turn)}
    >
      <ForkIcon size={16} aria-hidden />
      {!bare && <span className="text-aui-xs max-sm:hidden">{words.open}</span>}
    </button>
  );
}
