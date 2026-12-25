import { defaultCopy } from "@humagen/components";
import { BotIcon } from "@humagen/renderweb";
import { Drawer, DrawerFooter } from "@humagen/web";
import { type ReactNode, useEffect, useRef, useState } from "react";
import { agentShown } from "./branding.ts";
import {
  addBuiltins,
  bringsWith,
  builtinIn,
  canAdd,
  PARTS,
  type Part,
  partOf,
  readBuiltins,
  removeBuiltins,
  type StoreAgent,
  type StorePackage,
} from "./builtin.ts";
import { follow, goTo, Reference, Tag } from "./cards.tsx";
import { href } from "./route.ts";
import { StoreList, StoreRow } from "./StoreRow.tsx";
import { ToolPills } from "./ToolPills.tsx";
import {
  AgentMark,
  button,
  Confirm,
  Empty,
  Page,
  Problem,
  primary,
  Section,
  SkeletonRows,
} from "./ui.tsx";

const words = defaultCopy.agentStore;

export interface StoreActions {
  /** agents:write: Add and Remove are offered. */
  canWrite: boolean;
  /** The agent being added or removed, by name, or ALL. */
  busy?: string;
  /** Adds one agent, or with none named every one that can be. */
  onAdd: (agent?: StoreAgent) => void;
  /** `force` removes one changed in the workspace too; the confirm said so. */
  onRemove: (agent: StoreAgent, force: boolean) => void;
  /** Opens the page of an agent the workspace has. */
  onOpenAgent: (name: string) => void;
}

/** What `busy` is while every agent is added. */
export const ALL = "*";

/**
 * The Agent Store: agents ready to add, by what each is for in a workspace.
 * It is opened from Agents, as New Agent is, and has no tab of its own
 * (DES-197). Nothing here is in the workspace until someone adds it, and each
 * is added and removed by itself. Remove retires it after a confirm that says
 * its history stays, and Add brings it back. Whether the workspace has one is
 * what the server reads from its agents.
 */
export function AgentStore({
  canWrite,
  onChanged,
}: {
  /** agents:write: Add and Remove are offered. */
  canWrite: boolean;
  /** Called after an agent is added or removed, so the agent list is read again. */
  onChanged?: () => void;
}) {
  // Null is a server that has none.
  const [pkg, setPkg] = useState<StorePackage | null>();
  const [problem, setProblem] = useState("");
  const [busy, setBusy] = useState("");
  const [note, setNote] = useState("");
  const read = () => readBuiltins().then((all) => setPkg(builtinIn(all) ?? null));
  // biome-ignore lint/correctness/useExhaustiveDependencies: read as the page opens
  useEffect(() => {
    read().catch(() => setProblem(words.failed));
  }, []);
  const act = async (
    who: string,
    ask: (name: string) => Promise<{ package: StorePackage; said: string }>,
  ) => {
    if (!pkg || busy) return;
    setBusy(who);
    setProblem("");
    setNote("");
    try {
      const out = await ask(pkg.name);
      setPkg(out.package);
      setNote(out.said);
      onChanged?.();
    } catch (e) {
      setProblem(e instanceof Error ? e.message : String(e));
      // Someone may have changed an agent meanwhile: read them again.
      read().catch(() => {});
    } finally {
      setBusy("");
    }
  };
  const actions: StoreActions = {
    canWrite,
    busy,
    onOpenAgent: (name) => goTo(href({ page: "agent", name, tab: "home" })),
    onAdd: (agent) =>
      act(agent?.name ?? ALL, async (name) => {
        const out = await addBuiltins(name, agent && [agent.name]);
        return {
          package: out.package,
          said: out.added.length ? words.addedNote(out.added.map(agentShown)) : "",
        };
      }),
    onRemove: (agent, force) =>
      act(agent.name, async (name) => {
        const out = await removeBuiltins(name, [agent.name], force);
        return {
          package: out.package,
          said: out.retired.length ? words.removedNote(out.retired.map(agentShown)) : "",
        };
      }),
  };
  const missing = pkg?.agents.filter(canAdd).length ?? 0;
  return (
    <Page
      title={words.title}
      back={{ label: defaultCopy.navigation.agents, onClick: () => goTo(href({ page: "agents" })) }}
      actions={
        canWrite && missing > 1 ? (
          <button
            type="button"
            className={button}
            disabled={!!busy}
            onClick={() => actions.onAdd()}
          >
            {busy === ALL ? words.adding : words.addAll}
          </button>
        ) : undefined
      }
    >
      <Problem message={problem} />
      {pkg === undefined ? (
        !problem && <SkeletonRows count={5} height="4.5rem" />
      ) : pkg === null ? (
        <Empty title={words.empty} />
      ) : (
        <AgentStoreList pkg={pkg} actions={actions} note={note} />
      )}
    </Page>
  );
}

