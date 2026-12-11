import { approvalTitle, defaultCopy } from "@humagen/components";
import { ChevronRightIcon } from "@humagen/renderweb";
import { agentShown } from "./branding.ts";
import { follow } from "./cards.tsx";
import { href } from "./route.ts";
import type { AgentSessionSummary } from "./sessionCenter.ts";
import { AgentMark } from "./ui.tsx";
export default function HomeDecisions({ waiting }: { waiting: AgentSessionSummary[] }) {
  return (
    <section
      aria-label={defaultCopy.supervision.needsYou}
      className="mx-4 mb-3 flex flex-col gap-1"
    >
      <a
        className="flex min-h-8 items-center gap-1 text-aui-muted text-aui-xs hover:text-aui-fg"
        href={href({ page: "sessions", status: "needs" })}
        onClick={(event) => follow(event)}
      >
        {defaultCopy.supervision.needsYou}
        <ChevronRightIcon size={13} />
      </a>
      {waiting.map(({ id, agent, conversation: t, title }) => (
        <a
          key={id}
          href={href({ page: "conversation", id })}
          onClick={(event) => follow(event)}
          className="flex min-h-10 items-center gap-3 rounded-aui px-2 text-aui-sm hover:bg-aui-hover pointer-coarse:min-h-11"
        >
          <span title={agentShown(agent)}>
            <AgentMark name={agent} size={20} state="waiting" />
          </span>
          <span className="min-w-0 flex-1 line-clamp-2">
            {(t.waiting_kind === "approval" && t.waiting_for
              ? approvalTitle({
                  tool: t.waiting_for,
                  summary: `Approve ${t.waiting_for.replaceAll("_", " ")}`,
                })
              : t.waiting_for) ||
              title ||
              agentShown(agent)}
          </span>
          <ChevronRightIcon size={14} className="shrink-0 text-aui-muted" />
        </a>
      ))}
    </section>
  );
}
