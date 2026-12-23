import { defaultCopy } from "@humagen/components";
import { emptyTurn } from "@humagen/core";
import { ShimmerVerb, WebSurface } from "@humagen/renderweb";
import { AgentMessage, AgentNameContext, Thread as ThreadList } from "@humagen/web";
import type { ReactNode } from "react";
import type { ThreadMessage } from "./api.ts";
import { agentShown, workspaceCoordinator } from "./branding.ts";
import { deriveTitle } from "./conversationList.ts";
import { MessageView } from "./Room.tsx";
import { AgentMark, AgentTint, Page } from "./ui.tsx";

/**
 * A session from the moment its first message is sent, before the server has
 * answered that it exists: the message, and the agent at work on it, drawn
 * by the session's own parts in the session's own places. The session takes
 * over from it with nothing moving (DES-179). Nothing here can be pressed:
 * there is no session yet to press it in.
 */
export function StartingRoom({
  text,
  files,
  agent,
  me,
  dock,
}: {
  text: string;
  files?: { name: string; media_type?: string }[];
  /** Who answers, where that is known before the server says. */
  agent?: string;
  me: string;
  /** The composer's place, held while there is nowhere to post to. */
  dock: ReactNode;
}) {
  const message: ThreadMessage = {
    id: "starting",
    thread: "",
    by: me,
    name: me,
    text,
    mentions: [],
    via: "console",
    at: new Date().toISOString(),
    attachments: files?.map((f) => ({
      name: f.name,
      media_type: f.media_type ?? "",
      unread: f.name,
    })),
  };
  return (
    <section aria-label="Conversation" aria-busy="true" className="flex min-h-0 min-w-0 flex-1">
      <Page layout="conversation" title={deriveTitle(text)}>
        <AgentNameContext.Provider value={agentShown}>
          <WebSurface className="humagen-under-bar flex min-h-0 flex-1 flex-col">
            <ThreadList
              className="w-full flex-1"
              column="mx-auto w-full max-w-4xl px-4"
              busy
              label="Thread"
              footer={dock}
            >
              <div inert className="contents">
                <MessageView m={message} mine focused={false} />
              </div>
              <div
                role="status"
                aria-label={defaultCopy.status.working}
                className="flex flex-col gap-2"
              >
                {agent ? (
                  <AgentTint name={agent}>
                    <AgentMessage
                      coordinator={agent === workspaceCoordinator()}
                      DelegateMark={AgentMark}
                      disclaimer={false}
                      activity={false}
                      turn={{ ...emptyTurn("starting", { name: agent }), status: "working" }}
                      capabilities={{ regenerate: false }}
                    />
                  </AgentTint>
                ) : (
                  <p data-aui="turn-starting" className="text-aui-muted text-aui-sm">
                    <ShimmerVerb>{defaultCopy.status.working}</ShimmerVerb>
                  </p>
                )}
              </div>
            </ThreadList>
          </WebSurface>
        </AgentNameContext.Provider>
      </Page>
    </section>
  );
}
