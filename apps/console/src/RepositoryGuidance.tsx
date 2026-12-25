import type { ContextLoaded } from "../../../packages/client/src/generated/types.ts";
import type { MessageTrace, TraceNode } from "./api.ts";

export type RunGuidance = ContextLoaded & Pick<TraceNode, "run" | "agent" | "started_at">;

/** The trace contains only runs the viewer can read. */
export function guidanceOf(trace: MessageTrace): RunGuidance[] {
  const guidance: RunGuidance[] = [];
  const visit = (node: TraceNode) => {
    if (node.repository_context) {
      guidance.push({
        ...node.repository_context,
        run: node.run,
        agent: node.agent,
        started_at: node.started_at,
      });
    }
    node.children?.forEach(visit);
  };
  trace.nodes.forEach(visit);
  return guidance;
}
