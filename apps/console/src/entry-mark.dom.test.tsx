import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";
import { afterEach, test } from "node:test";
import {
  AgentInitials,
  AgentOrb,
  configureEntryAgent,
  entryAgent,
  HUMAGEN_MARK_IDLE_MS,
  HumagenMark,
  markMotionOf,
  type OrbState,
} from "@humagen/web";
import { cleanup, render } from "@testing-library/react";
import { BrandMark } from "./BrandMark.tsx";
import { brandCopy, servedBranding, setEntryAgent } from "./branding.ts";
import { HomePage } from "./HomePage.tsx";
import { AgentMark, setAgentHues } from "./ui.tsx";

afterEach(() => {
  cleanup();
  configureEntryAgent();
  setEntryAgent("", "");
});

const STATES: OrbState[] = [
  "idle",
  "thinking",
  "searching",
  "calling",
  "delegating",
  "composing",
  "waiting",
  "done",
  "error",
  "stopped",
];
const markOf = (el: ParentNode) => el.querySelector("svg.hm-mark");
const motionOf = (el: ParentNode) => markOf(el)?.getAttribute("data-motion") ?? null;

test("each state has one motion: thinking grades, work hops, and the rest hold still; idle hops only when asked", () => {
  const want: Record<OrbState, string | undefined> = {
    idle: undefined,
    thinking: "thinking",
    searching: "working",
    calling: "working",
    delegating: "working",
    composing: "working",
    waiting: undefined,
    done: undefined,
    error: undefined,
    stopped: undefined,
  };
  for (const state of STATES) {
    assert.equal(markMotionOf(state), want[state], state);
    // Asking for the hop changes idle alone: a mark that waits or has ended never hops.
    assert.equal(markMotionOf(state, true), state === "idle" ? "idle" : want[state], state);
  }
});

test("the mark is the logo as drawn, and only a motion marks its squares to move", () => {
  const still = render(<HumagenMark size={26} />);
  const svg = markOf(still.container);
  assert.equal(svg?.getAttribute("viewBox"), "0 0 32 32");
  assert.equal(svg?.hasAttribute("data-motion"), false, "a still mark has no motion");
  const squares = [...(svg?.querySelectorAll("rect") ?? [])].map((r) =>
    ["class", "x", "y", "width", "height", "rx"].map((a) => r.getAttribute(a)).join(" "),
  );
  assert.deepEqual(squares, [
    "tl 5 5 9 9 2.5",
    "tr 18 5 9 9 2.5",
    "bl 5 18 9 9 2.5",
    "br 18 18 9 9 2.5",
  ]);
  still.unmount();

  const thinking = render(<HumagenMark size={28} motion="thinking" />);
  assert.equal(motionOf(thinking.container), "thinking");
  assert.equal(markOf(thinking.container)?.hasAttribute("data-small"), false);
  assert.equal(thinking.container.querySelectorAll("rect").length, 4);
  thinking.unmount();

  // At 24px and under, thinking moves in the narrower range.
  for (const size of [12, 24]) {
    const small = render(<HumagenMark size={size} motion="thinking" />);
    assert.equal(markOf(small.container)?.hasAttribute("data-small"), true, `${size}px`);
    small.unmount();
  }
  const hop = render(<HumagenMark size={12} motion="working" />);
  assert.equal(motionOf(hop.container), "working");
  assert.equal(markOf(hop.container)?.hasAttribute("data-small"), false);
});

test("a mark given no state is still, at every size, for the entry agent and for any agent", () => {
  setAgentHues({ humagen: 255, oncall: 83 });
  setEntryAgent("humagen", "Humagen");
  for (const size of [12, 14, 16, 18, 28, 48, 96]) {
    for (const name of ["humagen", "oncall"]) {
      const mark = render(<AgentMark name={name} size={size} />);
      assert.equal(motionOf(mark.container), null, `${name} ${size}px`);
      mark.unmount();
    }
    const face = render(<AgentInitials name="humagen" size={size} />);
    assert.ok(markOf(face.container), `${size}px: the product's mark`);
    assert.equal(motionOf(face.container), null, `${size}px`);
    assert.ok(!face.container.querySelector("[data-live]"), `${size}px`);
    face.unmount();
  }
  // The activity mark with the idle state, as a status line at rest gives it, is still too.
  const orb = render(<AgentOrb state="idle" size="xs" />);
  assert.equal(motionOf(orb.container), null);
  orb.unmount();
  // An explicit idle state is still as well: only `hop` asks for the hop.
  const idle = render(<AgentMark name="humagen" size={28} state="idle" />);
  assert.equal(motionOf(idle.container), null);
});

