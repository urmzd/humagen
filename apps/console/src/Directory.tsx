import { defaultCopy } from "@humagen/components";
import { PencilIcon, ProjectIcon } from "@humagen/renderweb";
import { UndoNote } from "@humagen/web";
import { type FormEvent, useEffect, useState } from "react";
import {
  ApiError,
  api,
  type Me,
  type Person,
  type Preferences,
  type RoleGrant,
  type WaitingPerson,
} from "./api.ts";
import { Reference, Tag } from "./cards.tsx";
import { InviteDrawer, OpenInvites } from "./Invites.tsx";
import { type Invite, openInvites, type SentInvite } from "./invitesApi.ts";
import { PersonMark } from "./PersonMark.tsx";
import { mayGive, type RoleChange, RolePicker, useRoleChange } from "./PersonRole.tsx";
import type { RolesOffered } from "./rolesApi.ts";
import { href } from "./route.ts";
import {
  ago,
  button,
  Confirm,
  Empty,
  field,
  LoadMore,
  Page,
  Problem,
  primary,
  rows,
  SearchField,
  SkeletonRows,
  Tabs,
} from "./ui.tsx";

const words = defaultCopy.directory;

/**
 * People: everyone in the workspace, by name and handle with their own picture
 * and their role, and in Waiting, who signed in holding no role, with the
 * groups that would grant one (RFC 0019). Agents and projects have pages of
 * their own. The reader changes their own name in place on their row. An admin
 * gives, changes and takes away roles on the rows of both, where the server
 * keeps them; a role from the server's configuration is only shown (DES-194).
 * They also invite someone by email address, and the invites nobody has used
 * yet are under Waiting (DES-195).
 */
export function DirectoryPage({
  can,
  view,
  onView,
  me,
  prefs,
  onPrefs,
}: {
  can: (permission: string) => boolean;
  /** Waiting, or everyone with a role when left out. */
  view?: "waiting";
  onView?: (view?: "waiting") => void;
  /** The reader, whose own row says You. */
  me?: Me;
  /** The reader's saved preferences, once read: their own name is changed only then. */
  prefs?: Preferences | null;
  onPrefs?: (next: Preferences) => void;
}) {
  const readable = can("people:read");
  // Waiting is a tab where the address can hold it.
  const tabbed = onView !== undefined;
  const [waiting, setWaiting] = useState<WaitingList | "failed" | undefined>();
  // Read again after a role changes under People: whoever lost theirs waits.
  const [changes, setChanges] = useState(0);
  // biome-ignore lint/correctness/useExhaustiveDependencies: a changed role reads who waits again
  useEffect(() => {
    if (!readable || !tabbed) return;
    let live = true;
    api.peopleWaiting().then(
      (r: Awaited<ReturnType<typeof api.peopleWaiting>> & RolesOffered) =>
        live &&
        setWaiting({
          people: r.waiting ?? [],
          grants: r.grants ?? [],
          next: r.next ?? null,
          total: r.total ?? r.waiting?.length ?? 0,
          toGive: r.roles_to_give,
        }),
      () => live && setWaiting("failed"),
    );
    return () => {
      live = false;
    };
  }, [readable, tabbed, changes]);
  const v = words.views;
  const toGive = typeof waiting === "object" ? waiting.toGive : undefined;
  const invites = useInvites(readable && !!toGive?.length);
  return (
    <Page
      title={words.title}
      actions={
        toGive?.length ? (
          <button type="button" className={button} onClick={invites.start}>
            {words.invite.action}
          </button>
        ) : undefined
      }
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
                count: typeof waiting === "object" ? waiting.total : undefined,
              },
            ]}
            onChange={(next) => onView?.(next === "waiting" ? "waiting" : undefined)}
          />
        ) : undefined
      }
    >
      {invites.note}
      {toGive && invites.drawer(toGive)}
      {!readable ? (
        <Empty inline title={words.empty.people} />
      ) : view === "waiting" && tabbed ? (
        <div className="flex flex-col gap-6">
          <Waiting waiting={waiting} onPage={setWaiting} />
          {invites.list}
        </div>
      ) : (
        <People
          me={me}
          prefs={prefs}
          onPrefs={onPrefs}
          rolesFixed={can("people:write")}
          onRole={() => setChanges((n) => n + 1)}
        />
      )}
    </Page>
  );
}

