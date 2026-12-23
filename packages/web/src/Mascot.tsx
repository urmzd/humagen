import { type CSSProperties, useId, useState } from "react";
import type { OrbState } from "./AgentOrb.tsx";

/**
 * Humagen's own mascots (DES-180): a round body on two feet, two eyes, and
 * what it wears, which says who it is. One drawing serves every size, from a
 * 12px mark in a list to the picture on an agent's own page, so an agent is
 * the same character wherever it is seen. It is a small SVG with a smooth
 * edge, in the agent's own color: no fur, no arms and no tools, which at the
 * size of a line of text were a rough edge and lumps. It draws no canvas and
 * waits for nothing, so a list of them costs nothing.
 */
export type MascotPersona =
  | "detective"
  | "writer"
  | "engineer"
  | "scientist"
  | "inspector"
  | "spy"
  | "plain";

export const mascotPersonas: MascotPersona[] = [
  "detective",
  "writer",
  "engineer",
  "scientist",
  "inspector",
  "spy",
  "plain",
];

/** A persona from an agent's handle, for agents with no look of their own. */
export function mascotPersonaOf(handle: string): MascotPersona {
  const h = handle.toLowerCase();
  if (h === "humagen" || h === "lead" || h.includes("orchestr")) return "spy";
  if (h.includes("research") || h.includes("investig") || h.includes("detect")) return "detective";
  if (h.includes("writ") || h.includes("editor") || h.includes("copy")) return "writer";
  if (h.includes("engineer") || h.includes("dev") || h.includes("build") || h.includes("ops"))
    return "engineer";
  if (h.includes("analy") || h.includes("data") || h.includes("scien")) return "scientist";
  if (h.includes("qa") || h.includes("review") || h.includes("audit") || h.includes("test"))
    return "inspector";
  return "plain";
}

/** Half the width and half the height of each body. */
const BODIES: Record<MascotPersona, [number, number]> = {
  detective: [28, 31],
  writer: [30, 30],
  engineer: [31, 29],
  scientist: [30, 31],
  inspector: [29, 30],
  spy: [29, 31],
  plain: [30, 31],
};

/** Each one's frame, a square its outfit fills: its left, its top and its side. */
const FRAMES: Record<MascotPersona, [number, number, number]> = {
  detective: [15, 34, 74],
  writer: [15.5, 36, 73],
  engineer: [15, 34.5, 74],
  scientist: [17, 38, 70],
  inspector: [17, 36, 72],
  spy: [15, 33.5, 74],
  plain: [17, 38, 70],
};

type Eyes = "dot" | "keen" | "wide" | "suave";
const EYES: Record<MascotPersona, Eyes> = {
  detective: "keen",
  writer: "dot",
  engineer: "dot",
  scientist: "wide",
  inspector: "keen",
  spy: "suave",
  plain: "dot",
};

const CX = 52;
/** Where the body meets its feet. */
const BASE = 100;
const INK = "#1b1d2a";

/**
 * An agent's mascot. At work it breathes and blinks, slowly enough to be
 * noticed only when looked at, and when the work ends it finishes its breath
 * (theme.css). Otherwise it is still, and so it is under reduced motion.
 */