test("the idle hop is drawn only where it is asked for, and never for a mark that waits or has ended", () => {
  setAgentHues({ humagen: 255, oncall: 83 });
  setEntryAgent("humagen", "Humagen");
  for (const size of [12, 28, 96]) {
    const asked = render(<AgentMark name="humagen" size={size} hop />);
    assert.equal(motionOf(asked.container), "idle", `${size}px`);
    assert.ok(!asked.container.querySelector("[data-live]"), "idle is not work");
    asked.unmount();
  }
  const orb = render(<AgentOrb state="idle" size="xs" hop />);
  assert.equal(motionOf(orb.container), "idle");
  orb.unmount();
  // Work still shows as work, and waiting on a person and every outcome stay still.
  const thinking = render(<AgentMark name="humagen" size={96} state="thinking" hop />);
  assert.equal(motionOf(thinking.container), "thinking");
  thinking.unmount();
  for (const state of ["waiting", "done", "error", "stopped"] as const)
    for (const size of [12, 28, 96]) {
      const still = render(<AgentMark name="humagen" size={size} state={state} hop />);
      assert.equal(motionOf(still.container), null, `${state} ${size}px`);
      still.unmount();
    }
  // A mascot takes no hop from it: another agent's bot is drawn as it was.
  const bot = render(<AgentMark name="oncall" size={96} hop />);
  assert.ok(!markOf(bot.container));
  bot.unmount();
  // A workspace's own logo is still even where the hop is asked for.
  setEntryAgent("humagen", "Acme", { src: "/acme.svg" });
  const own = render(<AgentMark name="humagen" size={96} hop />);
  assert.ok(!markOf(own.container));
  assert.equal(own.container.querySelector("img")?.getAttribute("src"), "/acme.svg");
});

test("only Home's headline and the agent's own pages ask for the idle hop", () => {
  // The places allowed to move a mark at rest (DES-094). A new one is a decision, not a default.
  const dir = new URL(".", import.meta.url);
  const sources = readdirSync(dir).filter((f) => /\.tsx$/.test(f) && !/\.test\.tsx$/.test(f));
  const asking = (pattern: RegExp) =>
    sources.filter((f) => pattern.test(readFileSync(new URL(f, dir), "utf8"))).sort();
  // `hop` on a mark: the agent's home, its settings (Profile's name), and the gallery's sample.
  assert.deepEqual(asking(/<(AgentMark|AgentInitials|AgentOrb)\b[^>]*\shop(\s|\/|>)/), [
    "AgentHomeTab.tsx",
    "AgentSettings.tsx",
    "gallery.tsx",
  ]);
  // A motion on the workspace's mark: Home's headline alone.
  assert.deepEqual(asking(/<BrandMark\b[^>]*\smotion=/), ["HomePage.tsx"]);
  // The shared components ask for none.
  const shared = new URL("../../../packages/web/src/", import.meta.url);
  for (const f of readdirSync(shared).filter((n) => n.endsWith(".tsx")))
    assert.doesNotMatch(
      readFileSync(new URL(f, shared), "utf8"),
      /<(AgentInitials|AgentOrb)\b[^>]*\shop(\s|\/|>)/,
      f,
    );
});

test("Home's headline mark hops at rest and thinks while a send is under way, in the brand's own ink", () => {
  const home = (sending: boolean, branding = servedBranding()) =>
    render(
      <HomePage greeting="Good morning" branding={branding} sending={sending} canRun hasAgents>
        <p>composer</p>
      </HomePage>,
    );
  const rest = home(false);
  const mark = markOf(rest.container);
  assert.equal(mark?.getAttribute("data-motion"), "idle");
  // Above the question, on the composer's center line (DES-096).
  assert.equal(mark?.getAttribute("width"), "44", "its size is kept");
  // The brand's own black or white, never an agent's color.
  assert.match(mark?.parentElement?.className ?? "", /\btext-aui-fg\b/);
  assert.ok(!rest.container.querySelector("[data-accent], .aui-entry-mark, .aui-orb-mark"));
  rest.unmount();

  const sent = home(true);
  assert.equal(motionOf(sent.container), "thinking");
  assert.equal(markOf(sent.container)?.hasAttribute("data-small"), false, "the full range at 44px");
  sent.unmount();

  // A workspace with a logo of its own: its logo, still, at rest and while it sends.
  for (const sending of [false, true]) {
    const own = home(sending, { ...servedBranding("Acme"), logo: "/acme.svg" });
    assert.ok(!markOf(own.container), "never Humagen's squares");
    assert.equal(own.container.querySelector("img")?.getAttribute("src"), "/acme.svg");
    own.unmount();
  }
});

