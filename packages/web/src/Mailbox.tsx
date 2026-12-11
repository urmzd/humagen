import { defaultCopy, MessagePartView } from "@humagen/components";
import {
  type ActionHandler,
  ActionId,
  filterMessages,
  type InboxItemState,
  type InboxMessage,
  isAnnouncement,
  isResolvable,
  type MessageFilter,
  type MessagePart,
  messagePreview,
  messageState,
  messageTemplate,
  openMessageCount,
  openParts,
  sortMessages,
  type TemplateId,
} from "@humagen/core";
import {
  AlertOctagonIcon,
  AlertTriangleIcon,
  BrainIcon,
  buttonClass,
  CheckCircleIcon,
  CheckIcon,
  ChevronRightIcon,
  CircleIcon,
  ClockIcon,
  EyeIcon,
  EyeOffIcon,
  FileIcon,
  GaugeIcon,
  InfoIcon,
  MegaphoneIcon,
  MessageIcon,
  ShieldIcon,
  SparkleIcon,
  TrashIcon,
  WebSurface,
  XCircleIcon,
  XIcon,
} from "@humagen/renderweb";
import {
  type ComponentType,
  type KeyboardEvent,
  type ReactNode,
  useEffect,
  useRef,
  useState,
} from "react";

/** Draws one part of a message. Runs inside the reading pane, so primitives and actions work. */
export type PartRenderer = (props: {
  message: InboxMessage;
  part: MessagePart;
  onAction: ActionHandler;
  viewer?: string;
}) => ReactNode;

export type MailboxShow = "open" | "resolved" | "all";

/** A mark a reader sets on their own copy of messages, from a row, the pane, or a selection. */
export type MailboxMark = "read" | "unread" | "hide" | "unhide" | "delete";

/** One of the reader's views, as the segmented control draws it. */
export interface MailboxView {
  id: string;
  label: string;
  /** Left out where the host does not count it. */
  count?: number;
}

export interface MailboxProps {
  messages: InboxMessage[];
  /** Controlled selection. Leave out to let the mailbox keep its own. */
  selectedId?: string | null;
  /** A selected record outside the current page stays readable without rejoining the list. */
  selectedMessage?: InboxMessage;
  onSelect?: (id: string | null) => void;
  /**
   * On a wide container with nothing selected, show the first message in the
   * reading pane instead of an empty one. A preview is not a read: it sends no
   * `ActionId.read` until the person picks the row.
   */
  previewFirst?: boolean;
  /**
   * Every click, in the shared contract: `payload.turnId` is the message id and
   * `payload.target` the part. Opening an unread message sends `ActionId.read`;
   * Dismiss sends `ActionId.dismiss`, Snooze `ActionId.snooze` with the time in
   * `option`, and Show for Me, on a message the reader hid for themselves
   * (`hidden`), `ActionId.unhide`. Apply them with `resolveMessage` from core.
   */
  onAction?: ActionHandler;
  viewer?: string;
  /**
   * Renderers by part type, or by `name` for custom parts. They replace the
   * built-in ones, so a host can draw its own budget meter or add a part
   * type without forking this component.
   */
  renderers?: Record<string, PartRenderer>;
  /** Draws who sent a message beside their name, such as an agent's mark. */
  renderSender?: (from: InboxMessage["from"]) => ReactNode;
  /**
   * Narrows the one list, for a host that offers its own filter menu. The
   * mailbox never splits by kind itself: every message carries its kind as a tag.
   */
  filter?: MessageFilter;
  /** Keep one list when the host combines requests and updates in a single feed. */
  groupByAction?: boolean;
  /** A host may identify repeated failures within one session. Keep each action on its own message. */
  failureKey?: (message: InboxMessage) => string | undefined;
  /** Rendered under the title, across the whole mailbox: the host's own filters. */
  toolbar?: ReactNode;
  /** Rendered after the last row: a "See more" control, a loading note. */
  listEnd?: ReactNode;
  /** Wrap the reading pane, for example to mark who sent the message. */
  renderFrame?: (message: InboxMessage, children: ReactNode) => ReactNode;
  /**
   * The host's own controls for the message being read, beside Snooze and
   * Hide: withdrawing what the reader posted, say. Return nothing for none.
   */
  messageActions?: (message: InboxMessage) => ReactNode;
  /** What an empty Open view says, for a host whose inbox holds other things. */
  emptyOpen?: { title: string; hint: string };
  defaultShow?: MailboxShow;
  /**
   * Controlled state filter, for a host that pages on the server. `null` hides
   * the control and shows whatever `messages` holds.
   */
  show?: MailboxShow | null;
  onShow?: (show: MailboxShow) => void;
  /** The number in the header, when `messages` is only one page of the inbox. */
  openCount?: number;
  /**
   * The reader's own views (Inbox, Hidden, Done), as a segmented control
   * with their counts, in place of the show control. With views, a row says
   * no state: which view it is in says it.
   */
  views?: MailboxView[];
  view?: string;
  onView?: (id: string) => void;
  /**
   * The reader's own marks. With it, each row offers Mark Read or Unread,
   * Hide or Unhide and Delete on hover and focus, rows can be selected to
   * mark many at once, and the reading pane offers the same in place of
   * Snooze and Dismiss. Leave out for none.
   */
  onMark?: (ids: string[], mark: MailboxMark) => void;
  /** Mark read what is unread in the view. */
  onReadAll?: () => void;
  /** What an empty view says, in place of the default. */
  emptyView?: { title: string; hint: string };
  /** ISO time used to decide whether a snooze has ended. */
  now?: string;
  /**
   * The mailbox's own title and count: an h2 (the default) inside a page that
   * has its own title, such as a project's; `false` where the host's page is
   * the inbox and its title and count are the page's, as the console's Inbox is.
   */
  heading?: 2 | false;
  className?: string;
}