/** The list itself, drawn from props alone: how many the workspace has, then each part's agents. */
export function AgentStoreList({
  pkg,
  actions,
  note,
}: {
  pkg: StorePackage;
  actions: StoreActions;
  /** What the last Add or Remove did, such as "Added Writer." */
  note?: string;
}) {
  const [open, setOpen] = useState("");
  // The drawer returns focus to the row that opened it, which Add redraws.
  const list = useRef<HTMLDivElement>(null);
  const current = pkg.agents.find((a) => a.name === open);
  return (
    <div ref={list} className="flex min-w-0 flex-col gap-8">
      <output className="text-aui-muted text-aui-sm tabular-nums">
        {note || words.count(pkg.agents.filter((a) => a.installed).length, pkg.agents.length)}
      </output>
      {PARTS.map((part) => {
        const agents = partOf(pkg, part);
        return (
          agents.length > 0 && (
            <PartSection key={part} part={part}>
              {agents.map((agent) => (
                <AgentRow
                  key={agent.name}
                  agent={agent}
                  pkg={pkg}
                  actions={actions}
                  current={open === agent.name}
                  onOpen={() => setOpen(agent.name)}
                />
              ))}
            </PartSection>
          )
        );
      })}
      <Drawer
        open={!!current}
        title={current ? agentShown(current.name) : words.title}
        onClose={() => setOpen("")}
        returnFocus={() =>
          list.current?.querySelector<HTMLElement>(`[data-store-item="${open}"] button`)
        }
      >
        {current && <Details agent={current} pkg={pkg} actions={actions} />}
      </Drawer>
    </div>
  );
}

function PartSection({ part, children }: { part: Part; children: ReactNode }) {
  return (
    <div data-part={part} className="@container min-w-0">
      <Section title={words.parts[part].title} hint={words.parts[part].hint}>
        <StoreList label={words.parts[part].title}>{children}</StoreList>
      </Section>
    </div>
  );
}

/** One agent as a store's row: what it does and what comes with it. The rest is in its details. */
function AgentRow({
  agent,
  pkg,
  actions,
  current,
  onOpen,
}: {
  agent: StoreAgent;
  pkg: StorePackage;
  actions: StoreActions;
  current: boolean;
  onOpen: () => void;
}) {
  const [removing, setRemoving] = useState(false);
  const shown = agentShown(agent.name);
  const busy = !!actions.busy;
  return (
    <StoreRow
      id={agent.name}
      name={shown}
      // An agent has its color once the workspace has it; until then, a plain bot.
      mark={
        agent.installed ? (
          <AgentMark name={agent.name} size={18} />
        ) : (
          <BotIcon size={16} aria-hidden className="text-aui-muted" />
        )
      }
      note={agent.description}
      facts={agent.installed ? agent.customized && words.changed : heldBack(agent, pkg)}
      status={
        agent.installed && actions.busy === agent.name
          ? { text: words.removing, tone: "neutral" }
          : standing(agent)
      }
      add={
        actions.canWrite && canAdd(agent)
          ? {
              label: actions.busy === agent.name ? words.adding : words.add,
              name: words.addNamed(shown),
              disabled: busy,
              primary: agent.part === "coordinator",
              onAdd: () => actions.onAdd(agent),
            }
          : undefined
      }
      menu={
        agent.installed && !removing
          ? [
              { label: words.openAgent, onSelect: () => actions.onOpenAgent(agent.name) },
              ...(actions.canWrite
                ? [
                    {
                      label: words.remove,
                      onSelect: () => setRemoving(true),
                      destructive: true,
                      disabled: busy,
                    },
                  ]
                : []),
            ]
          : []
      }
      current={current}
      onOpen={onOpen}
    >
      {removing && (
        <Confirm
          question={words.removeQuestion(shown, agent.customized)}
          action={words.remove}
          onConfirm={() => {
            setRemoving(false);
            actions.onRemove(agent, agent.customized);
          }}
          onKeep={() => setRemoving(false)}
        />
      )}
    </StoreRow>
  );
}

