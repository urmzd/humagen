import type { ResponseTool } from "@humagen/core";
import {
  ChevronRightIcon,
  GitHubIcon,
  ListChecksIcon,
  PanelLeftOpenIcon,
  PencilIcon,
  SettingsIcon,
  SlackIcon,
} from "@humagen/renderweb";
import { type ReactNode, useRef, useState } from "react";
import { AgentsTrial } from "./AgentsTrial.tsx";
import { AgentMark } from "./ui.tsx";
import "./workspaceTrial.css";

const pages = {
  home: "New session",
  inbox: "Notifications",
  reply: "Release update",
  review: "Review PR #815",
  active: "Check open pull requests",
  settings: "Settings",
};
type Page = keyof typeof pages;
const findings =
  "Two checks need attention. Six attempts lacked a verified decision. Policy blocked two more.";
const draft =
  "The review is complete. We need a verified decision and a permissions check before retrying.";
const review: ResponseTool = {
  type: "tool",
  id: "review",
  name: "agent",
  agent: "quill",
  title: "Review the pull request",
  depth: 1,
  status: "done",
  elapsedMs: 38000,
  input: { brief: "Check the review history for repeated failures." },
  content: [
    {
      type: "tool",
      kind: "tool",
      name: "github",
      id: "read",
      title: "Read GitHub checks",
      input: {},
      depth: 2,
      status: "done",
      elapsedMs: 720,
      result: { text: "8 unsuccessful attempts across 2 checks.", sources: [], isError: false },
      content: [],
    },
  ],
  kind: "agent",
  result: { text: findings, sources: [], isError: false },
};
const failures = ["No verified decision", "Blocked by policy"] as const;
const attempts = [0, 0, 1, 0, 0, 1, 0, 0];
function Turn({ ask, children }: { ask: string; children: ReactNode }) {
  return (
    <div className="wt-turn">
      <div className="wt-ask">{ask}</div>
      <strong className="wt-line">
        <AgentMark name="humagen" size={22} />
        Humagen
      </strong>
      {children}
    </div>
  );
}

function Preferences() {
  const [tab, select] = useState("Agents");
  return (
    <>
      <h1>Settings</h1>
      <div className="wt-line">
        {["Agents", "Permissions", "Integrations"].map((t) => (
          <button key={t} type="button" aria-pressed={tab === t} onClick={() => select(t)}>
            {t}
          </button>
        ))}
      </div>
      <div className="wt-group">
        {tab === "Agents" && (
          <>
            <div className="wt-line">
              <AgentMark name="humagen" size={24} />
              Humagen <small>Coordinator</small>
            </div>
            <div className="wt-line">
              <AgentMark name="quill" size={24} />
              Quill <small>Pull request reviews</small>
            </div>
          </>
        )}
        {tab === "Permissions" && (
          <>
            <p>
              Read GitHub checks <small>Allowed</small>
            </p>
            <p>
              Reply in Slack <small>Ask every time</small>
            </p>
          </>
        )}
        {tab === "Integrations" && (
          <>
            <p className="wt-line">
              <GitHubIcon size={18} />
              GitHub <small>urmzd/humagen</small>
            </p>
            <p className="wt-line">
              <SlackIcon size={18} />
              Slack <small>#engineering</small>
            </p>
          </>
        )}
      </div>
    </>
  );
}

