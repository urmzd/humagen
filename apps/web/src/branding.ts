import { spelled } from "@humagen/core/spelling";
import { configureEntryAgent } from "@humagen/web/entryAgent";
import { agentLook } from "./agentHues.ts";
import type { Branding } from "./api.ts";

export type { Branding };

/** The page's own name, which the server writes into index.html from the deployment's branding. */
function servedName(): string {
  if (typeof document === "undefined") return "Humagen";
  const meta = document.querySelector<HTMLMetaElement>('meta[name="application-name"]');
  return meta?.content || "Humagen";
}

/** A meta tag the server wrote into the page, or null. */
function served(meta: string): string | null {
  if (typeof document === "undefined") return null;
  return document.querySelector<HTMLMetaElement>(`meta[name="${meta}"]`)?.content || null;
}

/**
 * What the console calls itself before the workspace's branding is read: the
 * deployment's name, and its logo when it has one, at the address that serves
 * it to anyone (internal/branding, publicLogo).
 */
export function servedBranding(name = servedName()): Branding {
  return {
    name,
    wordmark: name,
    title: name,
    logo: served("humagen-logo"),
    logo_dark: served("humagen-logo-dark"),
    logo_alt: served("humagen-logo-alt") ?? name,
    logo_vector: served("humagen-logo-vector") === "true",
    logo_dark_vector: served("humagen-logo-dark-vector") === "true",
    style: null,
    starters: null,
    copy: {},
    entry_agent: "humagen",
    terms_url: null,
  };
}

/** The product's name and the workspace's page of terms, once branding is applied. */
let brand: { name: string; terms: string | null } = { name: "", terms: null };

/** The product's name from the branding, "" before it is applied. Not the copy key `product`. */
export function productName(): string {
  return brand.name;
}

/** The page of terms the composer's notice links to, or null. Only https with a host is a link. */
export function termsUrl(): string | null {
  return brand.terms;
}

/** Remember the product's name and its page of terms. Anything but an https address is no page. */
export function setBrand(name: string, terms?: string | null): void {
  brand = { name, terms: httpsAddress(terms) };
}

function httpsAddress(address: string | null | undefined): string | null {
  if (!address?.startsWith("https://")) return null;
  try {
    const url = new URL(address);
    return url.protocol === "https:" && url.hostname ? address : null;
  } catch {
    return null;
  }
}

/** The entry agent's own name, and the name people see it by, once branding is applied. */
let entry = { agent: "", name: "" };

/**
 * Remember the workspace's entry agent and the name it is shown by. Empty
 * forgets it. Every mark is told too (`configureEntryAgent`): the entry
 * agent's face is the product's mark, or the workspace's `logo` when it has
 * one.
 */
export function setEntryAgent(
  agent: string,
  name: string,
  logo?: { src: string; dark?: string },
): void {
  entry = { agent, name };
  configureEntryAgent({ agent, name, logo });
}

/** The name the workspace typed for its entry agent, when `name` is that agent. */
function entryName(name: string): string {
  return entry.agent !== "" && name === entry.agent ? entry.name : "";
}

/**
 * The name people see for an agent: its look's display name, else the
 * workspace's name for its entry agent, else its handle in title case. A
 * name a person typed is shown as typed; only a handle is written as a name.
 */
export function agentShown(name: string): string {
  return agentLook(name)?.display_name || entryName(name) || titled(name);
}

/** A handle as words in title case, with known words spelled their own way. */
export function titled(handle: string): string {
  return handle
    .split(/[-_\s]+/)
    .filter(Boolean)
    .map((word) => spelled(word) ?? word.charAt(0).toUpperCase() + word.slice(1))
    .join(" ");
}

/**
 * The name an agent is known by before any look: what its default bot is
 * drawn from, so naming an agent never changes its face.
 */
export function brandShown(name: string): string {
  return entryName(name) || name;
}

/**
 * Write the workspace's text over the console's own, in place, by key such
 * as navigation.agents. Only a key that names a string is written: the
 * server checks the keys, and this keeps a stale one from breaking a page.
 * Text a module reads once, as it loads, keeps the console's own.
 */
export function applyCopy(target: object, overrides: Record<string, string>): void {
  for (const [key, value] of Object.entries(overrides)) {
    const path = key.split(".");
    const last = path.pop();
    let node: unknown = target;
    for (const part of path) {
      node = node && typeof node === "object" ? (node as Record<string, unknown>)[part] : undefined;
    }
    if (
      last &&
      node &&
      typeof node === "object" &&
      typeof (node as Record<string, unknown>)[last] === "string"
    ) {
      (node as Record<string, unknown>)[last] = value;
    }
  }
}

/**
 * The data-accent a person's accent choice is drawn with. workspace, and no
 * choice yet, is the workspace's branded accent, which is red without one.
 */
export function accentAttribute(accent?: string): string {
  return !accent || accent === "workspace" ? "brand" : accent;
}

/**
 * Brand the console's text: the product's own sender and the entry agent
 * are called by the product's name, then the workspace's text by key goes
 * over the console's own, so a copy key for the sender still wins.
 */
export function brandCopy(target: { product?: unknown }, branding: Branding): void {
  if (typeof target.product === "string") target.product = branding.name;
  setEntryAgent(
    branding.entry_agent || "",
    branding.name,
    branding.logo ? { src: branding.logo, dark: branding.logo_dark || undefined } : undefined,
  );
  setBrand(branding.name, branding.terms_url);
  applyCopy(target, branding.copy ?? {});
}
