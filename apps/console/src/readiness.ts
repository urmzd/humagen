import { useEffect, useSyncExternalStore } from "react";
import { type AgentReadiness, api, type Me } from "./api.ts";
import type { Route } from "./route.ts";

/**
 * Whether the workspace's agents can answer, as `ready` on GET /api/v1/me says
 * it (RFC 0019). It is read with the session, again when Home opens while
 * they cannot, and every 30 seconds after that until they can. `fix` is the
 * page that fixes why not, for someone who may fix it there: Get Started
 * for a model provider or a first agent, Health for the sandbox.
 */
export interface Readiness extends AgentReadiness {
  fix?: Route;
}

let known: Readiness | undefined;
let readAt = 0;
const watchers = new Set<() => void>();

/** Keep what GET /api/v1/me said. */
export function knowReadiness(me: Pick<Me, "ready" | "permissions">): void {
  const r = me.ready;
  readAt = Date.now();
  known = r && {
    ...r,
    fix:
      r.ok || !me.permissions?.includes(r.cause === "no_agents" ? "agents:write" : "clients:write")
        ? undefined
        : r.cause === "sandbox_down"
          ? { page: "monitor", tab: "health" }
          : { page: "get-started", step: r.cause === "no_agents" ? "agents" : "provider" },
  };
  for (const tell of watchers) tell();
}

/** Read it again, unless it was read in the last few seconds. */
export function rereadReadiness(now = false): Promise<void> {
  if (!now && Date.now() - readAt < 5_000) return Promise.resolve();
  return api.me().then(knowReadiness, () => {});
}

const now = () => known;

function watch(tell: () => void): () => void {
  watchers.add(tell);
  return () => {
    watchers.delete(tell);
  };
}

/** What is known, kept current while agents cannot answer. Undefined from a server that does not say. */
export function useReadiness(): Readiness | undefined {
  const ready = useSyncExternalStore(watch, now, now);
  const waiting = ready?.ok === false;
  useEffect(() => {
    if (!waiting) return;
    const again = () => {
      if (document.visibilityState !== "hidden") void rereadReadiness();
    };
    again();
    const timer = window.setInterval(again, 30_000);
    return () => window.clearInterval(timer);
  }, [waiting]);
  return ready;
}

/** Get Started's tip among those a person dismissed, kept with their marks. */
export const SETUP_TIP = "get-started";

/**
 * Whether the sidebar shows Get Started's tip, and whether what is left is
 * that nothing can answer, which shows it even to someone who hid it.
 * Undefined for neither, so the tip's own code is not read.
 */
export function useSetupTip(
  hidden: readonly string[] | undefined,
): { blocked: boolean } | undefined {
  const blocked = useReadiness()?.fix?.page === "get-started";
  if (blocked) return { blocked };
  return hidden && !hidden.includes(SETUP_TIP) ? { blocked } : undefined;
}
