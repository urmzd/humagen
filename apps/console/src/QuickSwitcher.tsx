import { defaultCopy } from "@humagen/components";
import {
  FileIcon,
  LayersIcon,
  MessageIcon,
  ProjectIcon,
  SearchIcon,
  XIcon,
} from "@humagen/renderweb";
import { Modal } from "@humagen/web";
import {
  Fragment,
  type KeyboardEvent,
  type MouseEvent,
  type ReactNode,
  useEffect,
  useRef,
  useState,
} from "react";
import { setAgentHues } from "./agentHues.ts";
import { api, type DiscoveryItem } from "./api.ts";
import { found, goToPlaces, type SearchAction, searchActions } from "./navigationLists.ts";
import { PLACE_ICONS, placeIcon } from "./placeIcons.tsx";
import { type ProjectRef, readableProject } from "./projects.ts";
import { href, type Route } from "./route.ts";
import { ariaKeys, keysOf, shortcut } from "./shortcuts.ts";
import { AgentMark, Problem, Segmented } from "./ui.tsx";
import { sidebarPlaces } from "./workspace-navigation.ts";

const words = defaultCopy.projectSwitcher;
const kinds = ["", "conversation", "message", "project", "agent", "file", "source"] as const;
const kindLabel = (kind: string) =>
  ({
    project: words.projects,
    agent: words.agents,
    conversation: words.conversations,
    message: words.messages,
    file: words.files,
    source: words.sources,
  })[kind] ?? words.all;

function destination(item: DiscoveryItem): Route {
  if (item.kind === "project") return { page: "project", name: item.id === "~" ? "" : item.id };
  if (item.kind === "agent") return { page: "agent", name: item.id, tab: "prompt" };
  if (item.kind === "source")
    return { page: "context", source: item.source ?? item.id, tab: "documents" };
  if (item.kind === "file") return { page: "files", tab: "deliverables", artifact: item.id };
  return {
    page: "conversation",
    id: item.thread ?? item.id,
    ...(item.message ? { message: item.message } : {}),
  };
}

const plain = (event: MouseEvent) =>
  event.button === 0 && !event.metaKey && !event.ctrlKey && !event.shiftKey && !event.altKey;

/** The id of the result Enter opens from the field. */
const chosenRow = "workspace-search-chosen";
const resultsId = "workspace-search-results";

/** A row of the Go To and Actions groups: one line, its glyph, and its keys at the end. */
const shortRow =
  "flex min-h-11 w-full min-w-0 items-center gap-3 rounded-aui px-3 py-1.5 text-left text-aui-sm hover:bg-aui-hover data-preselected:bg-aui-hover focus-visible:bg-aui-hover focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-aui-accent";
const markBox =
  "inline-flex size-8 shrink-0 items-center justify-center rounded-aui border border-aui-border text-aui-muted";
const groupTitle = "px-2 pb-2 text-aui-2xs text-aui-muted";

/** A group of the results' options, named by its heading. */
function OptionGroup({
  id,
  label,
  className,
  children,
}: {
  id: string;
  label: string;
  className?: string;
  children: ReactNode;
}) {
  return (
    // biome-ignore lint/a11y/useSemanticElements: a listbox groups its options with role group, not a fieldset
    <div role="group" aria-labelledby={id} className={className}>
      <div id={id} role="presentation" className={groupTitle}>
        {label}
      </div>
      <div className="flex min-w-0 flex-col gap-1">{children}</div>
    </div>
  );
}

/**
 * Search: the places the person may open and what they may do (Go To and
 * Actions, from the navigation they have), then a bounded server search.
 * Every result keeps its own address, and an action prints its keys.
 */