/** The open invites, the form that makes one, and what was just done; nothing for anyone but an admin. */
function useInvites(on: boolean) {
  const w = words.invite;
  const [open, setOpen] = useState<{ invites: Invite[]; emails: boolean } | "failed">();
  const [drawer, setDrawer] = useState(false);
  const [sent, setSent] = useState<SentInvite | null>(null);
  const [said, setSaid] = useState<string | null>(null);
  useEffect(() => {
    if (!on) return;
    let live = true;
    openInvites().then(
      (r) => live && setOpen(r),
      () => live && setOpen("failed"),
    );
    return () => {
      live = false;
    };
  }, [on]);
  const without = (id: string) =>
    setOpen((was) =>
      typeof was === "object" ? { ...was, invites: was.invites.filter((i) => i.id !== id) } : was,
    );
  const done = (next: SentInvite) => {
    setOpen((was) => ({
      emails: typeof was === "object" && was.emails,
      invites: [
        next.invite,
        ...(typeof was === "object" ? was.invites.filter((i) => i.id !== next.invite.id) : []),
      ],
    }));
    setSent(next);
    // One that was emailed is done. Another is not until its link is copied.
    setDrawer(!next.emailed);
    setSaid(next.emailed ? w.sent(next.invite.address) : null);
  };
  const emails = typeof open === "object" && open.emails;
  return {
    start: () => {
      setSent(null);
      setSaid(null);
      setDrawer(true);
    },
    note: said && <UndoNote onDismiss={() => setSaid(null)}>{said}</UndoNote>,
    drawer: (toGive: string[]) => (
      <InviteDrawer
        open={drawer}
        toGive={toGive}
        emails={emails}
        sent={sent}
        onSent={done}
        onClose={() => setDrawer(false)}
      />
    ),
    list:
      open === "failed" ? (
        <Problem message={w.unread} />
      ) : (
        open && (
          <OpenInvites
            invites={open.invites}
            emails={emails}
            onSent={done}
            onCancelled={(i) => {
              without(i.id);
              setSaid(w.cancelled(i.address));
            }}
          />
        )
      ),
  };
}

/** The people waiting read so far, the cursor of the next page and how many wait in all. */
type WaitingList = {
  people: WaitingPerson[];
  grants: RoleGrant[];
  next: string | null;
  total: number;
  /** The roles the reader may give; none for anyone but an admin. */
  toGive?: string[];
};

/**
 * Who signed in holding no role, whoever came most recently first: their
 * name, the person ID a grant names, and when they last tried, a page at a
 * time, and for an admin the role to give them. Under them, the groups that
 * grant each role, for an admin to add them to.
 */
