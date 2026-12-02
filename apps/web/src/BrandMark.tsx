import { HumagenMark } from "@humagen/web/HumagenMark";
import type { Branding } from "./branding.ts";

/**
 * The workspace's logo, in the theme's variant when it has one, or
 * Humagen's mark when it sets none. Until the
 * branding is read the place is kept empty, so one mark never flashes in
 * for another.
 */
export function BrandMark({
  branding,
  prominent = false,
}: {
  branding: Branding | null;
  prominent?: boolean;
}) {
  const size = prominent ? 36 : 26;
  if (!branding) return <span aria-hidden style={{ width: size, height: size }} />;
  if (!branding.logo) return <HumagenMark size={size} />;
  const alt = branding.wordmark ? "" : branding.logo_alt;
  const img = `w-auto shrink-0 object-contain ${prominent ? "h-9 max-w-24" : "h-[26px] max-w-32"}`;
  if (!branding.logo_dark) return <img src={branding.logo} alt={alt} className={img} />;
  // One per theme, so a logo in dark ink is not lost on a dark sidebar.
  return (
    <>
      <img src={branding.logo} alt={alt} className={`${img} dark:hidden`} />
      <img src={branding.logo_dark} alt={alt} className={`${img} hidden dark:block`} />
    </>
  );
}
