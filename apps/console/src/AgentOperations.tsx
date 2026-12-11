import { defaultCopy } from "@humagen/components";
import { useEffect, useState } from "react";
import { type AgentControl, api } from "./api.ts";
import { follow } from "./cards.tsx";
import { MessageTime } from "./MessageTime.tsx";
import { href } from "./route.ts";
import { button, Problem } from "./ui.tsx";

const words = defaultCopy.agentOperations;
/** Current operational state comes from the bounded, read-confined roster. */
export function AgentOperations({
  name,
  revision,
  canReadRuns,
  canWrite,
  onRun,
}: {
  name: string;
  revision: number;
  canReadRuns: boolean;
  canWrite: boolean;
  onRun: (id: string) => void;
}) {
  const [control, setControl] = useState<AgentControl>();
  const draft = control?.pause_reason === "setup";
  const [staleSkills, setStaleSkills] = useState(false);
  const [problem, setProblem] = useState("");
  const [refresh, setRefresh] = useState(0);
  useEffect(() => {
    let live = true;
    const read = () =>
      api
        .agentRoster([name])
        .then((result) => {
          if (live) {
            setControl(result[name]);
            setProblem("");
          }
        })
        .catch(() => {
          if (live) setProblem(words.failed);
        });
    const skills = () =>
      api
        .agentSkillDefaults(name)
        .then((bindings) => {
          if (live) setStaleSkills(bindings.version > 0 && bindings.agent_revision !== revision);
        })
        .catch(() => {});
    void read();
    void skills();
    const timer = setInterval(() => {
      void read();
      void skills();
    }, 5000);
    return () => {
      live = false;
      clearInterval(timer);
    };
  }, [name, revision, canWrite, refresh]);
  const needsReview = control?.needs_skill_review === true || staleSkills;
  return (
    <section aria-label={words.title} className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center gap-3 text-aui-sm">
        <output>{control ? words.states[control.state ?? "ready"] : words.loading}</output>
        {control?.manager_name && <span>{words.manager(control.manager_name)}</span>}
        {control?.last_run_at && <MessageTime at={control.last_run_at} />}
      </div>
      {needsReview && (
        <p role="status" className="text-aui-sm text-aui-warn">
          {words.skillsReview}{" "}
          <a className="underline" href={href({ page: "agent", name, tab: "skills" })}>
            {words.reviewSkills}
          </a>
        </p>
      )}
      <Problem message={problem} />
      {problem && (
        <button
          type="button"
          className={`${button} self-start`}
          onClick={() => setRefresh((value) => value + 1)}
        >
          {defaultCopy.retry}
        </button>
      )}
      <nav aria-label={words.title} className="flex flex-wrap gap-2">
        {control?.last_run && canReadRuns && (
          <button type="button" className={button} onClick={() => onRun(control.last_run!)}>
            {words.lastRun}
          </button>
        )}
        {/* The agent network, at this agent's handoffs: its one way in. */}
        {canReadRuns && (
          <a
            className={button}
            href={href({ page: "agent-network", agent: name })}
            onClick={(event) => follow(event)}
          >
            {words.handoffs}
          </a>
        )}
        {draft && (
          <a className={button} href={href({ page: "agent-setup", name })}>
            {defaultCopy.agentSetup.resume}
          </a>
        )}
      </nav>
    </section>
  );
}
