import { type ReactNode, StrictMode, useState } from "react";
import { createRoot } from "react-dom/client";
import "@humagen/renderweb/fonts.css";
import "./styles.css";
import { defaultCopy } from "@humagen/components";
import { AgentStoreList, type StoreActions } from "./AgentStore.tsx";
import { agentShown } from "./branding.ts";
import { builtinPackage, having } from "./builtin.fixtures.ts";
import { bringsWith, type StoreAgent, type StorePackage } from "./builtin.ts";
import { Problem, Segmented, SkeletonRows, setAgentHues } from "./ui.tsx";

/**
 * Every state of the Agent Store, drawn from props alone. Open
 * /builtin-gallery.html on the dev server; add `?story=<id>` for one story on
 * its own. It calls nothing on the platform and is not part of the built
 * console.
 */
const words = defaultCopy.agentStore;
// The page calls nothing, so the hues the server would give are given here.
setAgentHues(
  Object.fromEntries(builtinPackage().agents.map((a, i) => [a.name, (25 + i * 58) % 360])),
);

/** The list with its agents kept in the page: Add and Remove change it, as the server would. */
function Listed({ start, canWrite = true }: { start: StorePackage; canWrite?: boolean }) {
  const [pkg, setPkg] = useState(start);
  const [note, setNote] = useState("");
  const actions: StoreActions = {
    canWrite,
    onAdd: (agent?: StoreAgent) => {
      const names = agent && [agent, ...bringsWith(pkg, agent)].map((a) => a.name);
      setPkg(having(pkg, names));
      setNote(names ? words.addedNote(names.map(agentShown)) : "");
    },
    onRemove: (agent) => {
      setPkg(having(pkg, [], { [agent.name]: { installed: false, customized: false } }));
      setNote(words.removedNote([agentShown(agent.name)]));
    },
    onOpenAgent: () => {},
  };
  return <AgentStoreList pkg={pkg} actions={actions} note={note} />;
}

const started = ["humagen", "approver", "housekeeper"];

const stories: { id: string; title: string; body: () => ReactNode }[] = [
  {
    id: "none",
    title: "A workspace that has added none",
    body: () => <Listed start={builtinPackage()} />,
  },
  {
    id: "started",
    title: "The coordinator and the recommended agents, one changed in the workspace",
    body: () => (
      <Listed start={having(builtinPackage(), started, { housekeeper: { customized: true } })} />
    ),
  },
  {
    id: "held-back",
    title: "A name taken by the workspace, and an agent no model can run",
    body: () => (
      <Listed
        start={having(builtinPackage(), started, {
          writer: { taken: true },
          coder: { model_issue: "No configured model can use tools.", model: "", provider: "" },
        })}
      />
    ),
  },
  {
    id: "read-only",
    title: "Without agents:write: no Add or Remove",
    body: () => <Listed start={having(builtinPackage(), started)} canWrite={false} />,
  },
  {
    id: "loading",
    title: "Loading",
    body: () => <SkeletonRows count={5} height="4.5rem" />,
  },
  {
    id: "failed",
    title: "Failed",
    body: () => <Problem message={words.failed} />,
  },
];

function Gallery() {
  const query = new URLSearchParams(window.location.search);
  const only = query.get("story");
  const [theme, setTheme] = useState<"dark" | "light">(
    query.get("theme") === "light" ? "light" : "dark",
  );
  document.documentElement.dataset.theme = theme;
  const shown = only ? stories.filter((s) => s.id === only) : stories;
  return (
    <main className="flex max-w-[68rem] flex-col gap-12 px-4 py-8 md:px-10">
      <header className="flex flex-wrap items-end justify-between gap-4">
        <h1 className="humagen-display font-semibold text-[1.875rem] text-aui-fg leading-[1.15]">
          {words.title}
        </h1>
        <Segmented
          label="Theme"
          value={theme}
          options={[
            { id: "dark", label: "Dark" },
            { id: "light", label: "Light" },
          ]}
          onChange={setTheme}
        />
      </header>
      {shown.map((story) => (
        <section key={story.id} id={story.id} data-story={story.id} className="flex flex-col gap-4">
          <h2 className="text-aui-muted text-aui-xs uppercase tracking-wide">{story.title}</h2>
          {story.body()}
        </section>
      ))}
    </main>
  );
}

const root = document.getElementById("root");
if (root)
  createRoot(root).render(
    <StrictMode>
      <Gallery />
    </StrictMode>,
  );
