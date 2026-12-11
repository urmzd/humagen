import { defaultCopy } from "@humagen/components";
import { useEffect, useState } from "react";
import { ApiError, api, type Person, type RoleGrant, type WaitingPerson } from "./api.ts";
import { ago, button, Empty, Page, Problem, rows, SearchField, SkeletonRows, Tabs } from "./ui.tsx";

const words = defaultCopy.directory;

/**
 * People: everyone in the workspace, by name and handle with their own picture
 * and their role, and in Waiting, who signed in holding no role, with the
 * groups that would grant one (RFC 0019). Agents and projects have pages of
 * their own.
 */
export function DirectoryPage({
  can,
  view,
  onView,
}: {
  can: (permission: string) => boolean;
  /** Waiting, or everyone with a role when left out. */
  view?: "waiting";
  onView?: (view?: "waiting") => void;
}) {
  const readable = can("people:read");
  // Waiting is a tab where the address can hold it.
  const tabbed = onView !== undefined;
  const [waiting, setWaiting] = useState<
    { people: WaitingPerson[]; grants: RoleGrant[] } | "failed" | undefined
  >();
  useEffect(() => {
    if (!readable || !tabbed) return;
    let live = true;
    api.peopleWaiting().then(
      (r) => live && setWaiting({ people: r.waiting ?? [], grants: r.grants ?? [] }),
      () => live && setWaiting("failed"),
    );
    return () => {
      live = false;
    };
  }, [readable, tabbed]);
  const v = words.views;
  return (
    <Page
      title={words.title}
      tabs={
        readable && tabbed ? (
          <Tabs<"people" | "waiting">
            label={v.label}
            value={view ?? "people"}
            tabs={[
              { id: "people", label: v.people },
              {
                id: "waiting",
                label: v.waiting,
                count: typeof waiting === "object" ? waiting.people.length : undefined,
              },
            ]}
            onChange={(next) => onView?.(next === "waiting" ? "waiting" : undefined)}
          />
        ) : undefined
      }
    >
      {!readable ? (
        <Empty inline title={words.empty.people} />
      ) : view === "waiting" && tabbed ? (
        <Waiting waiting={waiting} />
      ) : (
        <People />
      )}
    </Page>
  );
}

/**
 * Who signed in holding no role, whoever came most recently first: their
 * name, the person ID a grant names, and when they last tried. Under them,
 * the groups that grant each role, for an admin to add them to.
 */
function Waiting({
  waiting,
}: {
  waiting: { people: WaitingPerson[]; grants: RoleGrant[] } | "failed" | undefined;
}) {
  const w = words.waiting;
  if (waiting === undefined) return <SkeletonRows count={3} />;
  if (waiting === "failed") return <Problem message={w.failed} />;
  if (waiting.people.length === 0) return <Empty inline title={w.empty} />;
  const grants = waiting.grants.filter((g) => g.groups.length > 0);
  return (
    <section className="flex flex-col gap-4" aria-label={words.views.waiting}>
      <ul className={rows}>
        {waiting.people.map((p) => (
          <li
            key={`${p.subject ?? p.name ?? ""}:${p.first_seen}`}
            className="flex items-center gap-3 py-2.5"
          >
            <span aria-hidden className="size-8 shrink-0 rounded-full bg-aui-hover" />
            <span className="min-w-0 flex-1">
              <span className="block truncate text-aui-sm text-aui-fg">{p.name || p.subject}</span>
              <span className="block truncate text-aui-xs text-aui-muted">
                {[p.subject ? w.id(p.subject) : "", w.seen(ago(p.seen_at))]
                  .filter(Boolean)
                  .join(" | ")}
              </span>
            </span>
          </li>
        ))}
      </ul>
      {grants.length > 0 && (
        <section aria-label={w.grants} className="flex flex-col gap-1">
          <h2 className="text-aui-xs text-aui-muted">{w.grants}</h2>
          <ul className="flex flex-col gap-1 text-aui-sm text-aui-fg">
            {grants.map((g) => (
              <li key={g.role} className="break-words">
                {w.grant(g.role, g.groups)}
              </li>
            ))}
          </ul>
        </section>
      )}
    </section>
  );
}

/** A person's picture: their own photo, or a still, neutral circle. Never a letter in a box. */
function Face({ person, size = 32 }: { person: Person; size?: number }) {
  if (person.picture) {
    return (
      <img
        src={person.picture}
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
      className="shrink-0 rounded-full bg-aui-hover"
      style={{ width: size, height: size }}
    />
  );
}

function People() {
  const [q, setQ] = useState("");
  const [people, setPeople] = useState<Person[] | null>(null);
  const [next, setNext] = useState<string | null>(null);
  const [problem, setProblem] = useState<string | null>(null);

  useEffect(() => {
    let live = true;
    const timer = window.setTimeout(() => {
      api
        .people({ q: q.trim() || undefined })
        .then((page) => {
          if (!live) return;
          setPeople(page.people);
          setNext(page.next);
          setProblem(null);
        })
        .catch((e) => live && setProblem(e instanceof ApiError ? e.message : words.failed));
    }, 200);
    return () => {
      live = false;
      window.clearTimeout(timer);
    };
  }, [q]);

  const more = () => {
    if (!next) return;
    api
      .people({ q: q.trim() || undefined, before: next })
      .then((page) => {
        setPeople((was) => [...(was ?? []), ...page.people]);
        setNext(page.next);
      })
      .catch((e) => setProblem(e instanceof ApiError ? e.message : words.failed));
  };

  return (
    <section className="flex flex-col gap-4" aria-label={words.tabs.people}>
      <SearchField label={words.search} value={q} onChange={setQ} />
      <Problem message={problem} />
      {people === null ? (
        <SkeletonRows count={5} />
      ) : people.length === 0 ? (
        <Empty inline title={q.trim() ? words.noMatch : words.empty.people} />
      ) : (
        <ul className={rows}>
          {people.map((p) => (
            <li key={p.handle} className="flex items-center gap-3 py-2.5">
              <Face person={p} />
              <span className="min-w-0 flex-1">
                <span className="block truncate text-aui-sm text-aui-fg">
                  {p.name || words.handle(p.handle)}
                </span>
                <span className="block truncate text-aui-xs text-aui-muted">
                  {words.handle(p.handle)} | {words.roles(p.roles)}
                  {p.projects && p.projects.length > 0 && (
                    <span className="ml-3">
                      {words.personProjects(
                        p.projects.map((proj) => proj.title || proj.name),
                        p.projects_more ?? 0,
                      )}
                    </span>
                  )}
                </span>
              </span>
            </li>
          ))}
        </ul>
      )}
      {next && (
        <button type="button" className={`${button} self-start`} onClick={more}>
          {words.more}
        </button>
      )}
    </section>
  );
}
