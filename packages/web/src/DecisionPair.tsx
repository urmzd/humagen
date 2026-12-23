import { defaultCopy } from "@humagen/components";
import { smallButton } from "@humagen/renderweb";
import { Button } from "@humagen/renderweb/ui/button";
import type { ReactNode } from "react";

/**
 * Yes or no about one thing, the same everywhere: Decline, then Approve at the
 * end where the thumb and the eye land. Two words rather than a check and a
 * cross, since a cross also closes and removes. In a list neither is filled,
 * so ten waiting rows do not shout; `primary` fills Approve where the page
 * asks one question (DES-177).
 */
export function DecisionPair({
  about,
  onDecline,
  onApprove,
  busy = false,
  primary = false,
  declineLabel = defaultCopy.decline,
  approveLabel = defaultCopy.approve,
  declineOff = false,
  approveOff = false,
}: {
  /** What is decided, for a screen reader: "Approve: The launch is Tuesday". */
  about: string;
  /** Left out where the reader may only say yes. */
  onDecline?: () => void;
  /** Left out where the reader may only say no. */
  onApprove?: () => void;
  busy?: boolean;
  primary?: boolean;
  declineLabel?: string;
  approveLabel?: string;
  /** Not yet possible, as a decline that needs its reason first. */
  declineOff?: boolean;
  approveOff?: boolean;
}) {
  return (
    <span data-decision-pair="" className="inline-flex shrink-0 items-center gap-1.5">
      {onDecline && (
        <Button
          size="sm"
          variant={primary ? "outline" : "ghost"}
          className={smallButton}
          disabled={busy || declineOff}
          aria-label={`${declineLabel}: ${about}`}
          onClick={onDecline}
        >
          {declineLabel}
        </Button>
      )}
      {onApprove && (
        <Button
          size="sm"
          variant={primary ? "default" : "outline"}
          className={smallButton}
          disabled={busy || approveOff}
          aria-label={`${approveLabel}: ${about}`}
          onClick={onApprove}
        >
          {approveLabel}
        </Button>
      )}
    </span>
  );
}

/**
 * A line of words with what to do about it at its end. The words start on the
 * list's edge and never lose room to the controls: where both do not fit, the
 * controls take the next line, still at the end.
 */
export function WordsRow({
  children,
  end,
  className = "",
  ...data
}: {
  children: ReactNode;
  end?: ReactNode;
  className?: string;
  [data: `data-${string}`]: string | undefined;
}) {
  return (
    <li
      {...data}
      className={`flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 py-1.5 text-aui-sm ${className}`}
    >
      <span className="min-w-0 flex-1 basis-52 whitespace-pre-wrap text-aui-fg [overflow-wrap:anywhere]">
        {children}
      </span>
      {end && <span className="ml-auto flex shrink-0 items-center">{end}</span>}
    </li>
  );
}