export function Mascot({
  persona = "plain",
  state = "idle",
  size = 96,
  color,
  className,
  pad = 0,
}: {
  persona?: MascotPersona;
  state?: OrbState;
  size?: number;
  /** The body's color; it is drawn in the current text color when not given. */
  color?: string;
  className?: string;
  /** Room left round it, as a part of its frame: a picture is cropped to a circle by some apps. */
  pad?: number;
}) {
  const id = `m${useId().replace(/:/g, "")}`;
  const u = (n: string) => `url(#${id}-${n})`;
  const live = mascotLive(state);
  // It stops at the end of a breath, not in the middle of one.
  const [moving, setMoving] = useState(live);
  if (live && !moving) setMoving(true);
  const [rx, ry] = BODIES[persona];
  const cy = BASE - ry + 2;
  const [x, y, side] = FRAMES[persona];
  const room = side * pad;
  return (
    <svg
      aria-hidden="true"
      focusable="false"
      viewBox={`${x - room} ${y - room} ${side + 2 * room} ${side + 2 * room}`}
      width={size}
      height={size}
      className={`hm-mascot ${className ?? ""}`}
      data-persona={persona}
      data-moving={moving || undefined}
      style={{ color } as CSSProperties}
    >
      <defs>
        <radialGradient id={`${id}-shade`} cx="0.36" cy="0.28" r="0.8">
          <stop offset="0" stopColor="#fff" stopOpacity="0.3" />
          <stop offset="0.5" stopColor="#fff" stopOpacity="0" />
          <stop offset="1" stopColor="#000" stopOpacity="0.26" />
        </radialGradient>
        {persona === "engineer" && (
          <>
            <linearGradient id={`${id}-hat`} x1="0" y1="0" x2="0" y2="1">
              <stop offset="0" stopColor="#ffd84d" />
              <stop offset="1" stopColor="#e2a514" />
            </linearGradient>
            <clipPath id={`${id}-trunk`}>
              <ellipse cx={CX} cy={cy} rx={rx} ry={ry} />
            </clipPath>
          </>
        )}
      </defs>
      <g
        className="m-body"
        onAnimationIteration={(e) => {
          if (!live && e.target === e.currentTarget) setMoving(false);
        }}
      >
        {[CX - 12, CX + 12].map((foot) => (
          <g key={foot}>
            <ellipse cx={foot} cy={BASE + 2} rx="9" ry="4.8" fill="currentColor" />
            <ellipse cx={foot} cy={BASE + 2} rx="9" ry="4.8" fill="#000" fillOpacity="0.2" />
          </g>
        ))}
        <ellipse cx={CX} cy={cy} rx={rx} ry={ry} fill="currentColor" />
        <ellipse cx={CX} cy={cy} rx={rx} ry={ry} fill={u("shade")} />
        <Outfit persona={persona} u={u} top={BASE - ry * 2 + 6} cy={cy} half={rx} />
        <g className="m-blink" style={{ transformOrigin: `${CX}px ${cy - 3}px` }}>
          <Eye kind={EYES[persona]} left y={cy - 3} id={id} />
          <Eye kind={EYES[persona]} y={cy - 3} id={id} />
        </g>
      </g>
    </svg>
  );
}

/** Whether an agent in this state is at work: only then does its mascot move. */
export const mascotLive = (state: OrbState) =>
  !["idle", "done", "error", "stopped", "waiting"].includes(state);

function Eye({ kind, left, y, id }: { kind: Eyes; left?: boolean; y: number; id: string }) {
  const x = left ? CX - 11.5 : CX + 11.5;
  const r = kind === "wide" ? 6.6 : 5.6;
  const eye = (
    <>
      <ellipse cx={x} cy={y} rx={r * 0.85} ry={r * 1.1} fill={INK} />
      <circle cx={x + 1.7} cy={y - 2} r={r * 0.3} fill="#fff" />
    </>
  );
  const line = { stroke: INK, strokeLinecap: "round", fill: "none" } as const;
  if (kind === "keen") {
    // A level lid over the top of the eye: a keen, narrowed look. The eye is
    // cut at it, so no patch of flat color sits on the body's shading.
    const lid = `M${x - r} ${y - r * 0.5}Q${x} ${y - r * 0.95} ${x + r} ${y - r * 0.5}`;
    const cut = `${id}-lid-${left ? "l" : "r"}`;
    return (
      <g>
        <clipPath id={cut}>
          <path d={`${lid}V${y + r * 2}H${x - r}Z`} />
        </clipPath>
        <g clipPath={`url(#${cut})`}>{eye}</g>
        <path d={lid} strokeWidth="1.8" {...line} />
      </g>
    );
  }
  if (kind === "suave")
    return (
      <g>
        {eye}
        {/* One brow level, one raised: calm, and a step ahead. */}
        <path
          d={
            left
              ? `M${x - r} ${y - r - 2.8}L${x + r} ${y - r - 2.8}`
              : `M${x - r} ${y - r - 3}Q${x} ${y - r - 6.4} ${x + r} ${y - r - 4}`
          }
          strokeWidth="2.2"
          {...line}
        />
      </g>
    );
  return eye;
}

