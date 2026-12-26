import { EyeIcon, EyeOffIcon } from "./icons";

/**
 * What ends a line that opens in place: an eye, slashed while it shows what it
 * opened (DES-196). The control around it says whether it is open; this is for
 * the eye alone.
 */
export function OpenMark({
  open,
  size = 14,
  className = "text-aui-muted",
}: {
  open: boolean;
  size?: number;
  className?: string;
}) {
  return open ? (
    <EyeOffIcon size={size} className={className} />
  ) : (
    <EyeIcon size={size} className={className} />
  );
}

/** The same at the end of a `<summary>`, turned by its own `<details>` and never by one around it. */
export function SummaryMark({
  size = 14,
  className = "text-aui-muted",
}: {
  size?: number;
  className?: string;
}) {
  return (
    <span aria-hidden className={`inline-flex shrink-0 items-center ${className}`}>
      <EyeIcon size={size} className="[details[open]>summary_&]:hidden" />
      <EyeOffIcon size={size} className="hidden [details[open]>summary_&]:block" />
    </span>
  );
}