const SHOW: Record<MailboxShow, InboxItemState[] | null> = {
  open: ["open"],
  resolved: ["resolved", "dismissed", "snoozed"],
  all: null,
};

type Icon = ComponentType<{ size?: number; className?: string }>;

/**
 * Each template's icon and tint for platform messages. Agent messages use
 * the sender's mark.
 */
const TEMPLATE_LOOK: Record<TemplateId, { icon: Icon; tint: string }> = {
  alert: { icon: AlertTriangleIcon, tint: "bg-aui-warn/12 text-aui-warn" },
  approval: { icon: ShieldIcon, tint: "bg-aui-accent-soft text-aui-accent" },
  question: { icon: MessageIcon, tint: "bg-aui-accent-soft text-aui-accent" },
  failure: { icon: XCircleIcon, tint: "bg-aui-bad/12 text-aui-bad" },
  memory: { icon: BrainIcon, tint: "bg-aui-accent-soft text-aui-accent" },
  limit: { icon: GaugeIcon, tint: "bg-aui-warn/12 text-aui-warn" },
  artifact: { icon: FileIcon, tint: "bg-aui-fg/10 text-aui-fg" },
  result: { icon: SparkleIcon, tint: "bg-aui-ok/12 text-aui-ok" },
  note: { icon: InfoIcon, tint: "bg-aui-fg/10 text-aui-muted" },
  mention: { icon: MessageIcon, tint: "bg-aui-accent-soft text-aui-accent" },
  announcement: { icon: MegaphoneIcon, tint: "bg-aui-accent-soft text-aui-accent" },
};

/**
 * What setting a message aside is called. An announcement is everyone's, and
 * putting it away hides only the reader's own copy, so it says so. An agent's
 * draft is its owners' to decide, and dismissing it does so for all of them.
 */
function hideLabel(message: InboxMessage): string {
  return isAnnouncement(message) ? defaultCopy.announcements.hideForMe : defaultCopy.dismiss;
}

/** The template's look, raised to the message's severity: an urgent alert is red. */
function lookOf(message: InboxMessage): { icon: Icon; tint: string } {
  const template = messageTemplate(message);
  const look = TEMPLATE_LOOK[template];
  if (message.severity === "bad" && template === "alert") {
    return { icon: AlertOctagonIcon, tint: "bg-aui-bad/12 text-aui-bad" };
  }
  return look;
}

const MINUTE = 60_000;
const DAY = 24 * 60 * MINUTE;

/** A list's time: "Now", "12m", "3h", "Yesterday", "Oct 20". Short, so the subject keeps the room. */
export function shortWhen(at: string, now = Date.now()): string {
  const t = Date.parse(at);
  if (Number.isNaN(t)) return "";
  const ago = now - t;
  if (ago < MINUTE) return "Now";
  if (ago < 60 * MINUTE) return `${Math.floor(ago / MINUTE)}m`;
  const then = new Date(t);
  const today = new Date(now);
  const sameDay = then.toDateString() === today.toDateString();
  if (sameDay || ago < 6 * 60 * MINUTE) return `${Math.floor(ago / (60 * MINUTE))}h`;
  if (new Date(now - DAY).toDateString() === then.toDateString()) return "Yesterday";
  return then.toLocaleDateString(undefined, {
    month: "short",
    day: "numeric",
    ...(then.getFullYear() === today.getFullYear() ? {} : { year: "numeric" }),
  });
}

/** The reading pane's time, in full: "Tue, Oct 21, 1:16 AM". */
function fullWhen(at: string): string {
  const d = new Date(at);
  if (!at || Number.isNaN(d.getTime())) return "";
  return d.toLocaleString(undefined, {
    weekday: "short",
    month: "short",
    day: "numeric",
    hour: "numeric",
    minute: "2-digit",
  });
}

/** Tomorrow at 9 in the reader's own time: when a snoozed message comes back. */
function tomorrowMorning(): string {
  const d = new Date();
  d.setDate(d.getDate() + 1);
  d.setHours(9, 0, 0, 0);
  return d.toISOString();
}

/** What the message is, as an icon in its template's tint. */
function TemplateMark({ message, size = "sm" }: { message: InboxMessage; size?: "sm" | "lg" }) {
  const { icon: Glyph, tint } = lookOf(message);
  return (
    <span
      aria-hidden="true"
      data-aui="template-mark"
      className={`inline-flex shrink-0 items-center justify-center rounded-full ${tint} ${size === "lg" ? "size-9" : "size-8"}`}
    >
      <Glyph size={size === "lg" ? 18 : 16} />
    </span>
  );
}

