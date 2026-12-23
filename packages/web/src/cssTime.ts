/**
 * A theme duration (`--aui-dur-row`) as the page has it, in milliseconds.
 * A built stylesheet writes 180ms as .18s, so the unit is read, never
 * assumed: taken as a bare number that is a fifth of a millisecond, and
 * nothing is seen to move (DES-181).
 */
export function cssTime(name: string, otherwise: number, of?: Element): number {
  if (typeof document === "undefined") return otherwise;
  const said = getComputedStyle(of ?? document.documentElement)
    .getPropertyValue(name)
    .trim();
  const amount = Number.parseFloat(said);
  if (!Number.isFinite(amount)) return otherwise;
  return said.endsWith("ms") ? amount : said.endsWith("s") ? amount * 1000 : otherwise;
}