test("the workspace's mark is still everywhere else, and is the workspace's logo wherever it is drawn", () => {
  // The sidebar's mark, and any other, asks for no motion.
  const side = render(<BrandMark branding={servedBranding()} />);
  assert.equal(motionOf(side.container), null);
  assert.equal(markOf(side.container)?.getAttribute("width"), "26");
  side.unmount();
  // A place with no branding at hand draws what branding told every mark.
  const plain = render(<BrandMark size={16} />);
  assert.equal(markOf(plain.container)?.getAttribute("width"), "16");
  assert.equal(motionOf(plain.container), null);
  plain.unmount();
  setEntryAgent("humagen", "Acme", { src: "/acme.svg", dark: "/acme-dark.svg" });
  const own = render(<BrandMark size={16} />);
  assert.ok(!markOf(own.container), "never Humagen's squares for another brand");
  assert.deepEqual(
    [...own.container.querySelectorAll("img")].map((i) => [i.getAttribute("src"), i.style.height]),
    [
      ["/acme.svg", "16px"],
      ["/acme-dark.svg", "16px"],
    ],
  );
  own.unmount();
  // Not read yet: the place is kept empty.
  const unread = render(<BrandMark branding={null} />);
  assert.ok(!unread.container.querySelector("svg, img"));
});

test("the product's activity mark is Humagen's, moving by state, and takes no color from an outcome", () => {
  for (const state of STATES) {
    const { container, unmount } = render(<AgentOrb state={state} size="xs" />);
    const mark = container.querySelector(".aui-orb-mark");
    assert.ok(mark, state);
    assert.equal(motionOf(container), markMotionOf(state) ?? null, state);
    assert.equal(mark?.getAttribute("role"), "img");
    assert.ok(!container.querySelector(".aui-orb, .aui-orb-drawn, canvas"), `${state}: no orb`);
    // No tone and no color of its own: the style sheet's black or white.
    assert.equal(mark?.hasAttribute("data-tone"), false, state);
    assert.equal((mark as HTMLElement).style.color, "", state);
    unmount();
  }
  // Waiting on a person never animates, and the words still say the state.
  const waiting = render(<AgentOrb state="waiting" />);
  assert.equal(motionOf(waiting.container), null);
  assert.equal(
    waiting.container.querySelector(".aui-orb-mark")?.getAttribute("aria-label"),
    "Waiting for you",
  );
  waiting.unmount();
  // A failure is said in words, not in the mark's color.
  const failed = render(<AgentOrb state="error" />);
  assert.equal(
    failed.container.querySelector(".aui-orb-mark")?.getAttribute("aria-label"),
    "Failed",
  );
  assert.equal(motionOf(failed.container), null);
  failed.unmount();
  // The other variants are not the mark.
  const ring = render(<AgentOrb state="thinking" variant="ring" />);
  assert.ok(ring.container.querySelector(".aui-orb[data-variant=ring]"));
  assert.ok(!markOf(ring.container));
});