// Deliberately local. No message, approval or integration mutation leaves this gallery.
export function WorkspaceTrial({ children }: { children: ReactNode }) {
  const [page, setPage] = useState<Page>("reply");
  const [decision, decide] = useState<"Approved" | "Declined" | null>(null);
  const [read, markRead] = useState(false);
  const [text, write] = useState("");
  const [saved, save] = useState("");
  const menu = useRef<HTMLDialogElement>(null);
  function go(next: Page) {
    menu.current?.close();
    setPage(next);
  }
  function link(to: Page, icon: ReactNode, count?: number) {
    return (
      <button type="button" aria-current={page === to ? "page" : undefined} onClick={() => go(to)}>
        {icon}
        {pages[to]}
        {count ? <small>{count}</small> : null}
      </button>
    );
  }
  const slack = <SlackIcon size={16} />;
  const github = <GitHubIcon size={16} />;
  const nav = (
    <nav aria-label="Workspace">
      <strong className="wt-line">
        <AgentMark name="humagen" size={23} />
        Humagen <small>Preview</small>
      </strong>
      {link("home", <PencilIcon size={16} />)}
      {link("inbox", <ListChecksIcon size={16} />, read ? 0 : 1)}
      {!decision && (
        <>
          <h2>Needs you</h2>
          {link("reply", slack, 1)}
        </>
      )}
      <h2>Active</h2>
      {link("active", <AgentMark name="pulse" size={17} state="calling" />)}
      <h2>Recent</h2>
      {decision && link("reply", slack)}
      {link("review", github)}
      <div className="mt-auto pt-5">{link("settings", <SettingsIcon size={16} />)}</div>
    </nav>
  );
  return (
    <div className="wt">
      <aside>{nav}</aside>
      <dialog ref={menu} closedby="any" aria-label="Sessions">
        {nav}
        <button
          className="wt-close"
          type="button"
          aria-label="Close menu"
          onClick={() => menu.current?.close()}
        >
          ×
        </button>
      </dialog>
      <section>
        <header className="wt-line">
          <button type="button" aria-label="Open menu" onClick={() => menu.current?.showModal()}>
            <PanelLeftOpenIcon size={18} />
          </button>
          {pages[page]}
          <small>Local preview</small>
        </header>
        <div key={page} className="wt-scroll">
          {page === "active" ? (
            children
          ) : (
            <div className="wt-body">
              {page === "home" && (
                <div className="wt-home">
                  <h1>What can I help with?</h1>
                  <form
                    onSubmit={(e) => {
                      e.preventDefault();
                      save(text);
                      write("");
                    }}
                  >
                    <textarea
                      aria-label="New request"
                      value={text}
                      placeholder="Ask Humagen…"
                      onChange={(e) => write(e.target.value)}
                    />
                    <div className="wt-line">
                      <AgentMark name="humagen" size={18} />
                      Humagen
                      <button type="submit" disabled={!text.trim()} className="wt-primary ml-auto">
                        Save draft
                      </button>
                    </div>
                  </form>
                  {saved && <output>Saved in this preview · {saved}</output>}
                  {!decision && (
                    <>
                      <h2>Needs you</h2>
                      <button className="wt-row" type="button" onClick={() => go("reply")}>
                        {slack}Approve a reply in #engineering <ChevronRightIcon size={16} />
                      </button>
                    </>
                  )}
                </div>
              )}
              {page === "reply" && (
                <Turn ask="Can you check PR #815 and update the release thread?">
                  <div className="wt-line wt-source">{slack}#engineering · Release update</div>
                  <AgentsTrial row={review} cost="$0.04" />
                  <p>{findings}</p>
                  <button className="wt-row" type="button" onClick={() => go("review")}>
                    {github}PR #815 · 2 findings
                    <ChevronRightIcon size={16} />
                  </button>
                  <div className="wt-approval">
                    <strong className="wt-line">{slack}Reply in #engineering</strong>
                    <small>Thread · Release update</small>
                    <p>{draft}</p>
                    {decision ? (
                      <output>{decision} in preview. Nothing was sent.</output>
                    ) : (
                      <div className="wt-line">
                        <button
                          className="wt-primary"
                          type="button"
                          onClick={() => decide("Approved")}
                        >
                          Approve reply
                        </button>
                        <button type="button" onClick={() => decide("Declined")}>
                          Decline
                        </button>
                      </div>
                    )}
                  </div>
                </Turn>
              )}
              {page === "review" && (
                <Turn ask="Why did the review stop?">
                  <AgentsTrial row={review} cost="$0.04" />
                  <p>{findings}</p>
                  {failures.map((cause, i) => (
                    <AgentsTrial
                      key={cause}
                      row={{
                        ...review,
                        id: cause,
                        agent: i ? "atlas" : "scout",
                        status: "error",
                        elapsedMs: i ? 2600 : 4300,
                        title: cause,
                        input: { brief: "Verify the review decision for PR #815." },
                        content: [],
                        result: {
                          text: i
                            ? "The requested action is outside the reviewer’s permissions. Check the integration scope."
                            : "The reviewer could not confirm an approval. Request a new decision on GitHub.",
                          sources: [],
                          isError: true,
                        },
                      }}
                    />
                  ))}
                  <a
                    className="wt-row"
                    target="_blank"
                    rel="noreferrer"
                    href="https://github.com/urmzd/humagen/pull/815"
                  >
                    {github}PR #815 · 2 findings <small>Open GitHub ↗</small>
                  </a>
                </Turn>
              )}
              {page === "inbox" && (
                <>
                  <h1>Notifications</h1>
                  <div className="wt-group">
                    <strong className="wt-line">
                      {github}Review stopped · PR #815 <small>{read ? "Read" : "Unread"}</small>
                    </strong>
                    {failures.map((label, i) => (
                      <p key={label}>
                        {label} <small>{attempts.filter((a) => a === i).length} attempts</small>
                      </p>
                    ))}
                    <button
                      type="button"
                      className="wt-primary"
                      onClick={() => {
                        markRead(true);
                        go("review");
                      }}
                    >
                      Inspect failures
                    </button>
                  </div>
                </>
              )}
              {page === "settings" && <Preferences />}
            </div>
          )}
        </div>
      </section>
    </div>
  );
}