/** Avoid repeating the sender when generated subjects already lead with their name. */
export function notificationTitle(message: InboxMessage): string {
  const name = message.from.name;
  const title = message.subject;
  if (!name || title.slice(0, name.length).toLocaleLowerCase() !== name.toLocaleLowerCase())
    return title;
  const rest = title.slice(name.length);
  if (!/^\s+\S/.test(rest)) return title;
  const trimmed = rest.trimStart();
  return trimmed.charAt(0).toLocaleUpperCase() + trimmed.slice(1);
}

/** Parts whose shared card already draws its own box. */
const OWN_BOX = new Set<MessagePart["type"]>(["failure"]);

/** A small text button for the reading pane's header. Words, not a box of icons. */
const headerButton = `${buttonClass("ghost")} min-h-9 px-2.5 text-aui-sm font-normal text-aui-muted hover:text-aui-fg`;

/** A compact text button for the selection toolbar, so its marks fit the list's width. */
const bulkButton = `${buttonClass("ghost")} min-h-9 pointer-coarse:min-h-11 gap-1.5 px-2 text-aui-xs`;

/**
 * The inbox as a mailbox: a list of messages and a reading pane that shows the
 * selected message's parts in order, each with the controls that resolve it.
 * In a narrow container the list and the pane are separate views.
 *
 * Each message is laid out by its template (see `messageTemplate`): its icon,
 * its name and what it leads with. Messages that ask for something come first,
 * under "Needs you"; updates that are only there to be read follow them.
 *
 * Keys in the list: the arrows move, Enter opens the message and puts focus
 * on its first control, Escape goes back to the list. Nothing here animates:
 * everything in an inbox is waiting on a person.
 */
