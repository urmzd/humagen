import { defaultCopy } from "@humagen/components";
import { isResolvable, messagePreview, messageState, openParts } from "@humagen/core";
import { CheckIcon, CircleIcon, XIcon } from "@humagen/renderweb";
import { Button } from "@humagen/renderweb/ui/button";
import { type MouseEvent, useEffect, useRef, useState } from "react";
import { alertTitle } from "./alertWords.ts";
import { primarySource, unreadBadge, useInbox } from "./inbox.ts";
import {
  type PlatformMessage,
  transport as platform,
  type Source,
  type Transport,
} from "./mail.ts";
import { href, type Route } from "./route.ts";
import { ago, Empty, MoreMenu, Problem, Segmented, SkeletonRows } from "./ui.tsx";

const words = defaultCopy.notifications.panel;

/** What a notification asks for or came to, in a word; the dot beside it says the same in color. */
function standing(message: PlatformMessage): { word?: string; dot: string } {
  const quiet = "bg-aui-border";
  if (messageState(message) !== "open")
    return {
      word: message.parts.some((p) => p.type === "choice" || p.type === "reply")
        ? words.answered
        : words.done,
      dot: quiet,
    };
  const asks = openParts(message)[0];
  if (asks?.type === "failure") return { word: words.failed, dot: "bg-aui-bad" };
  if (asks && isResolvable(asks))
    return {
      word:
        asks.type === "approval"
          ? words.approve
          : asks.type === "choice" || asks.type === "reply"
            ? words.answer
            : words.review,
      dot: "bg-aui-warn",
    };
  return { dot: quiet };
}

/** Where a notification leads: its session where it has one, else itself on the Notifications page. */
function target(message: PlatformMessage): Route {
  const source = primarySource(message);
  return source?.kind === "thread"
    ? { page: "conversation", id: source.id }
    : { page: "notifications", message: message.id };
}

/**
 * Notifications beside the sessions (DES-189): what waits on the reader and
 * what came back, newest first, one press from the session each is about. It
 * is the Notifications page's own feed and marks, for a look between two
 * things; the page is for working through it.
 */
export function NotificationsPanel({
  signal,
  docked,
  onOpen,
  onGo,
  onClose,
  via = platform,
}: {
  /** Changes whenever the inbox may have. */
  signal: unknown;
  /** It has a column of its own, so it stays while its notifications are opened. */
  docked: boolean;
  onOpen: (source: Source) => void;
  onGo: (route: Route) => void;
  onClose: () => void;
  via?: Transport;
}) {
  const [view, setView] = useState<"inbox" | "unread">("inbox");
  const inbox = useInbox("", view, signal, via);
  const unread = unreadBadge(inbox.counts);
  const root = useRef<HTMLElement>(null);
  const close = useRef(onClose);
  close.current = onClose;
  useEffect(() => root.current?.focus(), []);
  useEffect(() => {
    if (docked) return;
    const away = (event: Event) => {
      if (!(event.target instanceof Element) || root.current?.contains(event.target)) return;
      // The bell that opened it closes it itself.
      if (!event.target.closest("[data-notifications-toggle]")) close.current();
    };
    document.addEventListener("pointerdown", away);
    return () => document.removeEventListener("pointerdown", away);
  }, [docked]);

  const open = (event: MouseEvent, message: PlatformMessage) => {
    const plain = !(event.metaKey || event.ctrlKey || event.shiftKey || event.altKey);
    if (message.unread) void inbox.mark([message.id], "read");
    if (!plain) return;
    event.preventDefault();
    const source = primarySource(message);
    if (source?.kind === "thread") onOpen(source);
    else onGo(target(message));
    if (!docked) onClose();
  };
  const [title, hint] = defaultCopy.inboxViews.empty[view];
  return (
    <section
      ref={root}
      // It takes the focus when it opens, so Escape and Tab start here.
      tabIndex={-1}
      aria-label={defaultCopy.notifications.title}
      data-notifications={docked ? "docked" : "over"}
      className="humagen-notifications flex min-h-0 flex-col bg-aui-bg outline-none"
      onKeyDown={(event) => {
        if (event.key === "Escape" && !event.defaultPrevented) {
          event.preventDefault();
          onClose();
          return;
        }
        if (event.key !== "ArrowDown" && event.key !== "ArrowUp") return;
        const rows = [
          ...(root.current?.querySelectorAll<HTMLElement>("[data-notification]") ?? []),
        ];
        if (!rows.length) return;
        event.preventDefault();
        const at = rows.indexOf(document.activeElement as HTMLElement);
        const to = event.key === "ArrowDown" ? at + 1 : at - 1;
        rows[Math.max(0, Math.min(to, rows.length - 1))]?.focus();
      }}
    >
      <header className="flex min-h-14 shrink-0 items-center gap-1 pr-2 pl-4">
        <h2 className="min-w-0 flex-1 truncate font-semibold text-aui-base">
          {defaultCopy.notifications.title}
        </h2>
        <MoreMenu
          label={words.more}
          items={[
            {
              label: defaultCopy.inboxViews.markAllRead,
              disabled: unread === 0,
              onSelect: () => void inbox.readAll(),
            },
            {
              label: words.openAll,
              onSelect: () => {
                onGo({ page: "alerts" });
                onClose();
              },
            },
            {
              label: defaultCopy.notifications.settings,
              onSelect: () => {
                onGo({ page: "you", section: "notifications" });
                onClose();
              },
            },
          ]}
        />
        <Button variant="ghost" size="icon" aria-label={words.close} onClick={onClose}>
          <XIcon size={18} />
        </Button>
      </header>
      <div className="shrink-0 px-4 pb-2">
        <Segmented<"inbox" | "unread">
          label={words.show}
          value={view}
          options={[
            { id: "inbox", label: words.all },
            {
              id: "unread",
              label: unread ? words.unread(unread) : defaultCopy.inboxViews.unread,
            },
          ]}
          onChange={setView}
        />
      </div>
      <div className="aui-scroll min-h-0 flex-1 overflow-y-auto px-2 pb-3">
        <Problem message={inbox.problem} />
        {inbox.failed ? (
          <Empty title={defaultCopy.notifications.failed}>{words.failedHint}</Empty>
        ) : inbox.loading === "first" ? (
          <SkeletonRows count={5} height="3.5rem" />
        ) : inbox.messages.length === 0 ? (
          <Empty title={title}>{hint}</Empty>
        ) : (
          <ul className="flex flex-col">
            {inbox.messages.map((message) => (
              <Row
                key={message.id}
                message={message}
                onOpen={(event) => open(event, message)}
                onMark={() => void inbox.mark([message.id], message.unread ? "read" : "unread")}
              />
            ))}
          </ul>
        )}
        {inbox.hasMore && (
          <div className="flex justify-center pt-2">
            <Button
              variant="ghost"
              size="sm"
              disabled={inbox.loading === "more"}
              onClick={inbox.more}
            >
              {inbox.moreFailed ? defaultCopy.notifications.retry : words.earlier}
            </Button>
          </div>
        )}
      </div>
    </section>
  );
}

