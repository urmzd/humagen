import { useSyncExternalStore } from "react";
import { crew, crewListeners } from "./agentJobs.ts";

/** The system events each agent acts on, by agent, kept current (RFC 0021). */
export function useActsOn(): Readonly<Record<string, readonly string[]>> {
  return useSyncExternalStore(
    (listener) => {
      crewListeners.add(listener);
      return () => crewListeners.delete(listener);
    },
    () => crew.actsOn,
    () => crew.actsOn,
  );
}
