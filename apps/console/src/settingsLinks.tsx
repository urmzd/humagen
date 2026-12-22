import type { Preferences } from "./api.ts";

/*
 * What the sidebar's account row needs of settings: the person's picture,
 * and whether they put Get Started off. They live apart from Settings.tsx so the sidebar,
 * which every page shows, does not load the settings pages.
 */

/** A person's picture, or their initial when they have none. */
export function Avatar({
  name,
  prefs,
  size = 28,
}: {
  name: string;
  prefs: Preferences | null;
  size?: number;
}) {
  if (prefs?.has_photo) {
    return (
      <img
        src={`/api/v1/preferences/photo?v=${prefs.photo_version}`}
        alt=""
        width={size}
        height={size}
        className="shrink-0 rounded-full object-cover"
        style={{ width: size, height: size }}
      />
    );
  }
  return (
    <span
      aria-hidden
      className="inline-flex shrink-0 items-center justify-center rounded-full bg-aui-hover font-medium text-aui-fg"
      style={{
        width: size,
        height: size,
        fontSize: Math.max(12, Math.round(size * 0.42)),
        lineHeight: 1,
      }}
    >
      {(name.trim()[0] ?? "?").toUpperCase()}
    </span>
  );
}

const SETUP_LEFT = "humagen:setup-left";

/** The person put Get Started off: it no longer opens by itself. */
export function noteSetupLeft(): void {
  try {
    localStorage.setItem(SETUP_LEFT, "1");
  } catch {}
}

/** Whether the person put Get Started off in this browser. */
export function setupLeft(): boolean {
  try {
    return localStorage.getItem(SETUP_LEFT) === "1";
  } catch {
    return false;
  }
}
