import { EyeIcon, EyeOffIcon } from "./icons";

/** One size of eye everywhere, so two on a page never differ. */
const SIZE = 14;

/**
 * What ends a line that opens in place: an eye, slashed while it shows what it
 * opened (DES-196). The control around it says whether it is open; this is for
 * the eye alone.
 *
 * A heading or a line of text has it 8px after its last word (`gap-2`). A row
 * in a box or a list has it last, at the row's right edge, after any count or
 * time, so the eyes of a list stand in one column. The screens' layout checks
 * measure both (`scripts/screens/checks.ts`).
 */
export function OpenMark({
  open,
  className = "text-aui-muted",
}: {
  open: boolean;
  className?: string;
}) {
  const Eye = open ? EyeOffIcon : EyeIcon;
  return <Eye size={SIZE} data-eye="" className={`shrink-0 ${className}`} />;
}

/** The same at the end of a `<summary>`, turned by its own `<details>` and never by one around it. */
export function SummaryMark({ className = "text-aui-muted" }: { className?: string }) {
  return (
    <span aria-hidden data-eye="" className={`inline-flex shrink-0 items-center ${className}`}>
      <EyeIcon size={SIZE} className="[details[open]>summary_&]:hidden" />
      <EyeOffIcon size={SIZE} className="hidden [details[open]>summary_&]:block" />
    </span>
  );
}