function Waiting({
  waiting,
  onPage,
}: {
  waiting: WaitingList | "failed" | undefined;
  onPage: (next: WaitingList) => void;
}) {
  const w = words.waiting;
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  // Who was just let in, so Undo puts their row back where it was.
  const [letIn, setLetIn] = useState<{ person: WaitingPerson; at: number } | null>(null);
  const roles = useRoleChange((change) => {
    if (typeof waiting !== "object") return;
    const at = waiting.people.findIndex((p) => p.subject === change.id);
    const person = waiting.people[at];
    if (change.role && person) {
      setLetIn({ person, at });
      onPage({
        ...waiting,
        people: waiting.people.filter((p) => p !== person),
        total: Math.max(0, waiting.total - 1),
      });
    } else if (!change.role && letIn?.person.subject === change.id) {
      onPage({
        ...waiting,
        people: waiting.people.toSpliced(letIn.at, 0, letIn.person),
        total: waiting.total + 1,
      });
    }
  });
  if (waiting === undefined) return <SkeletonRows count={3} />;
  if (waiting === "failed") return <Problem message={w.failed} />;
  if (waiting.people.length === 0 && !waiting.next)
    return (
      <div className="flex flex-col gap-4">
        {roles.note}
        <Empty inline title={w.empty} />
      </div>
    );
  const grants = waiting.grants.filter((g) => g.groups.length > 0);
  const more = () => {
    if (!waiting.next || busy) return;
    setBusy(true);
    api
      .peopleWaiting(waiting.next)
      .then((r) => {
        setProblem(null);
        onPage({
          ...waiting,
          people: [...waiting.people, ...(r.waiting ?? [])],
          next: r.next ?? null,
          total: r.total ?? waiting.total,
        });
      })
      .catch(() => setProblem(w.failed))
      .finally(() => setBusy(false));
  };
  return (
    <section className="flex flex-col gap-4" aria-label={words.views.waiting}>
      {roles.note}
      <ul className={rows}>
        {waiting.people.map((p) => (
          <li
            key={`${p.subject ?? p.name ?? ""}:${p.first_seen}`}
            className="flex items-center gap-3 py-2.5"
          >
            <PersonMark name={p.name || p.subject || "?"} size={32} />
            <span className="min-w-0 flex-1">
              <span className="block truncate text-aui-sm text-aui-fg">{p.name || p.subject}</span>
              <span className="block truncate text-aui-xs text-aui-muted">
                {[w.seen(ago(p.seen_at)), p.subject ? w.id(p.subject) : ""]
                  .filter(Boolean)
                  .join(" | ")}
              </span>
              <Problem
                message={roles.problem?.id === p.subject ? (roles.problem?.message ?? null) : null}
              />
            </span>
            {p.subject && waiting.toGive && mayGive(waiting.toGive, p.subject) && (
              <RolePicker
                name={p.name || p.subject}
                toGive={waiting.toGive}
                busy={roles.busy !== null}
                onPick={(role) =>
                  p.subject && roles.change({ id: p.subject, name: p.name || p.subject, role })
                }
              />
            )}
          </li>
        ))}
      </ul>
      <Problem message={problem} />
      {waiting.next && <LoadMore busy={busy} onMore={more} />}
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

function People({
  me,
  prefs,
  onPrefs,
  rolesFixed,
  onRole,
}: {
  me?: Me;
  prefs?: Preferences | null;
  onPrefs?: (next: Preferences) => void;
  /** Whether to say that the server's configuration sets each role, when it offers none to give. */
  rolesFixed: boolean;
  /** A role was given, changed or taken away. */
  onRole: () => void;
}) {
  const [q, setQ] = useState("");
  const [people, setPeople] = useState<Person[] | null>(null);
  const [next, setNext] = useState<string | null>(null);
  const [toGive, setToGive] = useState<string[] | undefined>();
  const roles = useRoleChange((change) => {
    setPeople(
      (was) =>
        was?.map((p) =>
          p.subject === change.id
            ? {
                ...p,
                given_role: change.role,
                roles: [
                  ...new Set([...(p.policy_roles ?? []), ...(change.role ? [change.role] : [])]),
                ],
              }
            : p,
        ) ?? null,
    );
    onRole();
  });
  const [problem, setProblem] = useState<string | null>(null);

  useEffect(() => {
    let live = true;
    const timer = window.setTimeout(() => {
      api
        .people({ q: q.trim() || undefined })
        .then((page: Awaited<ReturnType<typeof api.people>> & RolesOffered) => {
          if (!live) return;
          setPeople(page.people);
          setNext(page.next);
          setToGive(page.roles_to_give);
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

  const mine = (p: Person) =>
    !!me && (p.handle === me.handle || (!!p.subject && p.subject === me.principal.subject));
  // Saved as Profile saves it: every field, so only once the saved ones are read.
  const rename =
    me && prefs
      ? (name: string) =>
          api
            .savePreferences({ display_name: name, theme: prefs.theme, accent: prefs.accent })
            .then((saved) => {
              onPrefs?.(saved);
              // An empty name goes back to the one from sign-in.
              const shown = saved.display_name || me.principal.name || "";
              setPeople((was) =>
                (was ?? []).map((p) => (mine(p) ? { ...p, name: shown || undefined } : p)),
              );
            })
      : undefined;

  return (
    <section className="flex flex-col gap-4" aria-label={words.tabs.people}>
      <SearchField label={words.search} value={q} onChange={setQ} />
      <Problem message={problem} />
      {people === null ? (
        <SkeletonRows count={5} />
      ) : people.length === 0 ? (
        <Empty inline title={q.trim() ? words.noMatch : words.empty.people} />
      ) : (
        <>
          {roles.note}
          <ul className={rows}>
            {people.map((p) => (
              <PersonRow
                key={p.handle}
                person={p}
                mine={mine(p)}
                saved={mine(p) ? prefs?.display_name : undefined}
                signInName={me?.principal.name}
                onRename={mine(p) ? rename : undefined}
                toGive={toGive}
                roleBusy={roles.busy !== null}
                roleProblem={roles.problem?.id === p.subject ? roles.problem?.message : undefined}
                onRole={(change) => roles.change(change, mine(p))}
              />
            ))}
          </ul>
          {rolesFixed && !toGive && <p className="text-aui-xs text-aui-muted">{words.rolesSet}</p>}
        </>
      )}
      {next && (
        <button type="button" className={`${button} self-start`} onClick={more}>
          {words.more}
        </button>
      )}
    </section>
  );
}

/** How many of a person's projects their row names before it counts the rest. */
const SHOWN_PROJECTS = 3;

/**
 * One person: their picture or initial, their name, You on the reader's own
 * row, their handle and their own projects, and their role at the right.
 * The reader alone changes their own name, here, and an admin the role.
 */
function PersonRow({
  person: p,
  mine,
  saved,
  signInName,
  onRename,
  toGive,
  roleBusy,
  roleProblem,
  onRole,
}: {
  person: Person;
  mine: boolean;
  /** The reader's own display name, as saved. */
  saved?: string;
  signInName?: string;
  /** Present on the reader's own row once their preferences are read. */
  onRename?: (name: string) => Promise<void>;
  /** The roles the reader may give; none for anyone but an admin. */
  toGive?: string[];
  roleBusy: boolean;
  /** Why this person's role could not be changed. */
  roleProblem?: string;
  onRole: (change: RoleChange) => void;
}) {
  const [draft, setDraft] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const projects = p.projects ?? [];
  const hidden = Math.max(0, projects.length - SHOWN_PROJECTS) + (p.projects_more ?? 0);
  const shown = p.name || words.handle(p.handle);
  // The role an admin picked for themselves, until they confirm it.
  const [own, setOwn] = useState<{ role?: string } | null>(null);
  const fixed = p.policy_roles ?? [];
  const given = p.given_role;
  // An admin by the server's configuration gains nothing from another role.
  const offered = mayGive(toGive, p.subject, given) && (!!given || !fixed.includes("admin"));
  const setRole = (role?: string) =>
    p.subject && onRole({ id: p.subject, name: shown, was: given, role });
  const stop = () => {
    setDraft(null);
    setProblem(null);
  };
  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (draft === null || !onRename || busy) return;
    setBusy(true);
    setProblem(null);
    onRename(draft.trim())
      .then(stop)
      .catch((e) => setProblem(e instanceof ApiError ? e.message : words.nameFailed))
      .finally(() => setBusy(false));
  };
  return (
    <li className="flex items-center gap-3 py-2.5" data-person={p.handle}>
      <PersonMark name={p.name || p.handle} picture={p.picture} size={32} />
      <div className="flex min-w-0 flex-1 flex-col gap-1">
        {draft !== null ? (
          <form className="flex w-full max-w-md flex-wrap items-center gap-2" onSubmit={submit}>
            <input
              aria-label={words.yourName}
              // At least wide enough to read a name: on a phone the buttons go under it.
              className={`${field} min-w-48 flex-1`}
              value={draft}
              maxLength={80}
              placeholder={signInName}
              autoComplete="name"
              // biome-ignore lint/a11y/noAutofocus: the field opens because the person asked to change their name
              autoFocus
              onChange={(e) => setDraft(e.target.value)}
              onKeyDown={(e) => e.key === "Escape" && stop()}
            />
            <button
              type="submit"
              className={primary}
              disabled={busy || draft.trim() === (saved ?? "")}
            >
              {words.saveName}
            </button>
            <button type="button" className={button} onClick={stop}>
              {words.cancelName}
            </button>
          </form>
        ) : (
          <span className="flex min-w-0 items-center gap-2">
            <span className="truncate text-aui-sm text-aui-fg">{shown}</span>
            {mine && <Tag>{words.you}</Tag>}
            {onRename && (
              <button
                type="button"
                aria-label={words.editName}
                title={words.editName}
                className="-my-1.5 inline-flex size-7 pointer-coarse:size-11 shrink-0 items-center justify-center rounded-aui text-aui-muted hover:bg-aui-hover hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent"
                onClick={() => setDraft(saved || p.name || "")}
              >
                <PencilIcon aria-hidden className="size-3.5" />
              </button>
            )}
          </span>
        )}
        <Problem message={problem} />
        <span className="flex min-h-5 min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-aui-xs text-aui-muted">
          <span className="truncate">{words.handle(p.handle)}</span>
          {projects.slice(0, SHOWN_PROJECTS).map((proj) => (
            <Reference
              key={proj.name}
              mark={<ProjectIcon size={12} aria-hidden />}
              label={proj.title || proj.name}
              href={href({ page: "project", name: proj.name })}
            />
          ))}
          {hidden > 0 && <span className="tabular-nums">{words.moreProjects(hidden)}</span>}
        </span>
        <Problem message={roleProblem ?? null} />
        {own && (
          <Confirm
            question={words.give.own}
            action={words.give.ownAction}
            onConfirm={() => {
              setOwn(null);
              setRole(own.role);
            }}
            onKeep={() => setOwn(null)}
          />
        )}
      </div>
      <div className="flex shrink-0 flex-col items-end gap-1 text-aui-xs text-aui-muted">
        {offered && toGive ? (
          <>
            {fixed.length > 0 && (
              <span className="text-right">
                {words.role(fixed)}
                <span className="sr-only">, </span>
                <span className="block">{words.give.fixed}</span>
              </span>
            )}
            <RolePicker
              name={shown}
              given={given}
              toGive={toGive}
              busy={roleBusy}
              onPick={(role) => (mine ? setOwn({ role }) : setRole(role))}
            />
          </>
        ) : (
          <>
            <span>{words.role(p.roles)}</span>
            {toGive && fixed.length > 0 && <span>{words.give.fixed}</span>}
          </>
        )}
      </div>
    </li>
  );
}
