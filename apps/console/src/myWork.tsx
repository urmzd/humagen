import {
  createContext,
  type ReactNode,
  useCallback,
  useContext,
  useEffect,
  useRef,
  useState,
} from "react";
import type {
  Computer,
  SessionComputers,
  SideThread,
  SideThreads,
} from "../../../packages/client/src/generated/types.ts";
import { ApiError, call, type ThreadPage } from "./api.ts";
import { computerPath } from "./computer.ts";

/*
 * What a person has of their own in a session they share: a computer, on
 * from when they open it, and side threads, each a branch at one message.
 * Nobody else in the session is shown either.
 */

export interface MyComputer {
  /**
   * `off` is before the session has been open long enough to turn it on.
   * `unavailable` is a workspace, or a reader, that has none.
   */
  status: "off" | "starting" | "queued" | "ready" | "failed" | "unavailable";
  computer?: Computer;
  problem?: string;
  /** It took the place of one that ended while the page was open. */
  fresh?: boolean;
}

export interface MyComputerControls extends MyComputer {
  /** Answers the computer that is on, or turns one on. It may be called however often. */
  turnOn: () => void;
  /** A connection found it gone. */
  gone: () => void;
  /** Deletes it, and turns on a new one. */
  startOver: () => Promise<void>;
  seenFresh: () => void;
}

/** How a turn of the session is named where a side thread goes on from it. */
export interface TurnSource {
  by: "message" | "answer";
  /** The person's or the agent's name, or nothing for the reader's own message. */
  name?: string;
  text: string;
  session: string;
}

export interface MyWork {
  /** The session is a side thread itself. */
  side: boolean;
  /** The agent the session is with. */
  agent: string;
  computer: MyComputerControls;
  threads: readonly SideThread[];
  reloadThreads: () => void;
  /** Goes on from a turn in a side thread: the one there is, or a new one. Absent where none may be opened. */
  open?: (turn: string) => void;
  /** A turn of this session, where the page has read it. */
  source: (turn: string) => TurnSource | undefined;
  /** Draws a side thread's conversation, without a page around it. */
  room?: (page: ThreadPage, onShare: (run: string) => void) => ReactNode;
}

const none: MyWork = {
  side: false,
  agent: "",
  computer: {
    status: "off",
    turnOn: () => {},
    gone: () => {},
    startOver: async () => {},
    seenFresh: () => {},
  },
  threads: [],
  reloadThreads: () => {},
  source: () => undefined,
};

export const MyWorkContext = createContext<MyWork>(none);
export const useMyWork = () => useContext(MyWorkContext);

/** A session looked at this long is one the reader joined, not one they passed on the way. */
export const JOIN_AFTER_MS = 1500;
/** How often a computer on its way is looked at. */
export const PENDING_READ_MS = 3000;
// One that is gone again this soon after it was ready is not replaced by
// itself, so one that cannot run is not started over and over.
const KEPT_MS = 30_000;

const message = (error: unknown) => (error instanceof ApiError ? error.message : undefined);

