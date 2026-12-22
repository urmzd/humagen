import { defaultCopy } from "@humagen/components";
import { BotIcon, PlusIcon } from "@humagen/renderweb";
import type { ReactNode } from "react";
import { useState } from "react";
import type { StoreAgent, StorePackage } from "./api.ts";
import { agentShown } from "./branding.ts";
import { follow, ItemCard, itemGrid, Pill, Reference, Tag } from "./cards.tsx";
import { href } from "./route.ts";
import { AgentMark, button, Confirm, Empty, primary, SearchField, Segmented } from "./ui.tsx";

/**
 * The Store as a shop of cards and a package's own page, drawn from props
 * alone. Every item is a package of agents, and its kind says what installing
 * it adds: one agent, or a team of agents that are installed together. A card
 * answers "what is this and do I have it": its kind, what it does, what it
 * needs, its state, and one control, + to install or - to remove. What each
 * agent is granted is on the package's page, said once where the agents share
 * it.
 */
const words = defaultCopy.agentStore;

export interface StoreActions {
  /** agents:write: Install and Remove are offered. */
  canWrite: boolean;
  /** The package being installed or removed, by name. */
  busy?: string;
  onInstall: (pkg: StorePackage) => void;
  /** `force` retires agents changed in the workspace too; the confirm named them. */
  onRemove: (pkg: StorePackage, force: boolean) => void;
}

/** What an item is: one agent, or a team of agents installed together. */
export type StoreKind = "agent" | "team";
/** The kind filter's value: every kind, or one. */
export type StoreKindFilter = StoreKind | "all";
const KINDS: StoreKind[] = ["agent", "team"];

export const kindOf = (pkg: StorePackage): StoreKind => (pkg.agents.length > 1 ? "team" : "agent");

/**
 * Whether a package matches what a person typed: every word is in its title,
 * what it does, its name, or one of its agents' names or descriptions.
 */
export function storeMatches(pkg: StorePackage, query: string): boolean {
  const said = query.trim().toLowerCase().split(/\s+/).filter(Boolean);
  if (said.length === 0) return true;
  const text = [
    pkg.title,
    pkg.description,
    pkg.name,
    ...pkg.agents.flatMap((a) => [a.name, agentShown(a.name), a.description]),
  ]
    .join("\n")
    .toLowerCase();
  return said.every((word) => text.includes(word));
}

const customizedIn = (pkg: StorePackage) =>
  pkg.agents.filter((a) => a.installed && a.customized).map((a) => a.name);
const takenIn = (pkg: StorePackage) => pkg.agents.filter((a) => a.taken).map((a) => a.name);
const partial = (pkg: StorePackage) => pkg.installed && pkg.missing.length > 0;
const unique = (all: string[]) => [...new Set(all)].sort();

/** One state for a package, or none: a package not installed has no pill. */
function packageStatus(pkg: StorePackage): ReactNode {
  if (partial(pkg))
    return (
      <Pill>{words.some(pkg.agents.filter((a) => a.installed).length, pkg.agents.length)}</Pill>
    );
  if (pkg.installed) return <Pill tone="ok">{words.installed}</Pill>;
  if (takenIn(pkg).length > 0) return <Pill tone="warn">{words.nameTaken}</Pill>;
  return undefined;
}

/** An item's mark: a bot, in a quiet box. Its kind tag says one agent or a team. */
function KindMark() {
  return (
    <span
      aria-hidden
      className="flex size-6 items-center justify-center rounded-aui-sm border border-aui-border text-aui-muted"
    >
      <BotIcon size={14} />
    </span>
  );
}

/** The minus of + and -, drawn as the icon set draws its plus. */
function MinusIcon() {
  return (
    <svg
      aria-hidden="true"
      focusable="false"
      width={16}
      height={16}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={2}
      strokeLinecap="round"
      className="shrink-0"
    >
      <path d="M5 12h14" />
    </svg>
  );
}

/**
 * What a package's agents need connected before their tools work. Once it is
 * installed, a connection leads to Connections, where it is set up.
 */
function Needs({ pkg }: { pkg: StorePackage }) {
  const connectors = unique(pkg.agents.flatMap((a) => a.connectors));
  const servers = unique(pkg.agents.flatMap((a) => a.tool_servers));
  return (
    <>
      {connectors.map((surface) => (
        <Reference
          key={surface}
          kind={surface === "github" || surface === "slack" ? surface : undefined}
          label={words.connector(surface)}
          href={pkg.installed ? href({ page: "connections" }) : undefined}
        />
      ))}
      {servers.map((name) => (
        <Tag key={name}>{words.toolServer(name)}</Tag>
      ))}
    </>
  );
}

