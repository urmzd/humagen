import { defaultCopy } from "@humagen/components";
import { useState } from "react";
import { api, type Note } from "./api.ts";
import { MemoryAsk } from "./MemoryAsk.tsx";
import { type MemoryAccess, MemoryDocument } from "./MemoryDocument.tsx";
import { AgentMemorySettings } from "./MemorySettings.tsx";
import { Empty } from "./ui.tsx";

/** An agent's workspace-wide notes, through its routes. */
export function agentMemoryAccess(name: string): MemoryAccess {
  return {
    add: (text, kind) => api.addMemory(name, text, kind ? { kind } : {}),
    edit: (n, text) => api.editMemory(name, n.id, { text, kind: n.kind }),
    remove: (n) => api.removeMemory(name, n.id),
    approve: (n) => api.approveMemory(name, [n.id]),
  };
}

/**
 * An agent's memory: its notes as one document, its settings, and the bar to
 * ask it or ask it to change, pinned at the bottom of the section. The bar is
 * offered to someone who may change the notes, while the workspace has a
 * memory agent to answer.
 */
export function AgentMemory({
  name,
  notes,
  canWrite,
  onChanged,
}: {
  name: string;
  notes: Note[];
  canWrite: boolean;
  /** Read the notes again after a change. */
  onChanged: () => void;
}) {
  const [writer, setWriter] = useState<string | null>(null);
  return (
    <div className="flex flex-col gap-8">
      <MemoryDocument
        notes={notes}
        canWrite={canWrite}
        access={agentMemoryAccess(name)}
        onChanged={onChanged}
      />
      <AgentMemorySettings
        name={name}
        canWrite={canWrite}
        onDeleted={onChanged}
        onWriter={setWriter}
      />
      {canWrite && writer !== null && (
        // Pinned to the bottom of the page's scroll while the section is on screen.
        // Solid behind the bar, with a short fade above it, so the notes pass under it cleanly.
        <div
          data-layer="memory-ask"
          className="sticky bottom-0 z-10 -mx-1 bg-aui-bg px-1 pt-2 pb-4 before:pointer-events-none before:absolute before:inset-x-0 before:-top-6 before:h-6 before:bg-linear-to-t before:from-aui-bg before:to-transparent"
        >
          {writer ? (
            <MemoryAsk
              ask={(text, signal) => api.askMemory(name, text, signal)}
              onAnswered={onChanged}
            />
          ) : (
            <Empty inline title={defaultCopy.memoryKeeping.ask.noAgent} />
          )}
        </div>
      )}
    </div>
  );
}