/** Where an agent stands, in the one status its row has. */
function standing(agent: StoreAgent) {
  if (agent.installed) return { text: words.added, tone: "ok" as const };
  if (agent.taken) return { text: words.nameTaken, tone: "warn" as const };
  if (agent.model_issue) return { text: words.noModel, tone: "warn" as const };
  return undefined;
}

/** Why it cannot be added, or else what is added with it. */
function heldBack(agent: StoreAgent, pkg: StorePackage): string | undefined {
  if (agent.taken) return words.taken;
  if (agent.model_issue) return agent.model_issue;
  const brings = bringsWith(pkg, agent);
  return brings.length > 0 ? words.brings(brings.map((a) => agentShown(a.name))) : undefined;
}

/**
 * All an agent is, in the drawer its row opens: what it does, its handle, the
 * models it runs on, every tool it may use and what it needs connected. They
 * are written out there, never behind another control (DES-196).
 */
function Details({
  agent,
  pkg,
  actions,
}: {
  agent: StoreAgent;
  pkg: StorePackage;
  actions: StoreActions;
}) {
  const chain = agent.model
    ? words.modelChain([
        words.modelName(agent.provider, agent.model),
        ...agent.fallbacks.map((f) => words.modelName(f.provider, f.model)),
      ])
    : "";
  const held = agent.taken ? words.taken : agent.installed ? undefined : agent.model_issue;
  const brings = pkg.agents.filter((a) => agent.access.spawn?.includes(a.name));
  const page = href({ page: "agent", name: agent.name, tab: "home" });
  const term = "text-aui-muted text-aui-xs";
  return (
    // One column, so the footer stays on the drawer's bottom edge.
    <div className="flex min-w-0 flex-col gap-5">
      <p className="text-aui-fg text-aui-sm">{agent.description}</p>
      {held && <p className="text-aui-muted text-aui-sm">{held}</p>}
      <dl className="m-0 flex min-w-0 flex-col gap-4 text-aui-sm [&>div]:flex [&>div]:flex-col [&>div]:gap-1">
        <div>
          <dt className={term}>{words.handle}</dt>
          <dd className="m-0 text-aui-fg">@{agent.name}</dd>
        </div>
        {chain && (
          <div>
            <dt className={term}>{words.runsOn}</dt>
            <dd className="m-0 text-aui-fg">{chain}</dd>
          </div>
        )}
        {agent.part !== "coordinator" && brings.length > 0 && (
          <div>
            <dt className={term}>{words.comesWith}</dt>
            <dd className="m-0 flex min-w-0 flex-wrap items-center gap-1.5">
              {brings.map((a) => (
                <Tag
                  key={a.name}
                  icon={a.installed ? <AgentMark name={a.name} size={12} /> : <BotIcon size={12} />}
                >
                  {agentShown(a.name)}
                </Tag>
              ))}
            </dd>
          </div>
        )}
        {agent.connectors.length + agent.tool_servers.length > 0 && (
          <div>
            <dt className={term}>{words.needs}</dt>
            <dd className="m-0 flex min-w-0 flex-wrap items-center gap-1.5">
              {agent.connectors.map((surface) => (
                <Reference
                  key={surface}
                  kind={surface === "github" || surface === "slack" ? surface : undefined}
                  label={words.connector(surface)}
                  href={agent.installed ? href({ page: "connections" }) : undefined}
                />
              ))}
              {agent.tool_servers.map((server) => (
                <Tag key={server}>{words.toolServer(server)}</Tag>
              ))}
            </dd>
          </div>
        )}
      </dl>
      {agent.tools.length > 0 ? (
        <ToolPills tools={agent.tools} effects={agent.tool_effects} />
      ) : (
        <Empty inline title={words.noTools} />
      )}
      {agent.installed ? (
        <DrawerFooter>
          <a
            href={page}
            className={button}
            onClick={(e) => follow(e, () => actions.onOpenAgent(agent.name))}
          >
            {words.openAgent}
          </a>
        </DrawerFooter>
      ) : (
        actions.canWrite &&
        canAdd(agent) && (
          <DrawerFooter>
            <button
              type="button"
              className={primary}
              disabled={!!actions.busy}
              onClick={() => actions.onAdd(agent)}
            >
              {actions.busy === agent.name ? words.adding : words.add}
            </button>
          </DrawerFooter>
        )
      )}
    </div>
  );
}
