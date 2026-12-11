import { lazy, Suspense, useCallback, useEffect, useRef, useState } from "react";
import { needsYou } from "./conversationList.ts";
import {
  type AgentSessionSummary,
  type Alert,
  attentionAlerts,
  orderAlerts,
  sessionCenter,
} from "./sessionCenter.ts";

const HomeDecisions = lazy(() => import("./HomeDecisions.tsx"));
const failure = (error: unknown) =>
  error instanceof Error ? error.message : "This could not be loaded. Try again.";
/**
 * The alerts that wait on the reader, and how many. The count is asked for on
 * its own first, a small bounded read, so Home's line and the badge show it
 * without waiting for the alerts; once they are read the count is theirs.
 */
export function useSessionAttention(canRead: boolean, tick: unknown) {
  const [alerts, setAlerts] = useState<Alert[]>([]);
  const [count, setCount] = useState(0);
  const request = useRef(0);
  // Whether the alerts have been read: until then the count comes by itself.
  const listed = useRef(false);
  const [problem, setProblem] = useState<string>();
  const refresh = useCallback(() => {
    const generation = ++request.current;
    if (!canRead) {
      setAlerts([]);
      setCount(0);
      return;
    }
    if (!listed.current)
      sessionCenter.waiting().then(
        (n) => {
          if (generation === request.current && !listed.current) setCount(n);
        },
        () => {},
      );
    sessionCenter.alerts({ mine: "true", state: "open" }).then(
      (rows) => {
        if (generation !== request.current) return;
        const mine = orderAlerts(rows.filter((a) => !!a.session));
        listed.current = true;
        setAlerts(mine);
        setCount(attentionAlerts(mine).length);
        setProblem(undefined);
      },
      (e) => {
        if (generation === request.current) setProblem(failure(e));
      },
    );
  }, [canRead]);
  useEffect(() => {
    refresh();
    const timer = window.setInterval(refresh, 30_000);
    return () => {
      request.current++;
      window.clearInterval(timer);
    };
  }, [refresh, tick]);
  return { alerts, problem, refresh, count };
}
/** Use the same reader-specific waiting rows and session links as Sessions. */
export function HomeStarted({
  tick,
  onHasSessions,
}: {
  tick: unknown;
  onHasSessions: (has: boolean) => void;
}) {
  const [waiting, setWaiting] = useState<AgentSessionSummary[]>([]);
  // biome-ignore lint/correctness/useExhaustiveDependencies: tick asks for a fresh read
  useEffect(() => {
    let live = true;
    sessionCenter.sessions({ roots: "true", mine: "true", status: "waiting", limit: "30" }).then(
      (page) => {
        if (live) setWaiting(page.sessions.filter((s) => needsYou(s.conversation)).slice(0, 3));
      },
      () => {
        if (live) setWaiting([]);
      },
    );
    sessionCenter.sessions({ roots: "true", mine: "true", limit: "1" }).then(
      (r) => {
        if (live) onHasSessions(r.sessions.length > 0);
      },
      () => {},
    );
    return () => {
      live = false;
    };
  }, [tick, onHasSessions]);
  return waiting.length ? (
    <Suspense fallback={null}>
      <HomeDecisions waiting={waiting} />
    </Suspense>
  ) : null;
}