/**
 * + to install and - to remove, the same on a card and on a package's page.
 * A package the workspace has part of offers + to add the rest; its page offers -
 * too (`both`). Remove asks first, saying their history stays.
 */
function PackageControls({
  pkg,
  actions,
  filled,
  both,
}: {
  pkg: StorePackage;
  actions: StoreActions;
  /** On a package's page, + is its one filled button. */
  filled?: boolean;
  /** Offer - beside + to restore, as a package's page does. */
  both?: boolean;
}) {
  const [removing, setRemoving] = useState(false);
  if (!actions.canWrite) return null;
  const working = actions.busy === pkg.name;
  const customized = customizedIn(pkg);
  if (removing)
    return (
      <Confirm
        question={words.removeQuestion(pkg.title, customized)}
        action={words.remove}
        onConfirm={() => {
          setRemoving(false);
          actions.onRemove(pkg, customized.length > 0);
        }}
        onKeep={() => setRemoving(false)}
      />
    );
  const restore = partial(pkg);
  const add = restore ? words.restore : words.install;
  return (
    <>
      {(!pkg.installed || restore) && (
        <button
          type="button"
          className={filled && !pkg.installed ? primary : button}
          disabled={working || takenIn(pkg).length > 0}
          aria-label={`${add} ${pkg.title}`}
          onClick={() => actions.onInstall(pkg)}
        >
          <PlusIcon size={16} />
          {working ? words.installing : add}
        </button>
      )}
      {pkg.installed && (!restore || both) && (
        <button
          type="button"
          className={button}
          disabled={working}
          aria-label={`${words.remove} ${pkg.title}`}
          onClick={() => setRemoving(true)}
        >
          <MinusIcon />
          {working ? words.removing : words.remove}
        </button>
      )}
    </>
  );
}

/**
 * Search and the kind filter, at the right of the Store's title. The filter
 * names only the kinds the Store has, and is left out when it has one.
 */
export function StoreFilters({
  packages,
  query,
  kind,
  onQuery,
  onKind,
}: {
  packages: StorePackage[];
  query: string;
  kind: StoreKindFilter;
  onQuery: (next: string) => void;
  onKind: (next: StoreKindFilter) => void;
}) {
  if (packages.length === 0) return null;
  const present = KINDS.filter((k) => packages.some((p) => kindOf(p) === k));
  return (
    // On a phone the search takes the row's width beside the filter.
    <div className="flex w-full min-w-0 flex-wrap items-center gap-2 sm:w-auto sm:justify-end">
      <SearchField
        label={words.search}
        placeholder={words.searchAmong(packages.length)}
        className="min-w-0 flex-1 basis-40 sm:w-72 sm:flex-none sm:basis-auto"
        value={query}
        onChange={onQuery}
      />
      {present.length > 1 && (
        <Segmented<StoreKindFilter>
          label={words.kindFilter}
          value={present.includes(kind as StoreKind) ? kind : "all"}
          options={[
            { id: "all", label: words.kinds.all },
            ...present.map((k) => ({ id: k, label: words.kinds[k] })),
          ]}
          onChange={onKind}
        />
      )}
    </div>
  );
}

/** The catalog's first read: cards of the size the catalog draws, so nothing moves. */
export function StoreSkeleton() {
  return (
    <output data-testid="skeleton" className={`aui-skeleton-delay ${itemGrid}`}>
      <span className="sr-only">Loading</span>
      {["a", "b", "c"].map((k) => (
        <span key={k} aria-hidden className="aui-skeleton block h-40 rounded-aui-lg" />
      ))}
    </output>
  );
}

/**
 * The catalog: one card per package, in the grid every entity's cards use.
 * Nothing in the Store and nothing matching a search are told apart: the
 * second offers Show All, which clears the search and the kind.
 */