/** Turns on the reader's own computer in a session they joined, and follows it. */
export function useMyComputer(session: string, on: boolean): MyComputerControls {
  const [mine, setMine] = useState<MyComputer>({ status: "off" });
  const asked = useRef(0);
  const asking = useRef(false);
  const last = useRef<{ id: string; at: number }>(undefined);

  const show = useCallback((computer: Computer) => {
    if (computer.status === "failed") return setMine({ status: "failed" });
    if (computer.status !== "ready")
      return setMine((m) => ({ status: computer.status as "queued", computer, fresh: m.fresh }));
    const fresh = !!last.current && last.current.id !== computer.id;
    if (last.current?.id !== computer.id) last.current = { id: computer.id, at: Date.now() };
    setMine((m) => ({ status: "ready", computer, fresh: fresh || m.fresh }));
  }, []);

  const turnOn = useCallback(() => {
    if (!on || asking.current) return;
    asking.current = true;
    const n = ++asked.current;
    // One that is on stays on screen while the server says whether it still is.
    setMine((m) =>
      m.computer || m.status === "unavailable" ? m : { status: "starting", fresh: m.fresh },
    );
    call<Computer>("POST", `${computerPath(session)}/join`)
      .then(
        (computer) => {
          if (n === asked.current) show(computer);
        },
        (error) => {
          if (n !== asked.current) return;
          const status = error instanceof ApiError ? error.status : 0;
          setMine((m) =>
            // The network is away: one that was on is taken to be on still.
            m.status === "ready" && !status
              ? m
              : {
                  status: status === 403 || status === 409 ? "unavailable" : "failed",
                  problem: message(error),
                },
          );
        },
      )
      .finally(() => {
        if (n === asked.current) asking.current = false;
      });
  }, [session, on, show]);

  // Joining is staying: a session passed on the way to another starts nothing.
  useEffect(() => {
    if (!on) return;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const wait = () => {
      clearTimeout(timer);
      if (!document.hidden) timer = setTimeout(turnOn, JOIN_AFTER_MS);
    };
    wait();
    document.addEventListener("visibilitychange", wait);
    return () => {
      clearTimeout(timer);
      document.removeEventListener("visibilitychange", wait);
      asked.current++;
      asking.current = false;
    };
  }, [on, turnOn]);

  // One on its way is read, not asked for again: asking would start another
  // in place of one that failed.
  const coming =
    mine.status === "queued" || mine.status === "starting" ? mine.computer?.id : undefined;
  useEffect(() => {
    if (!coming) return;
    let live = true;
    let timer: ReturnType<typeof setTimeout>;
    const look = () => {
      timer = setTimeout(async () => {
        try {
          const { computers } = await call<SessionComputers>("GET", computerPath(session));
          if (!live) return;
          const found = computers.find((c) => c.id === coming);
          if (found) show(found);
          else setMine({ status: "failed" });
        } catch {
          // Looked at again below: it keeps its place meanwhile.
        }
        if (live) look();
      }, PENDING_READ_MS);
    };
    look();
    return () => {
      live = false;
      clearTimeout(timer);
    };
  }, [coming, session, show]);

  const gone = useCallback(() => {
    const kept = last.current && Date.now() - last.current.at >= KEPT_MS;
    setMine(kept ? { status: "starting" } : { status: "failed" });
    if (kept) turnOn();
  }, [turnOn]);

  // It ends at its time whoever is connected.
  const ends = mine.status === "ready" ? mine.computer?.expiresAt : undefined;
  useEffect(() => {
    if (!ends) return;
    const timer = setTimeout(gone, Math.max(1000, Date.parse(ends) - Date.now() + 100));
    return () => clearTimeout(timer);
  }, [ends, gone]);

  const current = mine.computer?.id;
  const startOver = useCallback(async () => {
    if (current) {
      try {
        await call<void>("DELETE", `${computerPath(session)}/${encodeURIComponent(current)}`);
      } catch (error) {
        // One that is gone already is what was asked for.
        if (!(error instanceof ApiError && error.status === 404)) throw error;
      }
    }
    last.current = undefined;
    setMine({ status: "starting" });
    turnOn();
  }, [current, session, turnOn]);
  const seenFresh = useCallback(() => setMine((m) => ({ ...m, fresh: false })), []);

  return { ...mine, turnOn, gone, startOver, seenFresh };
}

/** The reader's own side threads of a session, last used first. */
export function useSideThreads(session: string, on: boolean) {
  const [threads, setThreads] = useState<readonly SideThread[]>([]);
  const [version, setVersion] = useState(0);
  // biome-ignore lint/correctness/useExhaustiveDependencies: version asks again after one is opened.
  useEffect(() => {
    if (!on) return setThreads([]);
    let live = true;
    call<SideThreads>("GET", `/api/v1/sessions/${encodeURIComponent(session)}/side`).then(
      (r) => live && setThreads(r.side_threads),
      // Without the list a side thread is still opened from its message.
      () => {},
    );
    return () => {
      live = false;
    };
  }, [session, on, version]);
  const reload = useCallback(() => setVersion((n) => n + 1), []);
  return { threads, reload };
}