test("Humagen's mark is the theme's own black or white, never an agent's color or an outcome's", () => {
  const css = readFileSync(
    new URL("../../../packages/renderweb/src/theme.css", import.meta.url),
    "utf8",
  );
  const plain = css.replace(/\/\*[\s\S]*?\*\//g, "");
  const rules = (selector: string) =>
    [...plain.matchAll(/([^{}]+)\{([^{}]*)\}/g)]
      .filter(([, sel]) => (sel ?? "").split(",").some((part) => part.trim().startsWith(selector)))
      .map(([, sel, body]) => `${(sel ?? "").trim()} { ${(body ?? "").trim()} }`);
  // Both places that draw it take the foreground, and nothing else colors them.
  for (const selector of [".aui-orb-mark", ".aui-entry-mark"]) {
    const colored = rules(selector).filter((r) => /(^|[\s;{])color:/.test(r));
    assert.equal(colored.length, 1, `${selector}: ${colored.join(" | ")}`);
    assert.match(colored[0] ?? "", /color: var\(--aui-fg\);/, selector);
  }
  // No rule fills or colors the mark's own squares.
  for (const r of rules(".hm-mark")) assert.doesNotMatch(r, /(^|[\s;{])(color|fill):/, r);
  // The foreground is black on light and white on dark.
  assert.match(css, /--aui-fg: oklch\(0\.07 0 0\);/);
  assert.match(css, /--aui-fg: oklch\(1 0 0\);/);
});

test("a workspace with its own logo never shows Humagen's squares", () => {
  configureEntryAgent({ agent: "humagen", name: "Acme", logo: { src: "/acme.svg" } });
  for (const state of STATES) {
    const orb = render(<AgentOrb state={state} size="xs" />);
    assert.ok(!markOf(orb.container), `${state}: the orb is not Humagen's mark`);
    assert.ok(orb.container.querySelector(".aui-orb"), `${state}: the orb is drawn as before`);
    orb.unmount();
    const face = render(<AgentInitials name="humagen" state={state} size={28} />);
    assert.ok(!markOf(face.container), `${state}: the entry agent is not Humagen's mark`);
    const img = face.container.querySelector(".aui-entry-mark img");
    assert.equal(img?.getAttribute("src"), "/acme.svg", state);
    assert.ok(!face.container.querySelector(".aui-entry-mark[data-live]"), `${state}: still`);
    face.unmount();
  }
  // One logo per theme when the workspace gave a dark one.
  configureEntryAgent({
    agent: "humagen",
    name: "Acme",
    logo: { src: "/acme.svg", dark: "/acme-dark.svg" },
  });
  const both = render(<AgentInitials name="humagen" size={28} />);
  assert.deepEqual(
    [...both.container.querySelectorAll("img")].map((i) => i.getAttribute("src")),
    ["/acme.svg", "/acme-dark.svg"],
  );
});

test("the entry agent's face is Humagen's mark, moving as it thinks and works", () => {
  configureEntryAgent({ agent: "humagen", name: "Humagen" });
  for (const state of STATES) {
    const { container, unmount } = render(<AgentInitials name="humagen" state={state} size={28} />);
    assert.ok(container.querySelector(".aui-entry-mark"), state);
    assert.equal(motionOf(container), markMotionOf(state) ?? null, state);
    assert.ok(
      !container.querySelector(".aui-face, .aui-bot, .aui-initials, .aui-prop, .hm-mascot"),
      `${state}: no mascot, no initials, no prop`,
    );
    unmount();
  }
  // Drawn under the name people see, it is still the entry agent.
  for (const [name, lookOf] of [
    ["Humagen", undefined],
    ["Humagen", "humagen"],
  ] as const) {
    const shown = render(<AgentInitials name={name} lookOf={lookOf} state="thinking" />);
    assert.equal(motionOf(shown.container), "thinking");
    shown.unmount();
  }
});

test("an agent with a mascot of its own keeps it, and so does the entry agent that picked one", () => {
  configureEntryAgent({ agent: "humagen", name: "Humagen" });
  for (const name of ["lead", "billing", "humagen-writer"]) {
    const other = render(<AgentInitials name={name} state="thinking" size={28} />);
    assert.ok(!markOf(other.container), name);
    assert.ok(other.container.querySelector(".aui-face, .aui-bot, .aui-initials"), name);
    other.unmount();
  }
  const picked = render(
    <AgentInitials name="humagen" look={{ character: "detective" }} state="thinking" />,
  );
  assert.ok(!markOf(picked.container), "a picked character is drawn, not the mark");
  assert.ok(picked.container.querySelector(".aui-face, .aui-bot, .aui-initials"));
  picked.unmount();
  // A look with no character (a display name alone) is still the product's mark.
  const named = render(<AgentInitials name="humagen" look={{ label: "Desk" }} state="thinking" />);
  assert.equal(motionOf(named.container), "thinking");
});

test("with no entry agent named, no agent is drawn as the product's mark", () => {
  const { container } = render(<AgentInitials name="humagen" state="thinking" size={28} />);
  assert.ok(!markOf(container));
  assert.ok(container.querySelector(".aui-face, .aui-bot, .aui-initials"));
});

test("branding names the entry agent and the workspace's logo to every mark", () => {
  brandCopy({}, { ...servedBranding("Acme"), entry_agent: "front-desk" });
  assert.deepEqual(entryAgent(), { agent: "front-desk", name: "Acme", logo: undefined });
  brandCopy({}, { ...servedBranding("Acme"), logo: "/acme.svg", logo_dark: "/acme-dark.svg" });
  assert.deepEqual(entryAgent(), {
    agent: "humagen",
    name: "Acme",
    logo: { src: "/acme.svg", dark: "/acme-dark.svg" },
  });
  setEntryAgent("", "");
  assert.deepEqual(entryAgent(), { agent: "", name: "" });
});

test("an agent's mark: the entry agent is the product's mark at every size, and every other agent keeps its own", () => {
  setAgentHues({ humagen: 255, oncall: 83 });
  setEntryAgent("humagen", "Humagen");
  for (const size of [12, 14, 16, 18, 28, 48]) {
    const { container, unmount } = render(
      <AgentMark name="humagen" size={size} state="thinking" />,
    );
    assert.equal(motionOf(container), "thinking", `${size}px`);
    assert.equal(
      markOf(container)?.hasAttribute("data-small"),
      size <= 24,
      `${size}px: the narrower range at 24px and under`,
    );
    assert.ok(!container.querySelector(".aui-orb, .aui-orb-drawn"), `${size}px: no orb`);
    unmount();
  }
  // Another agent is its own face in its own color at every size, so agents are told apart.
  for (const size of [12, 14, 18])
    for (const state of ["idle", "calling", "error"] as const) {
      const small = render(<AgentMark name="oncall" size={size} state={state} />);
      assert.ok(!markOf(small.container), `${size}px ${state}: not Humagen's squares`);
      const face = small.container.querySelector(".aui-face");
      assert.ok(face, `${size}px ${state}: its face`);
      assert.equal(face.getAttribute("data-live"), state === "calling" ? "true" : null);
      assert.match(small.container.innerHTML, /--aui-accent-h:\s*83/, "in its own color");
      small.unmount();
    }
  // The activity mark for a named agent: the product's mark for the entry agent alone.
  const entry = render(<AgentOrb state="thinking" size="xs" agent="humagen" />);
  assert.equal(motionOf(entry.container), "thinking");
  entry.unmount();
  const other = render(<AgentOrb state="thinking" size="xs" agent="oncall" />);
  assert.ok(!markOf(other.container));
  assert.ok(other.container.querySelector(".aui-orb, .aui-orb-drawn"));
});

test("the motion is written once, and reduced motion stops it in every state", () => {
  const css = readFileSync(
    new URL("../../../packages/renderweb/src/theme.css", import.meta.url),
    "utf8",
  );
  for (const name of ["hm-mark-grade", "hm-mark-grade-small", "hm-mark-wave", "hm-mark-idle"])
    assert.equal(css.split(`@keyframes ${name} {`).length - 1, 1, name);
  assert.match(
    css,
    /@media \(prefers-reduced-motion: reduce\) \{\s*\.hm-mark rect \{\s*animation: none !important;/,
  );
  // Only a mark with a motion animates: a still mark matches no animation rule.
  for (const rule of css.match(/^\s*\.hm-mark[^{]*\{[^}]*animation(-name)?:[^}]*\}/gm) ?? []) {
    if (/animation: none/.test(rule)) continue;
    assert.match(rule, /\.hm-mark\[data-motion="(thinking|working|idle)"\]/, rule.trim());
  }
  // Idle is one loop: a wave in its first second and a half, then rest, once in HUMAGEN_MARK_IDLE_MS.
  assert.equal(HUMAGEN_MARK_IDLE_MS, 7_000);
  assert.match(
    css,
    /\.hm-mark\[data-motion="idle"\] rect \{[^}]*animation: hm-mark-idle 7s ease-in-out infinite/,
  );
  // Its squares go round in the working wave's order, 0.16 s apart, from the top left.
  for (const [square, delay] of [
    ["tr", "0.16s"],
    ["br", "0.32s"],
    ["bl", "0.48s"],
  ] as const)
    assert.match(
      css,
      new RegExp(
        `\\.hm-mark\\[data-motion\\]:not\\(\\[data-motion="thinking"\\]\\) \\.${square} \\{\\s*animation-delay: ${delay};`,
      ),
      square,
    );
  const frames = (name: string) => {
    const from = css.indexOf(`@keyframes ${name} {`);
    return css.slice(from, css.indexOf("\n  }\n", from));
  };
  // Nothing in it travels or squashes, and idle is far shallower than work, so it never reads as it.
  for (const name of ["hm-mark-wave", "hm-mark-idle"])
    assert.doesNotMatch(frames(name), /translate|scale\([^)]*,/, name);
  const depth = (name: string) =>
    1 - Math.min(...[...frames(name).matchAll(/scale\(([\d.]+)\)/g)].map((m) => Number(m[1])));
  assert.ok(depth("hm-mark-idle") * 2 < depth("hm-mark-wave"));
  assert.match(css, /\.hm-mark\[data-motion="thinking"\] rect \{\s*animation: hm-mark-grade 1\.6s/);
  assert.match(css, /\.hm-mark\[data-motion="working"\] rect \{[^}]*animation: hm-mark-wave 1\.6s/);
});
