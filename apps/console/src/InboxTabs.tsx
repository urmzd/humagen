import { defaultCopy } from "@humagen/components";
import { useEffect, useState } from "react";
import { unreadBadge } from "./inbox.ts";
import { transport } from "./mail.ts";
import type { Route } from "./route.ts";
import { Tabs } from "./ui.tsx";

export type InboxTab = "open" | "approvals" | "updates" | "watching";

/**
 * Notifications' tabs, over the pages that ask for a person: alerts, held calls,
 * the mailbox of results and the rules that watch. A reader without alerts
 * has Approvals alone, whose page then keeps its own title.
 */
export function InboxTabs({
  tab,
  route,
  go,
  reads,
  waiting,
  unread: told,
  signal,
}: {
  tab: InboxTab;
  /** The Alerts address open now, whose filters its own tabs keep. */
  route?: Extract<Route, { page: "alerts" }>;
  go: (route: Route) => void;
  /** Whether the reader may see held calls and the mailbox. */
  reads: boolean;
  /** Held calls the reader may answer. */
  waiting?: number;
  /** The mailbox's own unread count, while it is open. */
  unread?: number;
  /** Changes whenever the mailbox may have. */
  signal?: unknown;
}) {
  const named = defaultCopy.attention.tabs;
  const [read, setRead] = useState<number>();
  // The Updates tab's count is the mailbox's own, never the sidebar's.
  // biome-ignore lint/correctness/useExhaustiveDependencies: signal is the reason to read again
  useEffect(() => {
    if (!reads || tab === "updates") return;
    let live = true;
    transport.list({ limit: 1, view: "inbox" }).then(
      (page) => live && setRead(unreadBadge(page)),
      () => {},
    );
    return () => {
      live = false;
    };
  }, [reads, tab, signal]);
  return (
    <Tabs<InboxTab>
      label={named.label}
      value={tab}
      tabs={[
        { id: "open", label: named.open },
        ...(reads
          ? [
              { id: "approvals" as const, label: named.approvals, count: waiting },
              { id: "updates" as const, label: named.updates, count: told ?? read },
            ]
          : []),
        { id: "watching", label: named.watching },
      ]}
      onChange={(next) => {
        if (next === "approvals") return go({ page: "approvals" });
        if (next === "updates") return go({ page: "alerts", tab: next });
        go({
          ...(route ?? { page: "alerts" }),
          tab: next === "watching" ? next : undefined,
          message: undefined,
          kind: undefined,
          view: undefined,
        });
      }}
    />
  );
}