export function QuickSwitcher({
  onClose,
  onGo,
  open = true,
  projects = [],
  personalProject,
  workspaceName,
  can = () => false,
  roles = [],
  onShortcuts,
}: {
  projects?: ProjectRef[];
  personalProject?: string;
  workspaceName?: string;
  onClose: () => void;
  onGo: (route: Route) => void;
  open?: boolean;
  /** What the person may do: Go To and Actions list only what it allows. */
  can?: (permission: string) => boolean;
  roles?: readonly string[];
  /** Opens the keyboard shortcuts, which Actions then offers. */
  onShortcuts?: () => void;
}) {
  const [query, setQuery] = useState("");
  const [items, setItems] = useState<DiscoveryItem[]>([]);
  const [kind, setKind] = useState("");
  const [loading, setLoading] = useState(true);
  const [problem, setProblem] = useState<string | null>(null);
  const input = useRef<HTMLInputElement>(null);
  const results = useRef<HTMLDivElement>(null);
  // While the person types, the first result is chosen: Enter opens it.
  const [typing, setTyping] = useState(true);
  // The result the arrows moved focus to, chosen while it has focus.
  const [active, setActive] = useState<string>();
  useEffect(() => {
    let current = true;
    setLoading(true);
    setItems([]);
    setProblem(null);
    const timer = setTimeout(() => {
      api
        .discover(query.trim(), { limit: 20, content: true, ...(kind ? { kinds: [kind] } : {}) })
        .then((matches) => {
          if (!current) return;
          setAgentHues(
            Object.fromEntries(
              matches
                .filter((item) => item.kind === "agent" && item.hue !== undefined)
                .map((item) => [item.id, item.hue as number]),
            ),
          );
          setItems(matches);
        })
        .catch(() => {
          if (current) setProblem(words.failed);
        })
        .finally(() => {
          if (current) setLoading(false);
        });
    }, 160);
    return () => {
      current = false;
      clearTimeout(timer);
    };
  }, [query, kind]);
  const typed = query.trim();
  // Places and actions are not records: a kind narrows the search to records alone.
  const browse = !kind && !typed && !loading && !problem && !items.length;
  const places = browse
    ? sidebarPlaces(can)
    : !kind && typed
      ? goToPlaces(can, roles).filter((p) => found(typed, p.label))
      : [];
  const actions = kind
    ? []
    : searchActions(can, { shortcuts: !!onShortcuts }).filter(
        (a) => !typed || found(typed, a.label),
      );
  const nearby = places.length + actions.length;
  // The result Enter opens from the field: the first one shown, in the order shown.
  const first =
    !typed || !typing
      ? undefined
      : places[0]
        ? `place:${places[0].id}`
        : actions[0]
          ? `action:${actions[0].id}`
          : items[0] && `item:${items[0].kind}:${items[0].id}`;
  // Each result is an option of the field's listbox, out of the tab order: the arrows reach it.
  // While the person types, the first is chosen and is the field's active descendant, so a
  // screen reader names it as it changes. Once the arrows move focus into the results, the
  // focused one is chosen instead, and focus itself names it: the field then names none.
  const chosen = typing ? first : active;
  const option = (key: string) => ({
    role: "option",
    tabIndex: -1,
    onFocus: () => setActive(key),
    onBlur: () => setActive((was) => (was === key ? undefined : was)),
    ...(key === chosen ? { "aria-selected": true } : {}),
    ...(key === first ? { "data-preselected": "", id: chosenRow } : {}),
  });
  const shown = places.length + actions.length + items.length;
  const enter = (event: KeyboardEvent) => {
    if (event.key !== "Enter" || event.nativeEvent.isComposing || !first) return;
    const row = results.current?.querySelector<HTMLElement>("[data-preselected]");
    if (!row) return;
    event.preventDefault();
    row.click();
  };
  const move = (event: KeyboardEvent, fromInput = false) => {
    if (event.nativeEvent.isComposing || !["ArrowDown", "ArrowUp"].includes(event.key)) return;
    const links = [...(results.current?.querySelectorAll<HTMLElement>('[role="option"]') ?? [])];
    if (links.length === 0) return;
    event.preventDefault();
    const at = links.indexOf(document.activeElement as HTMLElement);
    if (fromInput) (event.key === "ArrowDown" ? links[0] : links.at(-1))?.focus();
    else if (at === 0 && event.key === "ArrowUp") input.current?.focus();
    else links[(at + (event.key === "ArrowDown" ? 1 : links.length - 1)) % links.length]?.focus();
  };
  const go = (route: Route) => (event: MouseEvent<HTMLAnchorElement>) => {
    if (!plain(event)) return;
    event.preventDefault();
    onGo(route);
    onClose();
  };
  const act = (action: SearchAction) => {
    const keys = action.shortcut ? shortcut(action.shortcut) : undefined;
    const body = (
      <>
        <span aria-hidden className={markBox}>
          {action.id === "new-session" ? (
            <PLACE_ICONS.new size={16} />
          ) : action.id === "new-agent" ? (
            <PLACE_ICONS.agents size={16} />
          ) : (
            <span className="font-medium text-aui-xs">?</span>
          )}
        </span>
        <span className="min-w-0 flex-1 truncate font-medium">{action.label}</span>
        {keys && (
          <kbd
            aria-hidden
            className="shrink-0 rounded-aui-sm border border-aui-border px-1.5 py-0.5 font-aui-sans text-aui-muted text-aui-xs"
          >
            {keysOf(keys)}
          </kbd>
        )}
      </>
    );
    return action.route ? (
      <a
        href={href(action.route)}
        className={shortRow}
        onClick={go(action.route)}
        {...option(`action:${action.id}`)}
      >
        {body}
      </a>
    ) : (
      <button
        type="button"
        data-action={action.id}
        aria-keyshortcuts={keys ? ariaKeys(keys) : undefined}
        className={shortRow}
        {...option(`action:${action.id}`)}
        onClick={() => {
          if (action.id === "shortcuts") onShortcuts?.();
        }}
      >
        {body}
      </button>
    );
  };
  const destinations = places.length > 0 && (
    <OptionGroup
      id="workspace-search-go-to"
      label={browse ? words.recent : words.goTo}
      className="pb-3"
    >
      {places.map((place) => {
        const Mark = placeIcon(place.id);
        return (
          <a
            key={place.id}
            href={href(place.route)}
            className={shortRow}
            onClick={go(place.route)}
            {...option(`place:${place.id}`)}
          >
            {Mark && (
              <span className={markBox}>
                <Mark size={16} />
              </span>
            )}
            <span className="min-w-0 flex-1 truncate font-medium">{place.label}</span>
          </a>
        );
      })}
    </OptionGroup>
  );
  return (
    <Modal open={open} title={words.title} onClose={onClose}>
      <div className="flex min-h-18 items-center gap-3 border-aui-border border-b px-5 py-4">
        <SearchIcon size={20} className="text-aui-muted" />
        <input
          ref={input}
          aria-label={words.search}
          aria-describedby="workspace-search-hint"
          role="combobox"
          aria-expanded={shown > 0}
          aria-controls={resultsId}
          aria-autocomplete="list"
          aria-activedescendant={first ? chosenRow : undefined}
          className="min-w-0 flex-1 bg-transparent py-1 text-aui-base text-aui-fg outline-none placeholder:text-aui-muted"
          type="search"
          placeholder={words.search}
          maxLength={200}
          value={query}
          onChange={(event) => setQuery(event.target.value)}
          onFocus={() => setTyping(true)}
          onBlur={() => setTyping(false)}
          onKeyDown={(event) => {
            enter(event);
            move(event, true);
          }}
        />
        <button
          type="button"
          aria-label={words.close}
          onClick={onClose}
          className="inline-flex size-9 pointer-coarse:size-11 shrink-0 items-center justify-center rounded-full text-aui-muted hover:bg-aui-hover focus-visible:outline-2 focus-visible:outline-aui-muted"
        >
          <XIcon size={18} />
        </button>
      </div>
      <div className="flex min-w-0 shrink-0 border-aui-border border-b px-4 py-3">
        <Segmented
          label={words.kinds}
          value={kind}
          options={kinds.map((id) => ({ id, label: kindLabel(id) }))}
          onChange={setKind}
        />
      </div>
      {/* The arrow keys move between the options inside, as they did between the results alone. */}
      {/* biome-ignore lint/a11y/noStaticElementInteractions: the keys are its links' and buttons', caught as they bubble */}
      {/* biome-ignore lint/a11y/noNoninteractiveElementInteractions: as above */}
      <div
        ref={results}
        onKeyDown={(event) => move(event)}
        className="aui-scroll min-h-0 flex-1 overflow-y-auto px-3 py-3"
        aria-busy={loading}
      >
        <div id={resultsId} role="listbox" aria-label={words.results}>
          {!browse && destinations}
          {actions.length > 0 && (
            <OptionGroup id="workspace-search-actions" label={words.actions} className="pb-3">
              {actions.map((action) => (
                <Fragment key={action.id}>{act(action)}</Fragment>
              ))}
            </OptionGroup>
          )}
          {browse && destinations}
          {!browse && (
            <OptionGroup id="workspace-search-records" label={typed ? words.results : words.recent}>
              {items.map((item) => {
                const route = destination(item);
                const Icon =
                  item.kind === "project"
                    ? ProjectIcon
                    : item.kind === "source"
                      ? LayersIcon
                      : item.kind === "file"
                        ? FileIcon
                        : MessageIcon;
                return (
                  <a
                    key={`${item.kind}:${item.id}`}
                    href={href(route)}
                    className="group flex min-h-16 min-w-0 items-start gap-3 rounded-aui px-3 py-3 hover:bg-aui-hover data-preselected:bg-aui-hover focus-visible:bg-aui-hover focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-aui-accent"
                    onClick={go(route)}
                    {...option(`item:${item.kind}:${item.id}`)}
                  >
                    <span className={`mt-0.5 ${markBox}`}>
                      {item.kind === "agent" ? (
                        <AgentMark name={item.id} size={18} />
                      ) : (
                        <Icon size={16} />
                      )}
                    </span>
                    <span className="min-w-0 flex-1">
                      <span className="block truncate text-aui-sm font-medium">
                        {item.kind === "project"
                          ? readableProject(
                              item.id,
                              [...projects, { name: item.id, title: item.title }],
                              workspaceName,
                              personalProject,
                            )
                          : item.title}
                      </span>
                      <span className="mt-0.5 flex flex-wrap gap-x-2 text-aui-xs text-aui-muted">
                        <span>{kindLabel(item.kind)}</span>
                        {item.project !== undefined && (
                          <span className="min-w-0 truncate">
                            {readableProject(
                              item.project,
                              projects,
                              workspaceName,
                              personalProject,
                            )}
                          </span>
                        )}
                        {item.source && <span className="min-w-0 truncate">{item.source}</span>}
                      </span>
                      {item.snippet && (
                        <span className="mt-1 block line-clamp-2 break-words text-aui-xs text-aui-muted">
                          {item.snippet}
                        </span>
                      )}
                    </span>
                  </a>
                );
              })}
            </OptionGroup>
          )}
        </div>
        <Problem message={problem} />
        <p
          role="status"
          aria-live="polite"
          className={
            loading || (!items.length && !problem && !nearby)
              ? "px-2 py-8 text-center text-aui-sm text-aui-muted"
              : "sr-only"
          }
        >
          {loading
            ? words.loading
            : !items.length && !problem && !nearby
              ? typed
                ? words.empty
                : words.hint
              : !problem
                ? words.resultCount(items.length + nearby)
                : ""}
        </p>
      </div>
      <footer className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-aui-border border-t px-5 py-3 text-aui-2xs text-aui-muted">
        <span id="workspace-search-hint">
          {words.hint}
          <span className="mt-1 block">{words.bounds}</span>
        </span>
        <span className="hidden sm:inline">↑ ↓ {words.keyboard}</span>
      </footer>
    </Modal>
  );
}
