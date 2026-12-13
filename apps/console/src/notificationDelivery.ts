import { useCallback, useEffect, useRef, useState } from "react";
import type { NativeNotification } from "../../../packages/client/src/generated/types.ts";
import { api } from "./api.ts";

/*
 * The hook lives apart from the Notifications page so the console, which
 * holds one projection for the navigation, does not load the page with it.
 */

/**
 * How long deliveries go unread while nothing says they changed. Some change
 * with time alone, as a snooze ends or retention passes, and the stream can
 * miss an event. The read is slow on the server, so it is not made more often.
 */
export const NOTIFICATIONS_FALLBACK_MS = 60_000;

/**
 * What the console's one event stream says about deliveries, as counts that
 * go up. The hook opens no stream of its own (App.tsx holds the workspace's).
 */
export interface NotificationSignals {
  /** The inbox changed. A read in flight may predate the change, so one more read follows it. */
  inbox: number;
  /** The stream connected again after it missed what was sent. A read in flight is enough. */
  resumed: number;
}

/**
 * One reader's delivery projection, shared by navigation and its page. It is
 * read when the reader arrives, when `signals` says it may have changed, when
 * the tab is shown again, and every NOTIFICATIONS_FALLBACK_MS after the last
 * read while the tab is on view. A hidden tab makes no timed reads.
 */
export function useNotifications(
  enabled: boolean,
  subject?: string,
  signals?: NotificationSignals,
) {
  const [owner, setOwner] = useState(subject);
  const [rows, setRows] = useState<NativeNotification[]>([]);
  const [loading, setLoading] = useState(enabled);
  const [failed, setFailed] = useState(false);
  const [dismissFailed, setDismissFailed] = useState(false);
  const [busy, setBusy] = useState<string>();
  const [tick, setTick] = useState(0);
  const epoch = useRef(0);
  const serial = useRef(0);
  // Asks the current reader for a read: `change` when a read in flight may predate it.
  const ask = useRef<(change: boolean) => void>(() => {});
  // biome-ignore lint/correctness/useExhaustiveDependencies: tick asks for a fresh read
  useEffect(() => {
    const reader = ++epoch.current;
    let active = false;
    let again = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    ask.current = () => {};
    setRows([]);
    setOwner(subject);
    setLoading(enabled);
    setFailed(false);
    setDismissFailed(false);
    setBusy(undefined);
    if (!enabled) return;
    const refresh = async () => {
      active = true;
      again = false;
      clearTimeout(timer);
      timer = undefined;
      const request = ++serial.current;
      try {
        const delivered = await api.notifications();
        if (epoch.current === reader && request === serial.current) {
          setRows(delivered);
          setFailed(false);
          setDismissFailed(false);
        }
      } catch {
        if (epoch.current === reader && request === serial.current) {
          setRows([]);
          setFailed(true);
        }
      } finally {
        active = false;
        if (epoch.current === reader) {
          setLoading(false);
          if (again) void refresh();
          else if (document.visibilityState !== "hidden")
            timer = setTimeout(() => read(false), NOTIFICATIONS_FALLBACK_MS);
        }
      }
    };
    const read = (change: boolean) => {
      if (epoch.current !== reader) return;
      if (active) again ||= change;
      else void refresh();
    };
    // Hidden, the timer stops; shown again, the tab reads at once and the timer starts over.
    const shown = () => {
      if (document.visibilityState !== "hidden") return read(false);
      clearTimeout(timer);
      timer = undefined;
    };
    ask.current = read;
    document.addEventListener("visibilitychange", shown);
    void refresh();
    return () => {
      epoch.current++;
      clearTimeout(timer);
      document.removeEventListener("visibilitychange", shown);
    };
  }, [enabled, subject, tick]);
  // The stream's word, told apart from the first render, which the read above covers.
  const inbox = signals?.inbox;
  const resumed = signals?.resumed;
  const heard = useRef({ inbox, resumed });
  useEffect(() => {
    const last = heard.current;
    heard.current = { inbox, resumed };
    if (inbox !== last.inbox) ask.current(true);
    else if (resumed !== last.resumed) ask.current(false);
  }, [inbox, resumed]);
  const dismiss = useCallback(
    async (id: string) => {
      if (!enabled || busy) return;
      const reader = epoch.current;
      serial.current++;
      setBusy(id);
      try {
        await api.acknowledgeNotification(id);
        if (epoch.current === reader) {
          serial.current++;
          setRows((current) => current.filter((row) => row.id !== id));
          setFailed(false);
          setDismissFailed(false);
        }
      } catch {
        if (epoch.current === reader) {
          setFailed(true);
          setDismissFailed(true);
        }
      } finally {
        if (epoch.current === reader) setBusy(undefined);
      }
    },
    [enabled, busy],
  );
  return {
    rows: enabled && owner === subject ? rows : [],
    loading: enabled && (loading || owner !== subject),
    failed: enabled && owner === subject && failed,
    dismissFailed: enabled && owner === subject && dismissFailed,
    busy,
    dismiss,
    retry: () => setTick((value) => value + 1),
  };
}
