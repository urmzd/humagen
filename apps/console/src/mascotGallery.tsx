import { Mascot, type MascotPersona, mascotPersonas } from "@humagen/web";
import { MarkAct, type MarkActName } from "@humagen/web/MarkAct";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import "@humagen/renderweb/fonts.css";
import "./styles.css";

/**
 * Humagen's mascots: each persona at each size a page draws one, still and at
 * work. Open /mascot-gallery.html on the dev server; add `?theme=light` for
 * the light theme. It calls nothing on the platform and is not part of the
 * built console.
 *
 * Under them, Humagen's own mark as four boxes with eyes, in each of its acts
 * (MarkAct). No page of the console shows an act yet: this is where they are
 * seen.
 */
const sizes = [12, 16, 20, 28, 40, 56, 96];
const looks: Record<MascotPersona, [string, string]> = {
  detective: ["Researcher", "oklch(0.62 0.14 40)"],
  writer: ["Writer", "oklch(0.7 0.13 190)"],
  engineer: ["Engineer", "oklch(0.68 0.15 135)"],
  scientist: ["Analyst", "oklch(0.66 0.15 300)"],
  inspector: ["QA Reviewer", "oklch(0.66 0.14 250)"],
  spy: ["Humagen", "oklch(0.64 0.19 25)"],
  plain: ["Helper", "oklch(0.72 0.13 85)"],
};
/** Each act of the mark: its name, and what it shows for someone who cannot see it. */
const acts: [MarkActName, string, string][] = [
  ["blink", "Blink", "They stand still and blink."],
  [
    "chase",
    "Chase",
    "They run round a ring after each other, each one larger than the one in front.",
  ],
  ["leapfrog", "Leapfrog", "One goes round the ring, round the outside of each neighbour in turn."],
  [
    "line",
    "Line and build",
    "They form a line, a wave goes along it, and they build the mark again.",
  ],
  ["spread", "Spread", "They pull in tight, burst apart to four sizes, and come home."],
  ["story", "The whole act", "They chase, form a line, build the mark, and spread."],
];
if (new URLSearchParams(location.search).get("theme") === "light")
  document.documentElement.dataset.theme = "light";

/** The mark as boxes: one cell per act, in the page's own black or white. */
function MarkActs() {
  return (
    <section data-testid="mark-acts">
      <h2 className="mt-10 mb-4 text-aui-muted text-aui-sm">The mark as boxes</h2>
      <div className="grid max-w-[60rem] grid-cols-[repeat(auto-fill,minmax(15rem,1fr))] gap-4">
        {acts.map(([act, name, shows]) => (
          <figure
            key={act}
            data-act={act}
            className="m-0 overflow-hidden rounded-aui-lg border border-[var(--humagen-rule)]"
          >
            <MarkAct
              act={act}
              label={`The Humagen mark as four boxes with eyes. ${shows}`}
              style={{ width: "100%" }}
            />
            <figcaption className="px-3 pb-3 text-aui-sm">{name}</figcaption>
          </figure>
        ))}
      </div>
    </section>
  );
}

function Gallery() {
  return (
    <main className="min-h-dvh bg-aui-bg p-8 text-aui-fg">
      <h1 className="mb-6 font-medium text-aui-lg">Humagen mascots</h1>
      {(["idle", "calling"] as const).map((state) => (
        <section key={state}>
          <h2 className="mt-8 mb-4 text-aui-muted text-aui-sm">
            {state === "idle" ? "At rest" : "At work"}
          </h2>
          <div className="flex flex-col gap-4">
            {mascotPersonas.map((persona) => (
              <div key={persona} className="flex items-center gap-6">
                <span className="w-24 text-aui-sm">{looks[persona][0]}</span>
                {sizes.map((size) => (
                  <Mascot
                    key={size}
                    persona={persona}
                    state={state}
                    size={size}
                    color={looks[persona][1]}
                  />
                ))}
              </div>
            ))}
          </div>
        </section>
      ))}
      <MarkActs />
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