function Outfit({
  persona,
  u,
  top,
  cy,
  half,
}: {
  persona: MascotPersona;
  u: (n: string) => string;
  top: number;
  cy: number;
  half: number;
}) {
  const L = CX - half;
  const R = CX + half;
  switch (persona) {
    case "detective":
      // A deerstalker with its two peaks and the flaps tied on top, and a tweed cape.
      return (
        <g>
          <path
            d={`M${L + 4} ${cy + 12}C${L + 10} ${cy + 4} ${R - 10} ${cy + 4} ${R - 4} ${cy + 12}L${R + 2} ${cy + 26}C${R - 14} ${cy + 33} ${L + 14} ${cy + 33} ${L - 2} ${cy + 26}Z`}
            fill="#94724b"
            stroke="#4f3a22"
            strokeWidth="0.8"
          />
          <path
            d={`M${CX - 7} ${cy + 9}L${CX} ${cy + 15}L${CX + 7} ${cy + 9}`}
            fill="none"
            stroke="#4f3a22"
            strokeWidth="1"
          />
          <g transform={`translate(${CX * 0.08} ${top - 34}) scale(0.92 1)`}>
            <path d="M27 45C27 22 77 22 77 45Z" fill="#94724b" stroke="#4f3a22" strokeWidth="0.8" />
            <path
              d="M29 44C20 45 15 48 13 52C23 51 31 48 36 45Z"
              fill="#94724b"
              stroke="#4f3a22"
              strokeWidth="0.8"
            />
            <path
              d="M75 44C84 45 89 48 91 52C81 51 73 48 68 45Z"
              fill="#94724b"
              stroke="#4f3a22"
              strokeWidth="0.8"
            />
            <path d="M27 44.5h50" stroke="#4f3a22" strokeWidth="1.6" />
            <ellipse
              cx="47.5"
              cy="26.5"
              rx="4"
              ry="2"
              fill="#94724b"
              stroke="#4f3a22"
              strokeWidth="0.6"
            />
            <ellipse
              cx="56.5"
              cy="26.5"
              rx="4"
              ry="2"
              fill="#94724b"
              stroke="#4f3a22"
              strokeWidth="0.6"
            />
            <circle cx="52" cy="26.8" r="1.6" fill="#6b5032" />
          </g>
        </g>
      );
    case "writer":
      // A red beret, tilted, and a scarf to match with its tail to one side. It
      // is one color: stripes under two eyes read as teeth.
      return (
        <g fill="#c43b30" stroke="#8e2f27" strokeWidth="0.8" strokeLinejoin="round">
          <path d={`M${CX - 17} ${cy + 22}l-3 11 8 1.6 3-11z`} fill="#b0342a" />
          <path
            d={`M${L + 3} ${cy + 13}Q${CX} ${cy + 21} ${R - 3} ${cy + 13}L${R - 3} ${cy + 20}Q${CX} ${cy + 28} ${L + 3} ${cy + 20}Z`}
          />
          <path
            d={`M${L + 7} ${cy + 17.6}Q${CX} ${cy + 24.4} ${R - 7} ${cy + 17.6}`}
            fill="none"
            stroke="#e0695d"
            strokeWidth="1.4"
            strokeLinecap="round"
          />
          <g transform={`translate(0 ${top - 37}) rotate(-12 50 40)`} stroke="none">
            <ellipse cx="50" cy="40" rx="24" ry="8.5" fill="#c43b30" />
            <ellipse cx="50" cy="38" rx="20" ry="5" fill="#d9493d" />
            <path
              d="M48 32q1-4 3 0"
              stroke="#c43b30"
              strokeWidth="2.4"
              strokeLinecap="round"
              fill="none"
            />
          </g>
        </g>
      );
    case "engineer":
      // A yellow hard hat and blue dungarees.
      return (
        <g>
          <path
            clipPath={u("trunk")}
            d={`M${L} ${cy + 13}Q${CX} ${cy + 17} ${R} ${cy + 13}V${BASE + 4}H${L}Z`}
            fill="#2f5f9e"
          />
          <rect x={CX - 6} y={cy + 19} width="12" height="7" rx="1.6" fill="#264f86" />
          <circle cx={CX - 17} cy={cy + 18.5} r="1.7" fill="#e2c15a" />
          <circle cx={CX + 17} cy={cy + 18.5} r="1.7" fill="#e2c15a" />
          <g transform={`translate(0 ${top - 40})`}>
            <path
              d="M30 44C30 23 74 23 74 44Z"
              fill={u("hat")}
              stroke="#a57a0c"
              strokeWidth="0.8"
            />
            <path d="M50 29v14M54 29v14" stroke="#e8b52a" strokeWidth="1.6" />
            <rect
              x="23"
              y="42"
              width="58"
              height="5"
              rx="2.5"
              fill={u("hat")}
              stroke="#a57a0c"
              strokeWidth="0.8"
            />
          </g>
        </g>
      );
    case "scientist":
      // A lab coat's lapels and goggles pushed up on the forehead.
      return (
        <g>
          <path
            d={`M${L + 3} ${cy + 6}L${CX - 6} ${BASE + 1}L${L + 6} ${BASE + 1}Q${L} ${cy + 24} ${L + 3} ${cy + 6}Z`}
            fill="#f4f6f8"
            stroke="#b9c2cc"
            strokeWidth="0.8"
          />
          <path
            d={`M${R - 3} ${cy + 6}L${CX + 6} ${BASE + 1}L${R - 6} ${BASE + 1}Q${R} ${cy + 24} ${R - 3} ${cy + 6}Z`}
            fill="#f4f6f8"
            stroke="#b9c2cc"
            strokeWidth="0.8"
          />
          <rect x={R - 12} y={cy + 22} width="5" height="7" rx="1" fill="#3a78d8" />
          <g transform={`translate(0 ${top - 41})`}>
            <path d="M22 50Q52 42 82 50" stroke="#2c3038" strokeWidth="3" fill="none" />
            <circle
              cx="42"
              cy="47"
              r="7"
              fill="#9fd3f0"
              fillOpacity="0.75"
              stroke="#2c3038"
              strokeWidth="2.2"
            />
            <circle
              cx="62"
              cy="47"
              r="7"
              fill="#9fd3f0"
              fillOpacity="0.75"
              stroke="#2c3038"
              strokeWidth="2.2"
            />
            <path d="M39 44l3-2" stroke="#fff" strokeWidth="1.4" strokeLinecap="round" />
            <path d="M59 44l3-2" stroke="#fff" strokeWidth="1.4" strokeLinecap="round" />
          </g>
        </g>
      );
    case "inspector":
      // A flat cap and a red bow tie.
      return (
        <g>
          <path d={`M${CX - 1} ${cy + 15}l-8-4v9z`} fill="#c0392b" />
          <path d={`M${CX + 1} ${cy + 15}l8-4v9z`} fill="#c0392b" />
          <circle cx={CX} cy={cy + 15.5} r="2.2" fill="#9b2c21" />
          <g transform={`translate(0 ${top - 37})`}>
            <path
              d="M27 45C29 29 73 27 79 41L88 45.6C74 49 40 49 27 45Z"
              fill="#7d838c"
              stroke="#3f4349"
              strokeWidth="0.8"
            />
            <circle cx="53" cy="31" r="1.6" fill="#585c63" />
          </g>
        </g>
      );
    case "spy":
      // Humagen runs the others, as a secret agent would: a tuxedo with satin
      // lapels, a white shirt and black bow tie, a pocket square, slicked hair
      // and an earpiece on its coiled wire.
      return (
        <g>
          <path
            d={`M${L + 1} ${cy + 4}Q${L - 1} ${cy + 26} ${L + 7} ${BASE + 1}L${R - 7} ${BASE + 1}Q${R + 1} ${cy + 26} ${R - 1} ${cy + 4}Q${CX} ${cy + 12} ${L + 1} ${cy + 4}Z`}
            fill="#2a2e38"
          />
          <path
            d={`M${CX - 11} ${cy + 9}L${CX} ${BASE - 4}L${CX + 11} ${cy + 9}Q${CX} ${cy + 13} ${CX - 11} ${cy + 9}Z`}
            fill="#f6f7f9"
          />
          <path d={`M${CX} ${cy + 20}v${BASE - cy - 26}`} stroke="#d5d9df" strokeWidth="0.6" />
          <circle cx={CX} cy={cy + 23} r="0.9" fill="#1b1d22" />
          <circle cx={CX} cy={cy + 28} r="0.9" fill="#1b1d22" />
          <path
            d={`M${CX - 11} ${cy + 9}L${CX - 3} ${BASE - 10}L${CX - 15} ${cy + 22}Z`}
            fill="#3b414e"
          />
          <path
            d={`M${CX + 11} ${cy + 9}L${CX + 3} ${BASE - 10}L${CX + 15} ${cy + 22}Z`}
            fill="#3b414e"
          />
          <path d={`M${L + 9} ${cy + 19}l7-1.2-1.8 3.6z`} fill="#f6f7f9" />
          <path d={`M${CX - 1} ${cy + 13}l-7-3.6v7.2z`} fill="#0b0c0f" />
          <path d={`M${CX + 1} ${cy + 13}l7-3.6v7.2z`} fill="#0b0c0f" />
          <rect x={CX - 1.8} y={cy + 11.2} width="3.6" height="3.6" rx="1" fill="#0b0c0f" />
          <g transform={`translate(0 ${top - 34})`}>
            {/* Slicked back with a side part: a sweep of dark hair and its shine. */}
            <path
              d="M33 41C32 30 42 24 55 25C67 26 74 32 72 40C67 35 60 32.5 52 33.5L44 33C39 35 35 37.5 33 41Z"
              fill="#3a302a"
            />
            <path d="M44 33L41 27" stroke="#1e1815" strokeWidth="1" strokeLinecap="round" />
            <path
              d="M47 29Q57 26.5 67 31.5"
              stroke="#6a6058"
              strokeWidth="1.1"
              fill="none"
              strokeLinecap="round"
            />
          </g>
          <circle cx={R - 2} cy={cy - 4} r="2.2" fill="#22252b" />
          <path
            d={`M${R - 2} ${cy - 2}c2 2-2 3 0 5s-2 3 0 5s-2 3 0 5`}
            stroke="#c9ced6"
            strokeWidth="0.8"
            fill="none"
          />
        </g>
      );
    default:
      return null;
  }
}

