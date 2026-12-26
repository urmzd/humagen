import { defaultCopy } from "@humagen/components";
import { titled } from "./branding.ts";
import type { StoreAgent } from "./builtin.ts";
import { Reference, Tag } from "./cards.tsx";

const { toolEffects, toolNames } = defaultCopy.agentSetup;

type Effect = StoreAgent["tool_effects"][string];
const EFFECTS = Object.keys(toolEffects) as Effect[];

/** The connections whose tools carry their name first: github_read_file. */
const CONNECTORS = ["github", "slack"] as const;

/** A tool as a pill: what it does in words, with the mark of the connection it acts through. */
export function ToolPill({ name }: { name: string }) {
  const kind = CONNECTORS.find((c) => name.startsWith(`${c}_`));
  const own = (toolNames as Record<string, string>)[name];
  const rest = kind
    ? name.slice(kind.length + 1)
    : name.replace(/^mcp(:|__)/, "").replace(/:/g, " ");
  const label = own ?? titled(rest);
  return kind ? (
    <Reference kind={kind} label={label} title={name} />
  ) : (
    <span className="flex min-w-0" title={name}>
      <Tag>{label}</Tag>
    </span>
  );
}

function Pills({ tools }: { tools: string[] }) {
  return (
    <ul className="m-0 flex min-w-0 list-none flex-wrap gap-1.5 p-0">
      {tools.map((name) => (
        <li key={name} className="flex min-w-0 max-w-full">
          <ToolPill name={name} />
        </li>
      ))}
    </ul>
  );
}

/**
 * The one way the console lists tools (DES-198): pills in words, never a run of
 * raw names. With `effects`, what the platform says each tool does, they are
 * grouped by it, safest first, so what an agent could break stands apart from
 * what it can only read.
 */
export function ToolPills({
  tools,
  effects,
}: {
  tools: string[];
  effects?: StoreAgent["tool_effects"];
}) {
  if (!effects) return <Pills tools={tools} />;
  return (
    <div className="flex min-w-0 flex-col gap-4">
      {EFFECTS.map((effect) => {
        const group = tools.filter((name) => (effects[name] ?? "write") === effect);
        if (group.length === 0) return null;
        const { title, hint } = toolEffects[effect];
        return (
          <section key={effect} aria-label={title} data-tool-effect={effect}>
            <h3 className="mb-1.5 flex min-w-0 flex-wrap items-baseline gap-x-2 text-aui-xs">
              <span
                className={`font-medium ${effect === "destructive" ? "text-aui-bad" : "text-aui-fg"}`}
              >
                {title}
              </span>
              <span className="font-normal text-aui-muted">{hint}</span>
            </h3>
            <Pills tools={group} />
          </section>
        );
      })}
    </div>
  );
}
