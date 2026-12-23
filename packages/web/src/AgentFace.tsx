import type { CSSProperties } from "react";

/** Under this size an agent is its flat face; from it, there is room for the mascot. */
export const FLAT_BELOW = 32;

/**
 * Six plain silhouettes that reach every edge of the 20 units drawn (2 to 22),
 * so a face starts where the text under it does and is the size it says. Each is told from the others by
 * its outline alone, so two agents differ even to someone who does not see
 * their colors apart.
 */
const SHAPES = {
  circle: "M12 2a10 10 0 1 1 0 20 10 10 0 0 1 0-20z",
  square: "M8 2h8a6 6 0 0 1 6 6v8a6 6 0 0 1-6 6H8a6 6 0 0 1-6-6V8a6 6 0 0 1 6-6z",
  dome: "M12 2a10 10 0 0 1 10 10v6a4 4 0 0 1-4 4H6a4 4 0 0 1-4-4v-6A10 10 0 0 1 12 2z",
  drop: "M6 2h6a10 10 0 1 1-10 10V6a4 4 0 0 1 4-4z",
  // Its corners are rounded by the stroke every shape is drawn with.
  hexagon: "M12 3.4l7.4 4.3v8.6L12 20.6l-7.4-4.3V7.7z",
  clover:
    "M2 7.8a5.8 5.8 0 1 0 11.6 0a5.8 5.8 0 1 0 -11.6 0zM10.4 7.8a5.8 5.8 0 1 0 11.6 0a5.8 5.8 0 1 0 -11.6 0zM2 16.2a5.8 5.8 0 1 0 11.6 0a5.8 5.8 0 1 0 -11.6 0zM10.4 16.2a5.8 5.8 0 1 0 11.6 0a5.8 5.8 0 1 0 -11.6 0zM8 8v8h8V8z",
} as const;

export type FaceShape = keyof typeof SHAPES;
export const faceShapes = Object.keys(SHAPES) as FaceShape[];

/** The silhouette an agent's handle always draws. */
export function faceShapeOf(handle: string): FaceShape {
  let h = 2166136261;
  for (let i = 0; i < handle.length; i++) h = Math.imul(h ^ handle.charCodeAt(i), 16777619);
  return faceShapes[(h >>> 0) % faceShapes.length] ?? "circle";
}

/**
 * An agent at the size of a line of text: one flat shape in its color with
 * two eyes, and nothing else (DES-180). It carries no prop, no fur and no
 * shading, which blur at 16px, and draws no canvas, so a list of them costs
 * nothing. While the agent works it breathes slowly; otherwise it is still.
 */
export function AgentFace({
  handle,
  size,
  live,
  className,
}: {
  handle: string;
  size: number;
  live: boolean;
  className?: string;
}) {
  const shape = faceShapeOf(handle);
  return (
    <span
      aria-hidden
      className={`aui-face ${className ?? ""}`}
      data-shape={shape}
      data-live={live || undefined}
      style={{ "--initials-size": `${size}px` } as CSSProperties}
    >
      <svg aria-hidden="true" focusable="false" viewBox="2 2 20 20">
        <path
          d={SHAPES[shape]}
          fill="currentColor"
          stroke="currentColor"
          strokeWidth={shape === "hexagon" ? 3 : 0}
          strokeLinejoin="round"
        />
        <g className="aui-face-eyes">
          <rect x="7.6" y="9" width="2.6" height="5" rx="1.3" />
          <rect x="13.8" y="9" width="2.6" height="5" rx="1.3" />
        </g>
      </svg>
    </span>
  );
}
