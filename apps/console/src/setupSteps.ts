import { useCallback, useEffect, useState } from "react";
import {
  type AgentReadiness,
  api,
  type Client,
  type Me,
  type ModelProviderSetup,
  type Policy,
  type Preferences,
  type ThreadSummary,
} from "./api.ts";
import { builtinIn, partOf, readBuiltins, type StorePackage } from "./builtin.ts";
import { type ConnectionPreset, connectionApi } from "./connectionApi.ts";
import { knowReadiness } from "./readiness.ts";
import { SETUP_STEPS, type SetupStep } from "./route.ts";
import { sessionCenter } from "./sessionCenter.ts";

/** The steps that get a first answer. The rest shape the workspace, and can wait. */
export const FIRST_ANSWER: readonly SetupStep[] = ["name", "provider", "agents", "session"];

/** The priorities and events a person's notifications are set by. */
export const NOTIFICATION_KINDS = ["urgent", "normal", "low", "approval", "clarification"] as const;

/** A step the person may take, and whether the workspace, as it is, has it done. */
export interface SetupState {
  key: SetupStep;
  done: boolean;
}

/**
 * A read for one step: undefined while it is read, null when it cannot be or
 * may not be, which leaves the step out. The last part says it could not be:
 * the step may still be this person's.
 */
function useRead<T>(
  read: () => Promise<T>,
  allowed: boolean,
  again = 0,
): [T | null | undefined, (v: T) => void, boolean] {
  const [value, setValue] = useState<T | null | undefined>(allowed ? undefined : null);
  // biome-ignore lint/correctness/useExhaustiveDependencies: read as the view opens, and when something changed what it reads
  useEffect(() => {
    if (!allowed) return;
    let live = true;
    read().then(
      (v) => live && setValue(v),
      // A read that fails after one that worked keeps what was read.
      () => live && setValue((was) => (was === undefined ? null : was)),
    );
    return () => {
      live = false;
    };
  }, [again]);
  return [value, setValue, allowed && value === null];
}

const CHANGED = "humagen:setup";

/** A session the person asked in, not one they can only read. */
const askedIn = (name: string) => (t: ThreadSummary) =>
  t.origin === "api" && !t.joined && t.people.includes(name);

/**
 * Whether the person ever asked in a session. The newest page of everyone's
 * most often says; a busy workspace's may hold none of theirs, so then their
 * own sessions are read, page by page.
 */
async function hasAsked(name: string): Promise<boolean> {
  const theirs = askedIn(name);
  if ((await api.threads()).some(theirs)) return true;
  let after = "";
  do {
    const page = await sessionCenter.sessions({
      roots: "true",
      mine: "true",
      limit: "200",
      ...(after ? { after } : {}),
    });
    if (page.sessions.some((s) => theirs(s.conversation as ThreadSummary))) return true;
    after = page.next ?? "";
  } while (after);
  return false;
}

/**
 * The steps of Get Started, worked out from the workspace as it is with no
 * record of their own, and what each was worked out from. The guide and the
 * sidebar's tip both read it, so the two never disagree; one that changes a
 * step tells the other (`changed`).
 */