function Row({
  message,
  onOpen,
  onMark,
}: {
  message: PlatformMessage;
  onOpen: (event: MouseEvent) => void;
  onMark: () => void;
}) {
  const { word, dot } = standing(message);
  const agent =
    message.from.kind === "agent"
      ? message.from.name
      : message.about.find((source) => source.kind === "agent")?.id;
  const title = alertTitle({ title: message.subject, agent });
  // An alert with nothing to add says its title again, after its rule's name.
  const said = messagePreview(message);
  const preview = said.endsWith(message.subject) ? "" : said;
  const mark = message.unread ? defaultCopy.inboxViews.markRead : defaultCopy.inboxViews.markUnread;
  return (
    <li className="group relative">
      <a
        href={href(target(message))}
        data-notification={message.id}
        data-unread={message.unread || undefined}
        onClick={onOpen}
        className="flex min-w-0 gap-2.5 rounded-aui py-2.5 pr-9 pl-2 text-aui-sm hover:bg-aui-hover focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-aui-accent"
      >
        <span aria-hidden className={`mt-1.5 size-2 shrink-0 rounded-full ${dot}`} />
        <span className="flex min-w-0 flex-1 flex-col gap-0.5">
          <span
            className={`truncate ${message.unread ? "font-semibold" : ""}`}
            title={message.subject}
          >
            {title}
          </span>
          {preview && <span className="line-clamp-2 text-aui-muted">{preview}</span>}
          <span className="flex min-w-0 gap-2 text-aui-muted text-aui-xs">
            {word && <span className="font-medium">{word}</span>}
            <time dateTime={message.at}>{ago(message.at)}</time>
          </span>
        </span>
        {message.unread && <span className="sr-only">{defaultCopy.mailbox.unread}</span>}
      </a>
      {/* The unread dot is the control that clears it, and comes back on hover to set it again. */}
      <Button
        variant="ghost"
        size="icon-sm"
        aria-label={`${mark}: ${title}`}
        title={mark}
        onClick={onMark}
        className={`absolute top-1.5 right-1 ${message.unread ? "" : "opacity-0 focus-visible:opacity-100 group-hover:opacity-100 pointer-coarse:hidden"}`}
      >
        {message.unread ? (
          <>
            <span
              aria-hidden
              data-dot="unread"
              className="size-2 rounded-full bg-[var(--humagen-unread)] group-hover:hidden"
            />
            <CheckIcon size={14} className="hidden group-hover:block" />
          </>
        ) : (
          <CircleIcon size={14} />
        )}
      </Button>
    </li>
  );
}