/**
 * The mascot drawn inside `root` as a PNG of `px` square: what a surface that
 * shows only images, such as Slack, shows for the agent. Null where the page
 * cannot draw.
 */
export async function mascotPicture(root: Element, px = 256): Promise<Blob | null> {
  const svg = root.querySelector("svg.hm-mascot");
  if (!svg) return null;
  const copy = svg.cloneNode(true) as SVGSVGElement;
  copy.setAttribute("xmlns", "http://www.w3.org/2000/svg");
  copy.setAttribute("width", String(px));
  copy.setAttribute("height", String(px));
  // The page's style sheet does not go with the copy: its color does.
  copy.style.color = getComputedStyle(svg).color;
  const url = URL.createObjectURL(
    new Blob([new XMLSerializer().serializeToString(copy)], { type: "image/svg+xml" }),
  );
  try {
    const img = new Image();
    img.src = url;
    await img.decode();
    const canvas = document.createElement("canvas");
    canvas.width = canvas.height = px;
    const g = canvas.getContext("2d");
    if (!g) return null;
    g.drawImage(img, 0, 0, px, px);
    return await new Promise<Blob | null>((done) => canvas.toBlob(done, "image/png"));
  } catch {
    return null;
  } finally {
    URL.revokeObjectURL(url);
  }
}
