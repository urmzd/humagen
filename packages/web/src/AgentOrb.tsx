import type { AgentActivity, Turn, TurnStatus } from "@humagen/core";
import {
  type CSSProperties,
  forwardRef,
  useEffect,
  useId,
  useLayoutEffect,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";
import { type OrbState as Motion, ThinkingOrb } from "thinking-orbs";
import { entryHandle, useEntryAgent } from "./entryAgent.ts";
import { HumagenMark, type HumagenMarkMotion } from "./HumagenMark.tsx";
import { Mascot, type MascotPersona, mascotLive, mascotPersonaOf } from "./Mascot.tsx";

/**
 * What the orb depicts. The activities come from the runtime; `done`,
 * `error`, and `stopped` are settled turn outcomes. `waiting` (blocked on a
 * person) is not progress, so it never animates: a spinner that keeps going
 * through an approval gate says "busy" when the system is waiting on you.
 */
export type OrbState = AgentActivity | "done" | "error" | "stopped";

export type OrbVariant = "orb" | "ring" | "dots" | "wave";
export type OrbSize = "xs" | "sm" | "md" | "lg" | number;

const PX = { xs: 12, sm: 18, md: 28, lg: 48 } as const;

export const orbLabel: Record<OrbState, string> = {
  idle: "Idle",
  thinking: "Thinking",
  searching: "Searching",
  calling: "Running a tool",
  delegating: "Delegating to another agent",
  composing: "Writing the answer",
  waiting: "Waiting for you",
  done: "Done",
  error: "Failed",
  stopped: "Stopped",
};

/** Orb state from a session or turn: the outcome once settled, else the live activity. */
export function orbStateOf(
  status: TurnStatus | "idle" | undefined,
  activity?: AgentActivity,
): OrbState {
  switch (status) {
    case "done":
      return "done";
    case "failed":
      return "error";
    case "stopped":
      return "stopped";
    case "waiting":
      return "waiting";
    case "queued":
      return activity ?? "thinking";
    case "working":
      return activity && activity !== "idle" ? activity : "thinking";
    default:
      return activity ?? "idle";
  }
}

/** Activity inferred from a turn when the runtime didn't say: running task, streaming text, or thinking. */
export function turnOrbState(turn: Turn): OrbState {
  if (turn.status !== "working" && turn.status !== "queued") return orbStateOf(turn.status);
  if (turn.activity) return orbStateOf(turn.status, turn.activity);
  const running = turn.tasks.find((t) => t.status === "in_progress");
  if (running?.subagent) return "delegating";
  if (running) return /search|look|find|read/i.test(running.title) ? "searching" : "calling";
  if (turn.text) return "composing";
  return "thinking";
}

/**
 * The motion each live activity is drawn with (thinking-orbs). Thinking
 * scrambles and clicks back, searching sweeps a globe, a tool call sends
 * particles round, delegating wires a constellation, composing rolls a sash.
 * A state that is not here (idle, waiting, the outcomes) is a still mark.
 */
const MOTION: Partial<Record<OrbState, Motion>> = {
  thinking: "solving",
  searching: "searching",
  calling: "working",
  delegating: "connecting",
  composing: "composing",
};

/**
 * The motion Humagen's mark is drawn with for each state. Thinking grades
 * the squares round. Work with something in hand (searching, running a tool,
 * calling another agent, writing the answer) hops them in turn. A state that
 * is not here (idle, waiting on a person, the outcomes) is a still mark.
 */
const MARK_MOTION: Partial<Record<OrbState, HumagenMarkMotion>> = {
  thinking: "thinking",
  searching: "working",
  calling: "working",
  delegating: "working",
  composing: "working",
};

/**
 * How Humagen's mark moves in this state; undefined is a still mark. An idle
 * mark is still. It makes its one shallow wave now and then only where the place
 * that draws it asks (`hop`): where the product's own mark is the subject.
 * A mark that waits on a person, or has ended, never hops.
 */
export function markMotionOf(state: OrbState, hop = false): HumagenMarkMotion | undefined {
  return state === "idle" && hop ? "idle" : MARK_MOTION[state];
}

/** The smallest footprint the drawn orb reads at; under it the mark is the plain dot. */
const DRAWN_FROM = 12;

// The page's theme and accent are attributes on the root (apps set them); a
// color read from CSS is read again when either changes.
const subscribeTheme = (changed: () => void) => {
  if (typeof MutationObserver === "undefined") return () => {};
  const o = new MutationObserver(changed);
  o.observe(document.documentElement, {
    attributes: true,
    attributeFilter: ["data-theme", "data-accent", "class", "style"],
  });
  return () => o.disconnect();
};
const themeKey = () => {
  const d = document.documentElement.dataset;
  return `${d.theme ?? ""}/${d.accent ?? ""}`;
};

let pixel: CanvasRenderingContext2D | null | undefined;
const resolved = new Map<string, string | undefined>();
/** Any CSS color as `rgb(r, g, b)`, which is what the canvas marks take. Undefined without a canvas. */
export function toRgb(css: string): string | undefined {
  if (resolved.has(css)) return resolved.get(css);
  let out: string | undefined;
  try {
    pixel ??= document.createElement("canvas").getContext("2d", { willReadFrequently: true });
    if (pixel) {
      pixel.clearRect(0, 0, 1, 1);
      pixel.fillStyle = css;
      pixel.fillRect(0, 0, 1, 1);
      const [r, g, b, a] = pixel.getImageData(0, 0, 1, 1).data;
      if (a) out = `rgb(${r}, ${g}, ${b})`;
    }
  } catch {
    pixel = null;
  }
  resolved.set(css, out);
  return out;
}

/**
 * The element's own text color, as rgb: how a mark drawn on a canvas takes
 * the accent it sits in (--aui-accent, an agent's hue). Undefined until it is
 * read, and where there is no canvas to draw on.
 */
function useInk<T extends HTMLElement>() {
  const ref = useRef<T>(null);
  const theme = useSyncExternalStore(subscribeTheme, themeKey, () => "");
  const [ink, setInk] = useState<string>();
  // biome-ignore lint/correctness/useExhaustiveDependencies: read again when the theme changes
  useLayoutEffect(() => {
    if (ref.current) setInk(toRgb(getComputedStyle(ref.current).color));
  }, [theme]);
  return { ref, ink, dark: theme.startsWith("dark") };
}

const tone = (s: OrbState) => (s === "error" ? "bad" : s === "stopped" ? "muted" : undefined);

/**
 * The activity mark where no mascot is drawn. For the product itself it is
 * Humagen's own mark, in the theme's own black or white, never an agent's
 * color and never an outcome's. Its squares grade round while the agent
 * thinks and ease back in turn while it works (`markMotionOf`). Idle, waiting on a
 * person and every outcome hold still: what says a run failed or stopped is
 * the word, pill or dot beside the mark. An idle mark makes its one shallow wave
 * only with `hop`. Reduced motion holds it still in every state.
 *
 * With `agent`, the mark stands for that agent. Only the entry agent is the
 * product: any other agent, and an entry agent that picked a character, is
 * drawn as the orb in its own color, as before, so agents are told apart.
 * A workspace with a logo of its own never shows Humagen's mark: there the
 * orb is always drawn. The `ring`, `dots` and `wave` variants are always
 * drawn as before. In the orb each state has its own motion, a failure is in
 * the color of one and a stop in the muted color.
 *
 * `label` defaults to the state; pass "" when visible text already says it.
 * `size` is the full footprint in pixels, including room for motion and glow.
 */
export function AgentOrb({
  state,
  variant = "orb",
  size = "md",
  label,
  className,
  hop,
  agent,
}: {
  state: OrbState;
  variant?: OrbVariant;
  size?: OrbSize;
  label?: string;
  className?: string;
  /** An idle mark makes one shallow wave now and then. Off unless asked for. */
  hop?: boolean;
  /** The agent the mark stands for. Without one it stands for the product. */
  agent?: string;
}) {
  const name = label ?? orbLabel[state];
  const style = {
    "--orb-size": `${typeof size === "number" ? size : PX[size]}px`,
    // The ink a drawn orb takes is read from here.
    color: "var(--aui-accent)",
  } as CSSProperties;
  const bars = variant === "dots" ? 3 : 4;
  const px = typeof size === "number" ? size : PX[size];
  const motion = variant === "orb" && px >= DRAWN_FROM ? MOTION[state] : undefined;
  const { ref, ink, dark } = useInk<HTMLSpanElement>();
  const entry = useEntryAgent();
  const character = useBotLook(agent ?? "")?.character;
  // The product's own mark: for no agent at all, or for the entry agent as itself.
  const product = agent === undefined || (!!entry.agent && agent === entry.agent && !character);
  if (variant === "orb" && !entry.logo && product)
    return (
      <span
        className={`aui-orb-mark ${className ?? ""}`}
        data-state={state}
        // Its color is the style sheet's: the theme's own black or white.
        style={{ "--orb-size": `${px}px` } as CSSProperties}
        {...(name ? { role: "img", "aria-label": name } : { "aria-hidden": true })}
      >
        <HumagenMark size={px} motion={markMotionOf(state, hop)} />
      </span>
    );
  if (motion && ink)
    return (
      <span
        ref={ref}
        className={`aui-orb-drawn ${className ?? ""}`}
        data-state={state}
        style={style}
        {...(name ? { role: "img", "aria-label": name } : { "aria-hidden": true })}
      >
        <ThinkingOrb
          aria-hidden
          state={motion}
          // Three tuned drawings; the nearest is fitted to the footprint, with
          // heavier dots where it is drawn smaller than it was tuned for.
          size={px >= 48 ? 64 : px >= 26 ? 32 : 20}
          dotSize={px < 20 ? Math.min(2, 24 / px) : 1}
          dots={px < 16 ? 0.7 : 1}
          color={ink}
          theme={dark ? "dark" : "light"}
          style={{ width: px, height: px, display: "block" }}
        />
      </span>
    );
  return (
    <span
      ref={ref}
      className={`aui-orb ${className ?? ""}`}
      data-state={state}
      data-variant={variant}
      data-tone={tone(state)}
      style={style}
      {...(name ? { role: "img", "aria-label": name } : { "aria-hidden": true })}
    >
      {variant === "orb" && (
        <>
          <span className="aui-orb-halo" />
          <span className="aui-orb-sphere" />
          <span className="aui-orb-sat" />
        </>
      )}
      {variant === "ring" && <span className="aui-orb-ring" />}
      {(variant === "dots" || variant === "wave") && (
        <span className={variant === "dots" ? "aui-orb-dots" : "aui-orb-wave"}>
          {Array.from({ length: bars }, (_, i) => (
            // biome-ignore lint/suspicious/noArrayIndexKey: fixed decorative marks
            <i key={i} style={{ "--i": i } as CSSProperties} />
          ))}
        </span>
      )}
    </span>
  );
}

/**
 * Two letters for an agent: the first letters of its first two words, or,
 * for a one-word name, its first letter and A for agent ("lead" is LA).
 */
export function agentInitials(name: string): string {
  const words = name
    .replace(/([a-z])([A-Z])/g, "$1 $2")
    .split(/[\s_\-./]+/)
    .filter((w) => /[a-z0-9]/i.test(w));
  const [first = "", second] = words;
  if (!first) return "A";
  return `${first[0]}${second ? second[0] : (first[1] ?? "")}`.toUpperCase();
}

const BOTS = [
  "clover",
  "flower",
  "triangle",
  "square",
  "blob",
  "ghost",
  "circle",
  "drop",
  "star",
  "droid",
  "mech",
  "alien",
  "hexagon",
  "cat",
  "cloud",
  "pill",
  "pebble",
  "puddle",
] as const;

/** A shape kept from before mascots: it is still stored, and no longer changes what is drawn. */
export type BotShape = (typeof BOTS)[number];

/** Every shape an agent may be drawn as, in the order a picker shows them. */
export const botShapes: readonly BotShape[] = BOTS;

/**
 * How an agent chose to look: its bot's shape, its face, its finish and what
 * it wears, and the name its initials are taken from. Every field is
 * optional; one left out is the default, so an agent nobody styled is drawn
 * as it always was.
 */
export interface BotLook {
  /** The mascot it is drawn as; without one, the persona its handle suggests. */
  character?: MascotPersona;
  shape?: BotShape;
  face?: "eyes" | "mouth";
  finish?: "fabric" | "plastic" | "smooth" | "flat";
  hat?: "none" | "beret" | "beanie" | "party" | "crown";
  glasses?: "none" | "round" | "square" | "shades";
  headphones?: boolean;
  bowTie?: boolean;
  /** The name people see, which initials are taken from. */
  label?: string;
}

/**
 * Where marks read each agent's look. The surface host configures it once
 * (the console from the looks the API serves), so a mark drawn anywhere, in a
 * shared component or a page, shows the same bot. Unconfigured, every agent
 * has the default look.
 */
let looks: {
  get: (name: string) => BotLook | undefined;
  subscribe: (changed: () => void) => () => void;
} = {
  get: () => undefined,
  subscribe: () => () => {},
};
const lookListeners = new Set<() => void>();

export function configureBotLooks(next: typeof looks | undefined): void {
  looks = next ?? { get: () => undefined, subscribe: () => () => {} };
  for (const l of lookListeners) l();
}

function useBotLook(name: string): BotLook | undefined {
  return useSyncExternalStore(
    (changed) => {
      lookListeners.add(changed);
      const off = looks.subscribe(changed);
      return () => {
        lookListeners.delete(changed);
        off();
      };
    },
    () => looks.get(name),
    () => looks.get(name),
  );
}

/** The shape an agent's name always draws: the same agent is the same bot everywhere. */
export function agentBot(name: string): BotShape {
  let h = 2166136261;
  for (let i = 0; i < name.length; i++) h = Math.imul(h ^ name.charCodeAt(i), 16777619);
  return BOTS[(h >>> 0) % BOTS.length] ?? "circle";
}

/**
 * An agent's face: its mascot (`Mascot`) in the agent's color, the same
 * character at every size. It moves only while the agent works, and it is
 * still while it waits on a person. Its name stands beside it: the mascot
 * alone never says who it is.
 *
 * The entry agent (`configureEntryAgent`) is the product itself, so with no
 * character of its own its face is the product's mark (`EntryMark`). That
 * mark moves only by a state it is given: with none it is still. `hop` asks
 * for its idle wave, for the few places where the mark itself is the subject.
 */
export function AgentInitials({
  name,
  state = "idle",
  size = 28,
  className,
  look: given,
  lookOf,
  hop,
}: {
  /** The product's mark, idle, makes one shallow wave now and then. A mascot ignores it. */
  hop?: boolean;
  /** The agent's handle, or the name its default shape is drawn from. */
  name: string;
  state?: OrbState;
  size?: number;
  className?: string;
  /** A look to draw instead of the agent's own, as a picker previews one. */
  look?: BotLook;
  /** The handle its look is kept under, when `name` is a name shown instead. */
  lookOf?: string;
}) {
  const entry = useEntryAgent();
  const handle = lookOf ?? entryHandle(name, entry);
  const kept = useBotLook(handle);
  const look = given ?? kept;
  if (entry.agent && handle === entry.agent && !look?.character)
    return (
      <EntryMark state={state} size={size} className={className} logo={entry.logo} hop={hop} />
    );
  return (
    <span
      aria-hidden
      className={`aui-bot ${className ?? ""}`}
      data-live={mascotLive(state) || undefined}
      style={{ "--initials-size": `${size}px` } as CSSProperties}
    >
      <Mascot persona={look?.character ?? mascotPersonaOf(handle)} state={state} size={size} />
    </span>
  );
}

/**
 * The entry agent's face: Humagen's mark in the theme's own black or white,
 * never the agent's color and never an outcome's, moving as the
 * activity mark does (`markMotionOf`): at work it thinks or hops, and it is
 * still while it is idle, waits on a person or has ended. With `hop` an idle
 * mark makes one small hop now and then. A workspace with a logo of its own
 * shows that logo, always still, and never Humagen's squares. It needs no
 * canvas.
 */
function EntryMark({
  state,
  size,
  className,
  logo,
  hop,
}: {
  state: OrbState;
  size: number;
  className?: string;
  logo?: { src: string; dark?: string };
  hop?: boolean;
}) {
  const motion = logo ? undefined : markMotionOf(state, hop);
  const img = "size-full object-contain";
  return (
    <span
      aria-hidden
      className={`aui-entry-mark ${className ?? ""}`}
      data-state={state}
      data-live={motion && motion !== "idle" ? true : undefined}
      data-brand={logo ? "own" : "humagen"}
      style={{ "--initials-size": `${size}px` } as CSSProperties}
    >
      {!logo ? (
        <HumagenMark size={size} motion={motion} />
      ) : !logo.dark ? (
        <img src={logo.src} alt="" className={img} />
      ) : (
        // One per theme, so a logo in dark ink is not lost on a dark page.
        <>
          <img src={logo.src} alt="" className={`${img} dark:hidden`} />
          <img src={logo.dark} alt="" className={`${img} hidden dark:block`} />
        </>
      )}
    </span>
  );
}

/**
 * An agent's mascot held still, for a picture of it: its character, in the
 * color given, with no motion. The console reads it with `mascotPicture`
 * into a PNG when an appearance is saved, so a surface that shows images,
 * such as Slack, shows the same character.
 */
export const AgentStill = forwardRef<
  HTMLSpanElement,
  { name: string; look?: BotLook; color: string; size?: number }
>(function AgentStill({ name, look, color, size = 256 }, ref) {
  return (
    <span ref={ref} className="inline-flex">
      <Mascot
        persona={look?.character ?? mascotPersonaOf(name)}
        state="idle"
        size={size}
        color={color}
        pad={0.1}
      />
    </span>
  );
});
