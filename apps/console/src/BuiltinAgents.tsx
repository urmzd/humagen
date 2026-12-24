import { defaultCopy } from "@humagen/components";
import { BotIcon } from "@humagen/renderweb";
import { type ReactNode, useEffect, useId, useState } from "react";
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
import { Pill, Reference, Tag } from "./cards.tsx";
import { href } from "./route.ts";
import { AgentMark, button, Confirm, Empty, Page, Problem, primary, SkeletonRows } from "./ui.tsx";

const words = defaultCopy.agentStore;

export interface BuiltinActions {
  /** agents:write: Add and Remove are offered. */
  canWrite: boolean;
  /** The agent being added or removed, by name, or ALL. */
  busy?: string;
  /** Adds one agent, or with none named every one that can be. */
  onAdd: (agent?: StoreAgent) => void;
  /** `force` removes one changed in the workspace too; the confirm said so. */
  onRemove: (agent: StoreAgent, force: boolean) => void;
}

/** What `busy` is while every agent is added. */
export const ALL = "*";

/**
 * Built-in: the platform's own agents in one list, by what each is for in a
 * workspace. Nothing here is in the workspace until someone adds it, and each
 * is added and removed by itself. Remove retires it after a confirm that says
 * its history stays, and Add brings it back. Whether the workspace has one is
 * what the server reads from its agents.
 */
export function BuiltinAgents({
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
  const actions: BuiltinActions = {
    canWrite,
    busy,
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
      lede={words.lede}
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
        <BuiltinList pkg={pkg} actions={actions} note={note} />
      )}
    </Page>
  );
}

/** The list itself, drawn from props alone: how many the workspace has, then each part's agents. */
export function BuiltinList({
  pkg,
  actions,
  note,
}: {
  pkg: StorePackage;
  actions: BuiltinActions;
  /** What the last Add or Remove did, such as "Added Writer." */
  note?: string;
}) {
  return (
    <div className="flex min-w-0 max-w-3xl flex-col gap-6">
      <output className="text-aui-muted text-aui-sm tabular-nums">
        {note || words.count(pkg.agents.filter((a) => a.installed).length, pkg.agents.length)}
      </output>
      {PARTS.map((part) => {
        const agents = partOf(pkg, part);
        return (
          agents.length > 0 && (
            <PartSection key={part} part={part}>
              {agents.map((agent) => (
                <AgentRow key={agent.name} agent={agent} pkg={pkg} actions={actions} />
              ))}
            </PartSection>
          )
        );
      })}
    </div>
  );
}

function PartSection({ part, children }: { part: Part; children: ReactNode }) {
  const id = useId();
  return (
    <section aria-labelledby={id} data-part={part} className="flex min-w-0 flex-col gap-2">
      <div className="flex flex-col gap-0.5">
        <h2 id={id} className="font-medium text-aui-base text-aui-fg">
          {words.parts[part].title}
        </h2>
        <p className="text-aui-muted text-aui-sm">{words.parts[part].hint}</p>
      </div>
      <ul className="flex flex-col divide-y divide-aui-border rounded-aui-lg border border-aui-border">
        {children}
      </ul>
    </section>
  );
}

/** One agent: its mark and name, what it does, what it runs on under a fold, and Add or Remove. */
function AgentRow({
  agent,
  pkg,
  actions,
}: {
  agent: StoreAgent;
  pkg: StorePackage;
  actions: BuiltinActions;
}) {
  const [removing, setRemoving] = useState(false);
  const shown = agentShown(agent.name);
  const working = actions.busy === agent.name;
  const name = <span className="font-medium text-aui-fg text-aui-sm">{shown}</span>;
  const brings = agent.installed ? [] : bringsWith(pkg, agent);
  return (
    <li data-agent={agent.name} className="flex min-w-0 flex-col gap-3 px-4 py-3">
      <div className="flex min-w-0 flex-wrap items-start justify-between gap-x-6 gap-y-3">
        <div className="flex min-w-0 flex-1 basis-72 items-start gap-3">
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
              <span className="text-aui-muted text-aui-xs">@{agent.name}</span>
              {agent.installed && agent.customized && <Pill>{words.changed}</Pill>}
              {agent.taken && <Pill tone="warn">{words.nameTaken}</Pill>}
              {!agent.installed && !agent.taken && agent.model_issue && (
                <Pill tone="warn">{words.noModel}</Pill>
              )}
            </div>
            <p className="max-w-[70ch] text-aui-muted text-aui-xs">{agent.description}</p>
            {agent.taken ? (
              <p className="text-aui-muted text-aui-xs">{words.taken}</p>
            ) : (
              !agent.installed &&
              agent.model_issue && <p className="text-aui-muted text-aui-xs">{agent.model_issue}</p>
            )}
            {brings.length > 0 && (
              <p className="text-aui-muted text-aui-xs">
                {words.brings(brings.map((a) => agentShown(a.name)))}
              </p>
            )}
            <Details agent={agent} />
          </div>
        </div>
        {actions.canWrite && !removing && (agent.installed || canAdd(agent)) && (
          <button
            type="button"
            className={!agent.installed && agent.part === "coordinator" ? primary : button}
            disabled={!!actions.busy}
            aria-label={agent.installed ? words.removeNamed(shown) : words.addNamed(shown)}
            onClick={() => (agent.installed ? setRemoving(true) : actions.onAdd(agent))}
          >
            {agent.installed
              ? working
                ? words.removing
                : words.remove
              : working
                ? words.adding
                : words.add}
          </button>
        )}
      </div>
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
    </li>
  );
}

/** What an agent runs on, may use and needs connected before its tools work, under a fold. */
function Details({ agent }: { agent: StoreAgent }) {
  const chain = agent.model
    ? words.modelChain([
        words.modelName(agent.provider, agent.model),
        ...agent.fallbacks.map((f) => words.modelName(f.provider, f.model)),
      ])
    : "";
  return (
    <details>
      <summary className="cursor-pointer text-aui-muted text-aui-xs">{words.details}</summary>
      <dl className="m-0 grid min-w-0 grid-cols-[minmax(4rem,auto)_minmax(0,1fr)] items-baseline gap-x-4 gap-y-1.5 pt-2 text-aui-xs">
        {chain && (
          <>
            <dt className="text-aui-muted">{words.runsOn}</dt>
            <dd className="m-0 text-aui-fg">{chain}</dd>
          </>
        )}
        <dt className="text-aui-muted">{words.tools}</dt>
        <dd className="m-0 break-words text-aui-fg">{agent.tools.join(", ") || words.noTools}</dd>
        {agent.connectors.length + agent.tool_servers.length > 0 && (
          <>
            <dt className="text-aui-muted">{words.needs}</dt>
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
          </>
        )}
      </dl>
    </details>
  );
}
