import { StrictMode, useEffect, useState } from "react";
import { createRoot } from "react-dom/client";
import "@humagen/renderweb/fonts.css";
import "./styles.css";
import type { Revision } from "./api.ts";
import { setEntryAgent } from "./branding.ts";
import { ThreadRoom } from "./Room.tsx";
import type { ConversationView } from "./route.ts";
import { sessionPage } from "./sessionAdapter.ts";
import {
  asks,
  fails,
  ME,
  projects,
  reset,
  SESSION,
  session,
  several,
  standIn,
} from "./sessionDemo.ts";
import { SessionInstructionsProposal } from "./sessionProposal.tsx";
import { button, PageChrome, setAgentHues } from "./ui.tsx";

/**
 * A session that several people and agents write in at once, drawn by the
 * console's own session view over a server kept in the page (sessionDemo.ts).
 * Open /session-gallery.html on the dev server. It calls nothing on the
 * platform and is not part of the built console.
 *
 * `?theme=dark`, `?panel=details`, and `?motion=reduce`, which answers the
 * page's own reduced-motion questions as a reader who asked for less would
 * have them answered. The style sheet's are the system's to answer.
 */
const params = new URLSearchParams(window.location.search);
document.documentElement.dataset.theme = params.get("theme") === "dark" ? "dark" : "light";
if (params.get("motion") === "reduce") {
  const real = window.matchMedia.bind(window);
  window.matchMedia = (query) =>
    query.includes("prefers-reduced-motion: reduce")
      ? ({
          ...real("all"),
          matches: true,
          media: query,
          addEventListener() {},
          removeEventListener() {},
        } as MediaQueryList)
      : real(query);
}
standIn();
setEntryAgent("humagen", "Humagen");
setAgentHues({ humagen: 12, scout: 202, reviewer: 48, scribe: 290 });

const agents = ["humagen", "scout", "reviewer", "scribe"].map(
  (name) =>
    ({
      spec: {
        name,
        description: `${name} for the demo`,
        model: "demo",
        provider: "demo",
        system_prompt: "",
      },
      rev: 1,
    }) as unknown as Revision,
);
const initial = sessionPage(session());
const log = () => document.querySelector<HTMLElement>('[data-docked] > [role="log"]');

function Demo() {
  const [view, setView] = useState<ConversationView>(
    params.get("panel") === "details" ? { panel: "details" } : {},
  );
  const [proposal, setProposal] = useState(params.get("proposal") !== null);
  // A phone's page draws its header in the app's bar, so the frame has one.
  const [narrow, setNarrow] = useState(() => window.innerWidth < 768);
  const [bar, setBar] = useState<HTMLDivElement | null>(null);
  useEffect(() => {
    const on = () => setNarrow(window.innerWidth < 768);
    window.addEventListener("resize", on);
    return () => window.removeEventListener("resize", on);
  }, []);
  useEffect(() => {
    Object.assign(window, { demo: { several, asks, fails, reset, log } });
  }, []);
  return (
    <div className="flex h-dvh flex-col overflow-hidden bg-aui-bg text-aui-fg">
      <nav
        aria-label="Demo"
        className="flex shrink-0 items-center gap-2 overflow-x-auto border-aui-border border-b md:flex-wrap px-3 py-1.5 text-aui-xs [&>*]:shrink-0"
      >
        <span className="text-aui-muted">Demo, invented data</span>
        <button type="button" className={button} onClick={() => log()?.scrollTo({ top: 60 })}>
          Read Older Messages
        </button>
        <button type="button" className={button} onClick={several}>
          Three Agents Answer
        </button>
        <button type="button" className={button} onClick={asks}>
          An Agent Asks
        </button>
        <button type="button" className={button} onClick={fails}>
          An Agent Fails
        </button>
        <button type="button" className={button} onClick={reset}>
          Start Over
        </button>
        <button type="button" className={button} onClick={() => setProposal(true)}>
          Session Instructions (Proposal)
        </button>
        <span className="text-aui-muted">
          Notes show as kept here: no record says which an answer received.
        </span>
      </nav>
      <div
        data-session-pane={view.panel === "details" || view.panel === "workspace" || undefined}
        className="humagen-shell flex min-h-0 flex-1 overflow-hidden"
      >
        <main
          data-side-conversation={!!view.panel || undefined}
          data-page="conversation"
          className="humagen-content flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden"
        >
          {narrow && (
            <div className="humagen-phone-bar" data-phone-bar data-layer="session-header">
              <div ref={setBar} data-phone-slot className="min-w-0 flex-1" />
            </div>
          )}
          <PageChrome.Provider value={{ bar: narrow ? bar : null, hubActions: null }}>
            <ThreadRoom
              id={SESSION}
              me={ME}
              initial={initial}
              tick={0}
              agents={agents}
              projects={projects}
              root={projects[0] ?? null}
              workspaceName="Acme"
              canRun
              view={view}
              onView={setView}
              onOpenChannel={() => {}}
              onChanged={() => {}}
            />
          </PageChrome.Provider>
        </main>
        <div id="humagen-inspector-dock" className="humagen-inspector-dock" />
      </div>
      {proposal && <SessionInstructionsProposal onClose={() => setProposal(false)} />}
    </div>
  );
}

const root = document.getElementById("root");
if (root)
  createRoot(root).render(
    <StrictMode>
      <Demo />
    </StrictMode>,
  );