export function useSetup(me: Me) {
  const can = (p: string) => me.permissions.includes(p);
  const [again, setAgain] = useState(0);
  useEffect(() => {
    const read = () => setAgain((n) => n + 1);
    window.addEventListener(CHANGED, read);
    return () => window.removeEventListener(CHANGED, read);
  }, []);
  /** Something a step is worked out from changed: read them all again, here and in the other view. */
  const changed = useCallback(() => {
    window.dispatchEvent(new Event(CHANGED));
  }, []);

  // A server that does not say whether agents can answer is not a failed read.
  const [self, , noReady] = useRead<{ ready?: AgentReadiness }>(
    () =>
      api.me().then((fresh) => {
        knowReadiness(fresh);
        return { ready: fresh.ready };
      }),
    true,
    again,
  );
  const ready = self && (self.ready ?? null);
  const [providers, , noProviders] = useRead<ModelProviderSetup>(
    api.modelProviderSetup,
    can("clients:write"),
    again,
  );
  const [asked, , noSessions] = useRead(
    () => hasAsked(me.handle || me.principal.subject),
    can("runs:write") && can("runs:read"),
    again,
  );
  const [packages, , noPackages] = useRead<StorePackage[]>(
    readBuiltins,
    can("agents:write"),
    again,
  );
  const [policies, , noPolicies] = useRead<Policy[]>(
    api.policies,
    can("billing:read") && can("billing:write"),
    again,
  );
  const [prefs, setPrefs, noPrefs] = useRead<Preferences>(
    api.preferences,
    me.principal.kind === "user",
    again,
  );
  // Asked once, as the preferences are first read: a name saved here leaves
  // the step listed, done, until the view opens again.
  const [asksName, setAsksName] = useState<boolean>();
  useEffect(() => {
    if (prefs !== undefined)
      setAsksName((was) => was ?? (!!me.ask_name && !!prefs && !prefs.display_name));
  }, [prefs, me.ask_name]);
  const [clients, , noClients] = useRead<Client[]>(
    () => api.clients().then((r) => r.clients),
    can("clients:read") && can("clients:write"),
    again,
  );
  const [presets, , noPresets] = useRead<ConnectionPreset[]>(
    connectionApi.presets,
    can("clients:write"),
  );
  const [waiting, , noPeople] = useRead(
    () => api.peopleWaiting().then((r) => r.total ?? r.waiting?.length ?? 0),
    can("people:read"),
    again,
  );

  const builtin = builtinIn(packages);
  const coordinator = builtin && partOf(builtin, "coordinator")[0];
  const tenant = policies?.find((p) => p.scope.kind === "tenant");
  const provider = providers?.providers.find((p) => p.declared)?.name;
  const notifications = prefs
    ? NOTIFICATION_KINDS.filter((kind) => (prefs.personal?.notifications[kind] ?? "off") !== "off")
    : [];
  // Undefined while it is read, null where the step is not this person's.
  const found: Record<SetupStep, boolean | null | undefined> = {
    name: asksName === undefined ? undefined : asksName && prefs ? prefs.display_name !== "" : null,
    provider:
      providers === undefined || ready === undefined
        ? undefined
        : providers &&
          (ready
            ? ready.ok || ready.cause === "sandbox_down" || ready.cause === "no_agents"
            : provider !== undefined),
    // One agent is all it takes: the built-in coordinator, or one of the
    // workspace's own, which `ready` tells of once a provider answers.
    agents:
      packages === undefined || ready === undefined
        ? undefined
        : packages &&
          (!!coordinator?.installed ||
            (ready
              ? ready.ok || ready.cause === "sandbox_down" || ready.cause === "key_unreadable"
              : !!builtin?.installed)),
    session: asked,
    spend: policies && (tenant?.spend_limit ?? 0) > 0,
    notifications: prefs && notifications.length > 0,
    integrations:
      clients === undefined || presets === undefined ? undefined : clients && clients.length > 0,
    // Listed only while someone waits, so it is never one that is done.
    people: waiting === undefined ? undefined : waiting ? false : null,
  };
  const reading = SETUP_STEPS.some((key) => found[key] === undefined);
  const steps: SetupState[] = SETUP_STEPS.flatMap((key) => {
    const done = found[key];
    return typeof done === "boolean" ? [{ key, done }] : [];
  });
  return {
    reading,
    /** A read failed, so a step may be missing from the list: it cannot be called finished. */
    unsure:
      noReady ||
      noProviders ||
      noSessions ||
      noPackages ||
      noPolicies ||
      noPrefs ||
      noClients ||
      noPresets ||
      noPeople,
    steps,
    changed,
    setPrefs,
    facts: {
      ready,
      providers,
      provider,
      builtin,
      tenant,
      prefs,
      notifications,
      clients,
      presets,
      waiting,
    },
  };
}