export function StoreCatalog({
  packages,
  actions,
  onOpen,
  query = "",
  kind = "all",
  onShowAll,
}: {
  packages: StorePackage[];
  actions: StoreActions;
  onOpen: (pkg: StorePackage) => void;
  query?: string;
  kind?: StoreKindFilter;
  onShowAll?: () => void;
}) {
  if (packages.length === 0)
    return (
      <Empty title={words.empty}>
        Agent packages available to this workspace will appear here.
      </Empty>
    );
  const kinds = new Set(packages.map(kindOf));
  const narrowed = kind !== "all" && kinds.size > 1 && kinds.has(kind) ? kind : undefined;
  const shown = packages.filter(
    (p) => (!narrowed || kindOf(p) === narrowed) && storeMatches(p, query),
  );
  if (shown.length === 0)
    return (
      <div className="flex flex-col items-start gap-4 py-10">
        <output className="humagen-display font-medium text-aui-fg text-aui-lg">
          {words.noMatch(query.trim())}
        </output>
        {onShowAll && (
          <button type="button" className={button} onClick={onShowAll}>
            {words.showAll}
          </button>
        )}
      </div>
    );
  return (
    <ul className={itemGrid} aria-label={words.title}>
      {shown.map((pkg) => (
        <li key={pkg.name} className="min-w-0" data-kind={kindOf(pkg)}>
          <ItemCard
            href={href({ page: "agent-store", package: pkg.name })}
            onOpen={() => onOpen(pkg)}
            mark={<KindMark />}
            title={pkg.title}
            status={packageStatus(pkg)}
            description={pkg.description}
            facts={
              <>
                <Tag>{words.kindTag(pkg.agents.length)}</Tag>
                <Needs pkg={pkg} />
              </>
            }
            actions={actions.canWrite ? <PackageControls pkg={pkg} actions={actions} /> : undefined}
          />
        </li>
      ))}
    </ul>
  );
}

const chainOf = (a: StoreAgent) =>
  words.modelChain([
    words.modelName(a.provider, a.model),
    ...a.fallbacks.map((f) => words.modelName(f.provider, f.model)),
  ]);

/** The value every agent shares, or undefined when they differ. */
function shared(agents: StoreAgent[], of: (a: StoreAgent) => string): string | undefined {
  const first = agents[0] ? of(agents[0]) : undefined;
  return agents.length > 1 && agents.every((a) => of(a) === first) ? first : undefined;
}

const toolLine = (a: StoreAgent) => a.tools.join(", ");

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <>
      <dt className="text-aui-xs text-aui-muted">{label}</dt>
      <dd className="m-0 flex min-w-0 flex-wrap items-center gap-1.5 text-aui-fg text-aui-xs">
        {children}
      </dd>
    </>
  );
}

/**
 * One agent on a package's page: its mark, name and what it does, then only
 * what the package's summary did not already say for every agent. The agents
 * it hands work to are listed under it, indented.
 */
function AgentRow({
  agent,
  pkg,
  sharedChain,
  sharedTools,
  seen,
}: {
  agent: StoreAgent;
  pkg: StorePackage;
  sharedChain?: string;
  sharedTools?: string;
  /** The agents above this one, so a cycle of calls is drawn once. */
  seen: string[];
}) {
  const called = (agent.access.spawn ?? [])
    .filter((name) => !seen.includes(name))
    .map((name) => pkg.agents.find((a) => a.name === name))
    .filter((a): a is StoreAgent => !!a);
  const name = <span className="font-medium text-aui-fg text-aui-sm">@{agent.name}</span>;
  return (
    <li data-agent={agent.name} className="flex min-w-0 flex-col gap-3">
      <div className="flex min-w-0 items-start gap-3">
        <span className="flex h-5 shrink-0 items-center">
          {/* An agent has its color once the workspace has it; until then, a plain bot. */}
          {agent.installed ? (
            <AgentMark name={agent.name} size={18} />
          ) : (
            <BotIcon size={16} aria-hidden className="text-aui-muted" />
          )}
        </span>
        <div className="flex min-w-0 flex-1 flex-col gap-1">
          <div className="flex min-w-0 flex-wrap items-center gap-2">
            {agent.installed ? (
              <a
                href={href({ page: "agent", name: agent.name, tab: "prompt" })}
                className="rounded-aui hover:underline focus-visible:outline-2 focus-visible:outline-aui-accent"
              >
                {name}
              </a>
            ) : (
              name
            )}
            {agent.installed && agent.customized && <Pill>{words.changed}</Pill>}
            {agent.taken && <Pill tone="warn">{words.nameTaken}</Pill>}
          </div>
          <p className="max-w-[70ch] text-aui-muted text-aui-xs">{agent.description}</p>
          {!sharedChain && <p className="text-aui-muted text-aui-xs">{chainOf(agent)}</p>}
          {!sharedTools && agent.tools.length > 0 && (
            <p className="font-mono text-aui-2xs text-aui-muted">{toolLine(agent)}</p>
          )}
        </div>
      </div>
      {called.length > 0 && (
        <ul
          aria-label={words.callsNamed(called.map((a) => a.name))}
          className="ml-[9px] flex min-w-0 flex-col gap-3 border-aui-border border-l pl-5"
        >
          {called.map((a) => (
            <AgentRow
              key={a.name}
              agent={a}
              pkg={pkg}
              sharedChain={sharedChain}
              sharedTools={sharedTools}
              seen={[...seen, agent.name]}
            />
          ))}
        </ul>
      )}
    </li>
  );
}