export function Mailbox({
  messages,
  selectedId,
  selectedMessage,
  onSelect,
  previewFirst = false,
  onAction = () => {},
  viewer,
  renderers = {},
  renderSender,
  toolbar,
  listEnd,
  renderFrame,
  messageActions,
  emptyOpen,
  filter,
  groupByAction = true,
  failureKey,
  defaultShow = "open",
  show: controlledShow,
  onShow,
  openCount,
  views,
  view,
  onView,
  onMark,
  onReadAll,
  emptyView,
  now,
  heading = 2,
  className,
}: MailboxProps) {
  const copy = defaultCopy;
  const vc = copy.inboxViews;
  // The rows picked to mark at once. A new view starts with none.
  const [picked, setPicked] = useState<Set<string>>(() => new Set());
  // A new view clears the selection. It is reset while rendering, not in an
  // effect: an effect also runs after the first render, and when that run is
  // still pending as a person picks their first row, it wipes the pick.
  const selectionScope = `${view ?? ""}:${filter?.query ?? ""}`;
  const [pickedIn, setPickedIn] = useState(selectionScope);
  if (pickedIn !== selectionScope) {
    setPickedIn(selectionScope);
    setPicked(new Set());
  }
  const [ownShow, setOwnShow] = useState<MailboxShow>(defaultShow);
  const show = controlledShow === undefined ? ownShow : controlledShow;
  const setShow = (next: MailboxShow) => {
    if (controlledShow === undefined) setOwnShow(next);
    onShow?.(next);
  };
  const [own, setOwn] = useState<string | null>(null);
  const pane = useRef<HTMLElement>(null);
  const list = useRef<HTMLElement>(null);

  const states = show ? SHOW[show] : null;
  const filtered = sortMessages(
    filter ? filterMessages(messages, filter, now) : messages,
    now,
  ).filter((m) => !states || states.includes(messageState(m, now)));
  const current = selectedId === undefined ? own : selectedId;
  const [expanded, setExpanded] = useState(new Set<string>());
  const groups = new Map<string, InboxMessage[]>();
  for (const message of filtered) {
    const key = failureKey?.(message);
    if (!key || messageState(message, now) !== "open") continue;
    const group = groups.get(key);
    if (group) group.push(message);
    else groups.set(key, [message]);
  }
  const repeats = new Map<string, { key: string; count: number; open: boolean; locked: boolean }>();
  const folded = new Set<string>();
  for (const items of groups.values()) {
    const first = items[0];
    if (!first || items.length < 2) continue;
    const open =
      expanded.has(first.id) || items.slice(1).some((m) => m.id === current || picked.has(m.id));
    repeats.set(first.id, {
      key: first.id,
      count: items.length,
      open,
      locked: items.slice(1).some((m) => picked.has(m.id)),
    });
    if (!open) for (const item of items.slice(1)) folded.add(item.id);
  }
  const shown = filtered.filter((m) => !folded.has(m.id));
  // Decisions first, then updates. Within each, the order stays most urgent first.
  const asking = shown.filter((m) => messageState(m, now) === "open" && openParts(m).length > 0);
  const rest = shown.filter((m) => !asking.includes(m));
  const grouped = groupByAction && show !== "resolved" && asking.length > 0 && rest.length > 0;
  const ordered = [...asking, ...rest];
  const chosen = ordered.filter((m) => picked.has(m.id));
  const choosing = Boolean(onMark) && chosen.length > 0;
  const pick = (id: string, on: boolean) =>
    setPicked((was) => {
      const next = new Set(was);
      if (on) next.add(id);
      else next.delete(id);
      return next;
    });
  const markChosen = (mark: MailboxMark) => {
    onMark?.(
      chosen.map((m) => m.id),
      mark,
    );
    setPicked(new Set());
  };

  // Keep showing a message that just left this tab, so its record is read where it was resolved.
  const selected =
    messages.find((m) => m.id === current) ??
    (selectedMessage?.id === current ? selectedMessage : null);
  // Narrow screens never see the preview: the pane stays hidden until a row is picked.
  const shownInPane = selected ?? (previewFirst ? (ordered[0] ?? null) : null);
  const count = openCount ?? openMessageCount(messages, now);

  // Reading is showing: a row click and a deep link (`selectedId`) both mark it read, once.
  const read = useRef<{ id: string | null; marked: boolean }>({ id: null, marked: false });
  useEffect(() => {
    // Reopening a notification marked unread is a new read during this mount.
    if (read.current.id !== current) read.current = { id: current, marked: false };
    if (!selected?.unread || read.current.marked) return;
    read.current.marked = true;
    onAction({ id: ActionId.read, payload: { turnId: selected.id, target: selected.id } });
  }, [current, selected, onAction]);

  const select = (id: string | null) => {
    if (selectedId === undefined) setOwn(id);
    onSelect?.(id);
  };
  const dismiss = (message: InboxMessage) =>
    onAction({ id: ActionId.dismiss, payload: { turnId: message.id, target: message.id } });
  const snooze = (message: InboxMessage) =>
    onAction({
      id: ActionId.snooze,
      payload: { turnId: message.id, target: message.id, option: tomorrowMorning() },
    });
  const unhide = (message: InboxMessage) =>
    onAction({ id: ActionId.unhide, payload: { turnId: message.id, target: message.id } });

  const onListKey = (e: KeyboardEvent) => {
    if ((e.target as HTMLElement).closest("input, textarea, select, [contenteditable=true]"))
      return;
    const i = ordered.findIndex((m) => m.id === current);
    const move = (to: number) => {
      const next = ordered[Math.max(0, Math.min(ordered.length - 1, to))];
      if (!next) return;
      e.preventDefault();
      select(next.id);
      list.current?.querySelector<HTMLElement>(`[data-message="${CSS.escape(next.id)}"]`)?.focus();
    };
    if (e.key === "ArrowDown") move(i + 1);
    else if (e.key === "ArrowUp") move(i - 1);
    else if (e.key === "Home") move(0);
    else if (e.key === "End") move(ordered.length - 1);
    else if (e.key === "x" && onMark && current) {
      // x picks the row in focus, as a mail client's does.
      e.preventDefault();
      pick(current, !picked.has(current));
    } else if (e.key === "Enter" && selected) {
      e.preventDefault();
      // Land on the first thing that resolves it, or on the pane itself to read.
      const first = pane.current?.querySelector<HTMLElement>(
        '[data-aui="button"][data-style="primary"], [data-aui="button"], textarea',
      );
      (first ?? pane.current)?.focus();
    }
  };

  const onPaneKey = (e: KeyboardEvent) => {
    if (e.key !== "Escape" || !shownInPane) return;
    e.preventDefault();
    select(null);
    list.current
      ?.querySelector<HTMLElement>(`[data-message="${CSS.escape(shownInPane.id)}"]`)
      ?.focus();
  };

  const row = (m: InboxMessage) => {
    const state = messageState(m, now);
    const open = state === "open";
    const on = picked.has(m.id);
    const repeat = repeats.get(m.id);
    return (
      <li key={m.id} className={`group relative ${onMark ? "flex flex-wrap items-start" : ""}`}>
        {onMark && (
          // Picking is its own control beside the row, never inside its button.
          <label
            // It takes the sender mark's own slot (px-2, size-8), so nothing shifts or overlaps.
            className={`absolute top-2.5 left-2 z-10 flex size-8 cursor-pointer items-center justify-center pointer-coarse:top-1 pointer-coarse:left-0.5 pointer-coarse:size-11 pointer-coarse:opacity-100 group-focus-within:opacity-100 group-hover:opacity-100 has-[:focus-visible]:opacity-100 ${choosing || on ? "opacity-100" : "opacity-0"}`}
          >
            <input
              type="checkbox"
              checked={on}
              onChange={(e) => pick(m.id, e.target.checked)}
              aria-label={vc.select(m.subject)}
              className="size-4 accent-[var(--aui-accent)]"
            />
          </label>
        )}
        <button
          type="button"
          data-message={m.id}
          data-template={messageTemplate(m)}
          aria-current={m.id === shownInPane?.id ? "true" : undefined}
          onClick={() => select(m.id)}
          className={`flex w-full min-w-0 items-start gap-3 rounded-aui py-2.5 text-left transition-colors hover:bg-aui-hover focus-visible:outline-2 focus-visible:outline-aui-accent focus-visible:-outline-offset-2 aria-[current]:bg-aui-accent-soft motion-reduce:transition-none px-2 ${on ? "bg-aui-subtle" : ""}`}
        >
          <span
            className={`inline-flex size-8 shrink-0 items-center justify-center ${onMark ? `group-focus-within:invisible group-hover:invisible pointer-coarse:invisible ${choosing || on ? "invisible" : ""}` : ""}`}
          >
            {(m.from.kind === "agent" && renderSender?.(m.from)) || <TemplateMark message={m} />}
          </span>
          <span className="flex min-w-0 flex-1 flex-col gap-1">
            <span className="flex min-w-0 items-center gap-2">
              <span
                className={`min-w-0 flex-1 truncate text-aui-sm text-aui-fg ${m.unread ? "font-semibold" : ""} ${onMark ? "[@media(pointer:fine)]:group-hover:pr-20 [@media(pointer:fine)]:group-focus-within:pr-20" : ""}`}
              >
                {notificationTitle(m)}
              </span>
              <time
                dateTime={m.at}
                title={fullWhen(m.at)}
                className={`shrink-0 text-aui-2xs text-aui-muted tabular-nums ${onMark ? "[@media(pointer:fine)]:group-hover:hidden [@media(pointer:fine)]:group-focus-within:hidden" : ""}`}
              >
                {shortWhen(m.at)}
              </time>
              {m.unread && (
                <span
                  className={`size-1.5 shrink-0 rounded-full bg-aui-accent ${onMark ? "[@media(pointer:fine)]:group-hover:hidden [@media(pointer:fine)]:group-focus-within:hidden" : ""}`}
                >
                  <span className="sr-only">{copy.mailbox.unread}</span>
                </span>
              )}
            </span>
            <span className="flex min-w-0 items-baseline gap-2 text-aui-xs text-aui-muted">
              <span className="min-w-0 flex-1 truncate">
                {m.from.name} | {messagePreview(m)}
              </span>
              {!open && !views && (
                <span className="shrink-0 text-aui-2xs capitalize">
                  {m.hidden && state === "dismissed" ? copy.announcements.hidden : state}
                </span>
              )}
            </span>
          </span>
        </button>
        {repeat && (
          <button
            type="button"
            className="w-full px-3 py-1.5 text-left text-aui-xs text-aui-muted hover:text-aui-fg"
            aria-expanded={repeat.open}
            disabled={repeat.locked}
            onClick={() => {
              if (
                repeat.open &&
                current &&
                current !== m.id &&
                groups.get(failureKey?.(m) ?? "")?.some((v) => v.id === current)
              )
                select(m.id);
              setExpanded((was) => {
                const next = new Set(was);
                if (repeat.open) next.delete(repeat.key);
                else next.add(repeat.key);
                return next;
              });
            }}
          >
            {repeat.open ? "Show latest only" : "Show all"} · {repeat.count} attempts
          </button>
        )}
        {onMark && (
          // The reader's own marks, on hover and focus, as an email client's row actions are.
          <fieldset
            aria-label={vc.actions(m.subject)}
            // On the title line, in the time's place, on the row's own background.
            className="pointer-events-none absolute top-2 right-1.5 m-0 flex items-center border-0 p-0 gap-0.5 opacity-0 pointer-coarse:hidden group-focus-within:pointer-events-auto group-focus-within:opacity-100 group-hover:pointer-events-auto group-hover:opacity-100"
          >
            <RowAction
              label={m.unread ? vc.markRead : vc.markUnread}
              subject={m.subject}
              onClick={() => onMark([m.id], m.unread ? "read" : "unread")}
            >
              {m.unread ? <CheckIcon size={14} /> : <CircleIcon size={14} />}
            </RowAction>
            <RowAction
              label={m.hidden ? vc.unhide : vc.hide}
              subject={m.subject}
              onClick={() => onMark([m.id], m.hidden ? "unhide" : "hide")}
            >
              {m.hidden ? <EyeIcon size={14} /> : <EyeOffIcon size={14} />}
            </RowAction>
            <RowAction
              label={vc.delete}
              subject={m.subject}
              onClick={() => onMark([m.id], "delete")}
            >
              <TrashIcon size={14} />
            </RowAction>
          </fieldset>
        )}
        {/* Put away without opening it, as an email client's hover action does. */}
        {open && !onMark && (
          <button
            type="button"
            onClick={() => dismiss(m)}
            title={hideLabel(m)}
            aria-label={`${hideLabel(m)}: ${m.subject}`}
            className="absolute top-2 right-2 inline-flex size-6 items-center justify-center rounded-aui-sm text-aui-muted opacity-0 transition-opacity hover:bg-aui-hover hover:text-aui-fg focus-visible:opacity-100 focus-visible:outline-2 focus-visible:outline-aui-accent group-focus-within:opacity-100 group-hover:opacity-100 motion-reduce:transition-none"
          >
            <XIcon size={14} />
          </button>
        )}
      </li>
    );
  };

  const group = (label: string, items: InboxMessage[]) => (
    <li key={label} className="flex flex-col">
      <h3 className="px-3 pt-3 pb-1 font-medium text-aui-2xs text-aui-muted uppercase tracking-wider">
        {label}
        <span className="pl-1.5 tabular-nums">{items.length}</span>
      </h3>
      <ul className="flex flex-col gap-px">{items.map(row)}</ul>
    </li>
  );

  const reading = shownInPane ? (
    <ReadingPane
      message={shownInPane}
      now={now}
      viewer={viewer}
      renderers={renderers}
      renderSender={renderSender}
      onAction={onAction}
      onBack={() => select(null)}
      onDismiss={() => dismiss(shownInPane)}
      onSnooze={() => snooze(shownInPane)}
      onUnhide={() => unhide(shownInPane)}
      onMark={onMark && ((mark) => onMark([shownInPane.id], mark))}
      actions={messageActions?.(shownInPane)}
    />
  ) : (
    <div className="flex flex-1 flex-col items-center justify-center gap-1 py-16 text-center">
      <p className="font-medium text-aui-fg text-aui-sm">{copy.mailbox.pick}</p>
      {/* Its keys are listed with every other key, in the console's Keyboard Shortcuts. */}
      <p className="text-aui-muted text-aui-xs">{copy.mailbox.pickHint}</p>
    </div>
  );

  const nothingOpen = show === "open" && !filter;
  const viewControl = views && (
    <fieldset className="inline-flex min-w-0 shrink-0 flex-wrap rounded-aui border border-aui-border p-0.5">
      <legend className="sr-only">{vc.label}</legend>
      {views.map((v) => (
        <button
          key={v.id}
          type="button"
          aria-pressed={view === v.id || (v.id === "inbox" && view === "unread")}
          onClick={() => onView?.(v.id)}
          className="inline-flex h-7 pointer-coarse:h-11 pointer-coarse:min-w-11 items-center gap-1.5 rounded-aui-sm px-2.5 text-aui-muted text-aui-xs transition-colors hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent aria-pressed:bg-aui-subtle aria-pressed:text-aui-fg motion-reduce:transition-none"
        >
          {v.label}
          {v.count !== undefined && v.count > 0 && (
            <span className="text-aui-2xs tabular-nums opacity-80">{v.count}</span>
          )}
        </button>
      ))}
    </fieldset>
  );
  const bulk = onMark && (
    <div
      role="toolbar"
      aria-label={vc.bulk}
      className="flex min-h-11 min-w-0 flex-wrap items-center gap-x-1 gap-y-1"
    >
      <label
        className={`inline-flex min-h-11 cursor-pointer items-center gap-2 pr-2 pl-2.5 text-aui-xs text-aui-muted ${choosing ? "" : "opacity-0 focus-within:opacity-100 group-hover/mailbox:opacity-100"}`}
      >
        <input
          type="checkbox"
          aria-label={vc.selectAll}
          checked={ordered.length > 0 && chosen.length === ordered.length}
          ref={(el) => {
            if (el) el.indeterminate = chosen.length > 0 && chosen.length < ordered.length;
          }}
          disabled={ordered.length === 0}
          onChange={(e) =>
            setPicked(e.target.checked ? new Set(ordered.map((m) => m.id)) : new Set())
          }
          className="size-4 accent-[var(--aui-accent)]"
        />
        {choosing ? vc.selected(chosen.length) : vc.selectAll}
      </label>
      {choosing ? (
        <>
          <button type="button" className={bulkButton} onClick={() => markChosen("read")}>
            <CheckIcon size={14} />
            {vc.markRead}
          </button>
          <button type="button" className={bulkButton} onClick={() => markChosen("unread")}>
            <CircleIcon size={14} />
            {vc.markUnread}
          </button>
          {chosen.every((m) => m.hidden) ? (
            <button type="button" className={bulkButton} onClick={() => markChosen("unhide")}>
              <EyeIcon size={14} />
              {vc.unhide}
            </button>
          ) : (
            <button type="button" className={bulkButton} onClick={() => markChosen("hide")}>
              <EyeOffIcon size={14} />
              {vc.hide}
            </button>
          )}
          <button type="button" className={bulkButton} onClick={() => markChosen("delete")}>
            <TrashIcon size={14} />
            {vc.delete}
          </button>
          <button type="button" className={bulkButton} onClick={() => setPicked(new Set())}>
            {vc.clear}
          </button>
        </>
      ) : null}
    </div>
  );
  const showControl = (
    <>
      {viewControl}
      {/* Open, resolved or all: a quiet segmented control, never a native select. */}
      {show && !views && (
        <fieldset className="ml-auto inline-flex shrink-0 rounded-aui border border-aui-border p-0.5">
          <legend className="sr-only">{copy.show.label}</legend>
          {(Object.keys(SHOW) as MailboxShow[]).map((id) => (
            <button
              key={id}
              type="button"
              aria-pressed={show === id}
              onClick={() => setShow(id)}
              className="h-6 pointer-coarse:h-11 pointer-coarse:min-w-11 rounded-aui-sm px-2.5 text-aui-muted text-aui-xs transition-colors hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent aria-pressed:bg-aui-subtle aria-pressed:text-aui-fg motion-reduce:transition-none"
            >
              {copy.show[id]}
            </button>
          ))}
        </fieldset>
      )}
    </>
  );

  return (
    <section
      aria-label={copy.inbox}
      onKeyDown={(e) => {
        const target = e.target as HTMLElement;
        if (
          e.altKey ||
          e.ctrlKey ||
          e.metaKey ||
          target.closest('input, textarea, select, [contenteditable="true"], [role="textbox"]')
        )
          return;
        if (e.key === "j" || e.key === "k") {
          e.preventDefault();
          const index = ordered.findIndex((m) => m.id === current);
          const next =
            ordered[Math.max(0, Math.min(ordered.length - 1, index + (e.key === "j" ? 1 : -1)))];
          if (next) select(next.id);
        } else if (selected && onMark && (e.key === "e" || e.key === "u")) {
          e.preventDefault();
          onMark([selected.id], e.key === "e" ? "hide" : "unread");
        }
      }}
      className={`@container group/mailbox flex min-h-0 min-w-0 flex-col ${className ?? ""}`}
    >
      {heading !== false && (
        <header className="flex flex-wrap items-center gap-x-3 gap-y-2 pb-3">
          <h2 className="font-semibold text-aui-lg">{copy.inbox}</h2>
          {count > 0 && (
            <span className="rounded-full bg-aui-accent-soft px-2 py-0.5 font-medium text-aui-2xs text-aui-fg tabular-nums">
              {count} open
            </span>
          )}
          {showControl}
        </header>
      )}
      {(toolbar || (heading === false && (show || views)) || onReadAll) && (
        <div className="flex min-w-0 flex-wrap items-center gap-2 pb-3">
          {toolbar && (
            <div className="min-w-0 basis-full @2xl:basis-auto @2xl:flex-1">{toolbar}</div>
          )}
          {heading === false && showControl}
          {onReadAll && (
            <button
              type="button"
              className="ml-auto inline-flex h-9 items-center rounded-aui px-2 text-aui-sm text-aui-muted transition-colors hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent disabled:opacity-40 motion-reduce:transition-none"
              disabled={!ordered.some((m) => m.unread)}
              onClick={onReadAll}
            >
              {vc.markAllRead}
            </button>
          )}
        </div>
      )}
      <div className="flex min-h-0 min-w-0 flex-1 border-aui-border border-t">
        <div
          className={`min-h-0 w-full min-w-0 flex-col @2xl:flex @2xl:w-[23.75rem] @2xl:shrink-0 @2xl:border-aui-border @2xl:border-r @2xl:pr-2 ${selected ? "hidden" : "flex"}`}
        >
          {bulk && choosing && <div className="border-aui-border border-b">{bulk}</div>}
          {ordered.length === 0 ? (
            <div className="flex flex-col items-center gap-1.5 px-4 py-14 text-center">
              <CheckCircleIcon size={22} className="text-aui-ok" />
              <p className="font-medium text-aui-sm">
                {emptyView?.title ??
                  (nothingOpen ? (emptyOpen?.title ?? copy.mailbox.emptyOpen) : copy.mailbox.empty)}
              </p>
              <p className="max-w-64 text-aui-muted text-aui-xs">
                {emptyView?.hint ??
                  (nothingOpen
                    ? (emptyOpen?.hint ?? copy.mailbox.emptyOpenHint)
                    : copy.mailbox.emptyHint)}
              </p>
            </div>
          ) : (
            <section
              ref={list}
              aria-label={copy.mailbox.messages}
              onKeyDown={onListKey}
              className="aui-scroll min-h-0 min-w-0 flex-1 overflow-y-auto overflow-x-hidden pt-1"
            >
              {grouped ? (
                <ul className="flex flex-col">
                  {group(copy.mailbox.needsYou, asking)}
                  {group(copy.mailbox.updates, rest)}
                </ul>
              ) : (
                <ul className="flex flex-col gap-px">{ordered.map(row)}</ul>
              )}
              {listEnd}
            </section>
          )}
        </div>
        <section
          ref={pane}
          aria-label={copy.mailbox.reading}
          tabIndex={-1}
          onKeyDown={onPaneKey}
          className={`min-h-0 min-w-0 flex-1 flex-col outline-none @2xl:flex @2xl:pl-6 ${selected ? "flex" : "hidden"}`}
        >
          {shownInPane && renderFrame ? renderFrame(shownInPane, reading) : reading}
        </section>
      </div>
    </section>
  );
}

