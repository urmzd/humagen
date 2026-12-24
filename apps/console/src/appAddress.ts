import type { Client } from "./api.ts";
import type { AppSection } from "./route.ts";

/**
 * How an installed app is named in an address: `/settings/apps/{surface}/{slug}`.
 *
 * A slug comes only from what never changes about an app, its id and the
 * account it is installed on, so renaming the app breaks no link. The id
 * itself always opens it, which is what the server's own links use, and a
 * slug two apps would share names neither: each is then named by its id.
 */
type App = Pick<Client, "id" | "surface" | "identity"> & { managed?: string };

/** What an app would be called in an address if it were the only one. */
function short(app: App): string {
  const owners = app.identity.owners ?? [];
  // An installation on GitHub is one account's: the account names it.
  if (app.surface === "github" && app.managed === "installation" && owners.length === 1)
    return (owners[0] ?? app.id).toLowerCase();
  // An id the server made ends in the workspace or installation it is for.
  for (const mark of [app.identity.team, app.identity.installation]) {
    const tail = mark ? `-${mark.toLowerCase()}` : "";
    const head = tail && app.id.endsWith(tail) ? app.id.slice(0, -tail.length) : "";
    // `slack-t0123` without its workspace is only "slack", which names nothing.
    if (head && head !== app.surface) return head;
  }
  return app.id;
}

/** An app's name in an address, among every app of the workspace. */
export function appSlug(app: App, all: readonly App[]): string {
  const slug = short(app);
  const taken = all.some(
    (other) =>
      other.id !== app.id &&
      other.surface === app.surface &&
      (other.id === slug || short(other) === slug),
  );
  return taken ? app.id : slug;
}

/** The app an address names, by its id first and then by its slug. Two apps never share one. */
export function appAt<T extends App>(
  all: readonly T[],
  name: string,
  surface?: Client["surface"],
): T | undefined {
  const here = all.filter((app) => !surface || app.surface === surface);
  return here.find((app) => app.id === name) ?? here.find((app) => appSlug(app, all) === name);
}

/** An app's page and the pages under it, in their order. */
export function appSections(app: Pick<Client, "surface">): AppSection[] {
  return app.surface === "slack"
    ? ["general", "channels", "people", "links", "capabilities", "activity"]
    : ["general", "repositories", "rules", "people", "links", "capabilities", "activity"];
}

/** The section to show for one an address names: a place the app does not have opens its nearest. */
export function sectionOf(app: Pick<Client, "surface">, section?: AppSection): AppSection {
  const has = appSections(app);
  if (section && has.includes(section)) return section;
  if (section === "channels" || section === "repositories")
    return app.surface === "slack" ? "channels" : "repositories";
  return "general";
}
