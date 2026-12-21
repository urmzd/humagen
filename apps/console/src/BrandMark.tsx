import { useEntryAgent } from "@humagen/web/entryAgent";
import { HumagenMark, type HumagenMarkMotion } from "@humagen/web/HumagenMark";
import type { Branding } from "./branding.ts";

/**
 * The workspace's logo, in the theme's variant when it has one, or
 * Humagen's mark when it sets none. Until the
 * branding is read the place is kept empty, so one mark never flashes in
 * for another. A place with no branding at hand leaves it out, and draws
 * the logo branding gave every mark (`setEntryAgent`).
 *
 * `motion` moves Humagen's mark, as Home's headline asks. A workspace's own
 * logo is always still.
 */
export function BrandMark({
  branding,
  prominent = false,
  size: given,
  motion,
  fill = false,
}: {
  branding?: Branding | null;
  prominent?: boolean;
  /** A size other than the sidebar's 26px or Home's 36px. */
  size?: number;
  motion?: HumagenMarkMotion;
  /**
   * Fill the place it is drawn in, centred and in its own proportions, as a
   * title card's mark does: an SVG logo at the place's size, a raster logo
   * no larger than its pixels.
   */
  fill?: boolean;
}) {
  const told = useEntryAgent().logo;
  const size = given ?? (prominent ? 36 : 26);
  if (branding === null) return <span aria-hidden style={{ width: size, height: size }} />;
  const logo = branding ? branding.logo : told?.src;
  const dark = branding ? branding.logo_dark : told?.dark;
  if (!logo) return <HumagenMark size={size} motion={motion} />;
  const alt = !branding || branding.wordmark ? "" : branding.logo_alt;
  // Filling a place, each logo by its own type: an SVG at the place's size,
  // a raster no larger than its pixels.
  const sized = (vector?: boolean) =>
    fill
      ? `max-h-full max-w-full object-contain ${vector ? "size-full" : ""}`
      : `w-auto shrink-0 object-contain ${given ? "max-w-32" : prominent ? "h-9 max-w-24" : "h-[26px] max-w-32"}`;
  const img = sized(branding?.logo_vector);
  const style = given ? { height: given } : undefined;
  // Filling a title card, a logo that cannot be read (the platform is not
  // reachable) leaves its place empty rather than a broken picture.
  const onError = fill
    ? (e: { currentTarget: HTMLImageElement }) => {
        e.currentTarget.style.visibility = "hidden";
      }
    : undefined;
  if (!dark) return <img src={logo} alt={alt} className={img} style={style} onError={onError} />;
  // One per theme, so a logo in dark ink is not lost on a dark sidebar.
  return (
    <>
      <img src={logo} alt={alt} className={`${img} dark:hidden`} style={style} onError={onError} />
      <img
        src={dark}
        alt={alt}
        className={`${sized(branding?.logo_dark_vector)} hidden dark:block`}
        style={style}
        onError={onError}
      />
    </>
  );
}

/**
 * The company's own logo ahead of the product's, with a rule between them,
 * for a product that has a name of its own. Nothing where branding sets none.
 */
export function CompanyMark({ branding }: { branding?: Branding | null }) {
  const logo = branding?.company_logo;
  if (!logo) return null;
  const dark = branding.company_logo_dark;
  const alt = branding.company_logo_alt ?? "";
  const drawn = "h-5 w-auto max-w-20 shrink-0 object-contain";
  return (
    <>
      <img src={logo} alt={alt} className={`${drawn} ${dark ? "dark:hidden" : ""}`} />
      {dark && <img src={dark} alt={alt} className={`${drawn} hidden dark:block`} />}
      <span aria-hidden className="h-4 w-px shrink-0 bg-aui-border" />
    </>
  );
}