/** One of a row's own marks: an icon button, named in words for a screen reader and a tooltip. */
function RowAction({
  label,
  subject,
  onClick,
  children,
}: {
  label: string;
  subject: string;
  onClick: () => void;
  children: ReactNode;
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      title={label}
      aria-label={`${label}: ${subject}`}
      className="inline-flex size-6 pointer-coarse:size-11 items-center justify-center rounded-aui-sm text-aui-muted hover:bg-aui-hover hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent"
    >
      {children}
    </button>
  );
}

/**
 * One message, read: its subject, who sent it and when, what its template
 * leads with, then its parts. Prose reads as the body of an email; each part
 * that asks for something, or holds a file, sits in its own card.
 */
function ReadingPane({
  message,
  now,
  viewer,
  renderers,
  renderSender,
  onAction,
  onBack,
  onDismiss,
  onSnooze,
  onUnhide,
  onMark,
  actions,
}: {
  message: InboxMessage;
  now?: string;
  viewer?: string;
  renderers: Record<string, PartRenderer>;
  renderSender?: (from: InboxMessage["from"]) => ReactNode;
  onAction: ActionHandler;
  onBack: () => void;
  onDismiss: () => void;
  onSnooze: () => void;
  onUnhide: () => void;
  /** The reader's own marks, in place of Snooze and Dismiss. */
  onMark?: (mark: MailboxMark) => void;
  /** The host's own controls for this message. */
  actions?: ReactNode;
}) {
  const copy = defaultCopy;
  const state = messageState(message, now);
  const open = state === "open";
  const template = messageTemplate(message);
  // Posted for everyone, not an agent's draft waiting for an owner.
  const announcement = isAnnouncement(message);
  // Set aside by this reader alone, so it is theirs to bring back. With marks, any message they hid.
  const hidden = onMark
    ? Boolean(message.hidden)
    : Boolean(message.hidden) && (state === "dismissed" || state === "snoozed");
  const vc = copy.inboxViews;
  return (
    <article
      data-aui="message"
      data-template={template}
      data-from-kind={message.from.kind}
      data-from-name={message.from.name}
      data-severity={message.severity ?? "neutral"}
      data-state={state}
      className="flex min-h-0 min-w-0 flex-1 flex-col"
    >
      {/* On a narrow pane the controls wrap under Back rather than run off the edge. */}
      <div className="flex min-w-0 flex-wrap items-center gap-2 py-3">
        <button type="button" onClick={onBack} className={`${headerButton} @2xl:hidden`}>
          <ChevronRightIcon size={16} className="rotate-180" />
          {copy.mailbox.back}
        </button>
        {onMark && (
          <div className="ml-auto flex min-w-0 flex-wrap items-center justify-end gap-x-3 gap-y-2">
            {/* Opening marks it read, so the first control undoes that. */}
            <button type="button" onClick={() => onMark("unread")} className={headerButton}>
              <CircleIcon size={16} />
              {vc.markUnread}
            </button>
            <button
              type="button"
              onClick={() => onMark(message.hidden ? "unhide" : "hide")}
              className={headerButton}
            >
              {message.hidden ? <EyeIcon size={16} /> : <EyeOffIcon size={16} />}
              {message.hidden ? vc.unhide : vc.hide}
            </button>
            <button type="button" onClick={() => onMark("delete")} className={headerButton}>
              <TrashIcon size={16} />
              {vc.delete}
            </button>
            {actions}
          </div>
        )}
        {!onMark && (open || hidden || actions) && (
          <div className="ml-auto flex min-w-0 flex-wrap items-center justify-end gap-x-3 gap-y-2">
            {open && (
              <>
                <button
                  type="button"
                  onClick={onSnooze}
                  title={copy.mailbox.snoozeTitle}
                  className={headerButton}
                >
                  <ClockIcon size={16} />
                  {copy.mailbox.snooze}
                </button>
                <button type="button" onClick={onDismiss} className={headerButton}>
                  <XIcon size={16} />
                  {hideLabel(message)}
                </button>
              </>
            )}
            {hidden && (
              <button type="button" onClick={onUnhide} className={headerButton}>
                <EyeIcon size={16} />
                {copy.announcements.showForMe}
              </button>
            )}
            {actions}
          </div>
        )}
      </div>
      <div className="aui-scroll min-h-0 min-w-0 flex-1 overflow-y-auto overflow-x-hidden pb-4">
        <header className="flex min-w-0 flex-col gap-4 pb-6">
          <h3 className="break-words font-semibold text-[1.25rem] text-aui-fg leading-snug">
            {notificationTitle(message)}
          </h3>
          <div className="flex min-w-0 flex-wrap items-start gap-x-3 gap-y-2">
            {(message.from.kind === "agent" && renderSender?.(message.from)) || (
              <TemplateMark message={message} size="lg" />
            )}
            <span className="min-w-0 break-words font-medium text-aui-fg text-aui-sm">
              {message.from.name}
            </span>
            <time dateTime={message.at} className="text-aui-muted text-aui-xs tabular-nums">
              {fullWhen(message.at)}
            </time>
          </div>
        </header>
        <WebSurface onAction={onAction}>
          <div className="flex min-w-0 flex-col gap-5">
            {message.parts.map((part) => {
              const render = renderers[part.type === "custom" ? part.name : part.type];
              // Prose is the body; anything to act on or open is a card of its own,
              // unless it already draws its own box, so no box sits inside another.
              const card =
                (isResolvable(part) || part.type === "artifact") && !OWN_BOX.has(part.type);
              return (
                <section
                  key={part.id}
                  data-aui-part={part.type}
                  aria-label={copy.partKind[part.type]}
                  className={
                    card
                      ? "aui-stack min-w-0 overflow-hidden rounded-aui-lg border border-aui-border bg-aui-surface p-4 sm:p-5"
                      : "aui-stack min-w-0 max-w-[68ch] break-words"
                  }
                >
                  {render ? (
                    render({ message, part, onAction, viewer })
                  ) : (
                    <MessagePartView message={message} part={part} viewer={viewer} copy={copy} />
                  )}
                </section>
              );
            })}
          </div>
        </WebSurface>
        {open && openParts(message).length === 0 && !onMark && (
          <p className="pt-4 text-aui-muted text-aui-xs">
            {announcement ? copy.announcements.readOnly : copy.mailbox.readOnly}
          </p>
        )}
        {hidden && onMark && <p className="pt-4 text-aui-muted text-aui-xs">{vc.hiddenNote}</p>}
        {hidden && !onMark && (
          <p className="pt-4 text-aui-muted text-aui-xs">
            {state === "snoozed"
              ? copy.announcements.snoozedForYou
              : copy.announcements.hiddenForYou}
          </p>
        )}
        {announcement && state === "dismissed" && !hidden && (
          <p className="pt-4 text-aui-muted text-aui-xs">{copy.announcements.withdrawn}</p>
        )}
      </div>
    </article>
  );
}
