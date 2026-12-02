import { defaultCopy } from "@humagen/components/copy";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import type { Branding } from "./api.ts";
import { brandCopy } from "./branding.ts";
import { takeConsentReturn } from "./consentReturn.ts";
import { browserUpdates, noUpdates } from "./pwa.ts";
import { installViewport } from "./viewport.ts";
import "@humagen/render-web/fonts.css";
import "./styles.css";

/**
 * The workspace's branding, read before the console's modules load, so its
 * words are in place for text a module reads once as it loads, as well as
 * for every page. Signed out, or unreachable, it is null and App reads it
 * after sign-in.
 */
async function preload(): Promise<Branding | null> {
  try {
    const res = await fetch("/api/branding", { credentials: "same-origin" });
    return res.ok ? ((await res.json()) as Branding) : null;
  } catch {
    return null;
  }
}

async function start() {
  // A consent's return leaves the address before anything else reads it.
  takeConsentReturn(window);
  installViewport(window);
  const root = document.getElementById("root");
  if (!root) throw new Error("missing #root");
  const branding = await preload();
  if (branding) brandCopy(defaultCopy, branding);
  const { App } = await import("./App.tsx");
  const { UpdatePrompt } = await import("./UpdatePrompt.tsx");
  const { api } = await import("./api.ts");
  const { MentionContext, SourceContext } = await import("@humagen/render-web");
  const { MentionLink } = await import("./ui.tsx");
  // A name an agent wrote as `@name` in its answer. The link leaves a name
  // that is no agent's as the text it was.
  const mention = (name: string) => <MentionLink name={name} shown />;
  // The installed app's worker, in a build only: the dev server's modules change by the second.
  const updates = import.meta.env.PROD ? browserUpdates() : noUpdates;
  createRoot(root).render(
    <StrictMode>
      {/* A review's evidence reads the lines it cites through the API. */}
      <SourceContext.Provider value={api.githubSource}>
        <MentionContext.Provider value={mention}>
          <App preloaded={branding} />
        </MentionContext.Provider>
      </SourceContext.Provider>
      <UpdatePrompt updates={updates} />
    </StrictMode>,
  );
  // What this tab measures of itself, told to the server (vitals.ts).
  void import("./vitals.ts").then((m) => m.startVitals());
}

void start();
