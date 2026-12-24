import { Button } from "@humagen/renderweb/ui/button";
import { Textarea } from "@humagen/renderweb/ui/textarea";
import { Modal } from "@humagen/web";
import { useState } from "react";
import { Pill } from "./cards.tsx";

/**
 * What instructions of a session's own could look like. It is a drawing for the
 * session gallery and nothing more: Humagen has no such field, no route and no
 * layer for it, and what is typed here goes nowhere.
 */
export function SessionInstructionsProposal({ onClose }: { onClose: () => void }) {
  const [text, setText] = useState("Answer in French. Quote every number with its source.");
  const facts: [string, string][] = [
    ["Applies to", "Every agent that answers in this session, from the next message on."],
    ["Order", "After the workspace’s and the project’s. An agent’s own instructions win."],
    ["Cannot change", "Approvals, limits, access, or Humagen’s own rules."],
    ["Who may change it", "People who may post here. Everyone who reads the session sees it."],
    ["Is not", "Memory. A note is something to know, and no agent has to follow it."],
  ];
  return (
    <Modal title="Session instructions, a proposal" onClose={onClose} compact>
      <div className="flex flex-col gap-4 overflow-y-auto p-5">
        <h2 className="flex items-center gap-2 font-medium text-aui-base">
          Session instructions <Pill tone="warn">Proposal</Pill>
        </h2>
        <p className="text-aui-muted text-aui-sm">
          Humagen has no session instructions today. Nothing here is saved.
        </p>
        <Textarea
          aria-label="Session instructions"
          rows={3}
          maxLength={2000}
          value={text}
          onChange={(event) => setText(event.target.value)}
        />
        <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-1.5 text-aui-xs">
          {facts.map(([name, value]) => (
            <div key={name} className="contents">
              <dt className="text-aui-muted">{name}</dt>
              <dd>{value}</dd>
            </div>
          ))}
        </dl>
        <div className="flex justify-end">
          <Button variant="outline" size="sm" onClick={onClose}>
            Close
          </Button>
        </div>
      </div>
    </Modal>
  );
}