/**
 * A package's page: what it does, Install, what it needs and runs on (once,
 * where every agent shares it), then its agents in the order work flows.
 */
export function StorePackageDetail({
  pkg,
  actions,
  onBack,
  note,
}: {
  pkg: StorePackage;
  actions: StoreActions;
  onBack: () => void;
  /** What the last install or removal did, such as "Added code-reviewer." */
  note?: string;
}) {
  const sharedChain = shared(pkg.agents, chainOf);
  const sharedTools = shared(pkg.agents, toolLine);
  const calledByAnother = new Set(pkg.agents.flatMap((a) => a.access.spawn ?? []));
  const roots = pkg.agents.filter((a) => !calledByAnother.has(a.name));
  const taken = takenIn(pkg);
  const customized = customizedIn(pkg);
  const needs = pkg.agents.some((a) => a.connectors.length + a.tool_servers.length > 0);
  return (
    <article className="flex min-w-0 max-w-[52rem] flex-col gap-6">
      <nav aria-label={words.title} className="text-aui-muted text-aui-xs">
        <a
          href={href({ page: "agent-store" })}
          onClick={(event) => follow(event, onBack)}
          className="rounded-aui hover:text-aui-fg hover:underline focus-visible:outline-2 focus-visible:outline-aui-accent"
        >
          {words.title}
        </a>
        <span aria-hidden> / </span>
        <span aria-current="page">{pkg.title}</span>
      </nav>
      <header className="flex min-w-0 flex-wrap items-start justify-between gap-x-6 gap-y-3">
        <div className="flex min-w-0 max-w-[62ch] flex-1 basis-80 flex-col gap-2">
          <div className="flex items-center gap-2">
            <h2 className="humagen-display font-semibold text-aui-fg text-aui-lg">{pkg.title}</h2>
            {packageStatus(pkg)}
          </div>
          <p className="text-aui-muted text-aui-sm">{pkg.description}</p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <PackageControls pkg={pkg} actions={actions} filled both />
        </div>
      </header>
      {(partial(pkg) || taken.length > 0 || customized.length > 0 || note) && (
        <div className="flex flex-col gap-1 text-aui-muted text-aui-xs">
          {partial(pkg) && <p>{words.missing(pkg.missing)}</p>}
          {taken.length > 0 && <p>{words.taken(taken)}</p>}
          {customized.length > 0 && <p>{words.customized(customized)}</p>}
          {note && <output className="block">{note}</output>}
        </div>
      )}
      <dl className="m-0 grid min-w-0 grid-cols-[minmax(5rem,auto)_minmax(0,1fr)] items-baseline gap-x-6 gap-y-2 border-aui-border border-y py-4">
        {needs && (
          <Fact label={words.needs}>
            <Needs pkg={pkg} />
          </Fact>
        )}
        {sharedChain && <Fact label={words.runsOn}>{sharedChain}</Fact>}
        {sharedTools && (
          <Fact label={words.everyAgentTools}>
            <span className="font-mono text-aui-2xs text-aui-muted">{sharedTools}</span>
          </Fact>
        )}
        <Fact label={words.version("").trim()}>
          <span className="font-mono text-aui-2xs text-aui-muted">
            {pkg.version.replace(/^sha256:/, "").slice(0, 7)}
          </span>
        </Fact>
      </dl>
      <section className="flex min-w-0 flex-col gap-4">
        <h3 className="font-medium text-aui-fg text-aui-sm">
          {words.agents}{" "}
          <span className="font-normal text-aui-muted tabular-nums">{pkg.agents.length}</span>
        </h3>
        <ul aria-label={words.uses} className="flex min-w-0 flex-col gap-4">
          {roots.map((a) => (
            <AgentRow
              key={a.name}
              agent={a}
              pkg={pkg}
              sharedChain={sharedChain}
              sharedTools={sharedTools}
              seen={[]}
            />
          ))}
        </ul>
      </section>
    </article>
  );
}
