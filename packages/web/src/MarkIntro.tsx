import type { CSSProperties } from "react";
import { HumagenMark } from "./HumagenMark.tsx";
import { clamp, ease, mix, n, out, span, track } from "./motion.ts";

/*
 * The Humagen mark, arriving. It is the mark as drawn, and before it the act
 * that makes it, played once. The mark's four squares are cubes with eyes,
 * four small people:
 *
 *   1. They fly in from behind the viewer, turning, and hover in front of
 *      the page.
 *   2. They turn to look at each other, and blink.
 *   3. They go once round clockwise, further apart, still looking in.
 *   4. They come together and go down to the page, one after another. On
 *      the way down each turns right round, so the face that lands toward
 *      us is its back, which has no eyes. Each lands exactly on one square
 *      of the mark, and its shadow closes under it and is gone.
 *   5. A cube's blank face, seen head on with no shadow, is a square: they
 *      are the mark now. Nothing wipes and nothing flashes. The flat mark
 *      takes their place in the same frame, and it is the same picture.
 *
 * It is markup and a stylesheet, with no script, so a page of static HTML
 * can hold it. Anyone who asked for less motion sees the mark, still.
 *
 * A page that has more to say than the mark plays the landing alone (4 and
 * 5): the cubes are already in their places, looking in, and go down.
 *
 * The host sets its size with --mark-intro-size (6rem when unset), and its
 * colours with --mark-intro-ink and --mark-intro-ground (the theme's
 * foreground and background when unset).
 */

/**
 * The mark's four squares on its 32 by 32 grid. ox and oy are a square's
 * centre from the mark's centre. Each cube comes from its own side of the
 * viewer (dx, dy, in hundredths of the shorter side of the page) and turns
 * that much on the way (rx, ry, rz, in degrees).
 */
const cubes = [
  { x: 5, y: 5, ox: -6.5, oy: -6.5, dx: -34, dy: -22, rx: 150, ry: -210, rz: -40 },
  { x: 18, y: 5, ox: 6.5, oy: -6.5, dx: 38, dy: -26, rx: -170, ry: 190, rz: 55 },
  { x: 5, y: 18, ox: -6.5, oy: 6.5, dx: -30, dy: 28, rx: 200, ry: 160, rz: 35 },
  { x: 18, y: 18, ox: 6.5, oy: 6.5, dx: 36, dy: 24, rx: -140, ry: -230, rz: -60 },
];

/** A cube is as deep as it is wide: this many sheets behind its face, close enough to read as one solid. */
const SHEETS = 16;
const DEPTH = 9;

/*
 * The act, in milliseconds. A cube's part is one function of time (pose), and
 * the keyframes are samples of it, so the cube, its turn, its eyes and its
 * shadow cannot drift apart.
 */
const FLY = 1300; // every cube has arrived and hovers
const LOOK = 1500; // they start to turn to each other
const SPIN = 2300; // the round starts
const ROUND = 1600; // and takes this long
const LAND = 3950; // the first cube starts down, turning round as it goes
const DOWN = 640; // how long one cube takes to land
const REST = 5120; // every cube is down, blank face up: the flat mark takes their place
const HOVER = 0.85; // how far in front of the page they hover, in marks
const FAR = 6.3; // where they start: just behind the viewer, who is 6 marks away
const APART = 0.9; // how much further apart they go round

/** Where the landing alone starts: the round is over, and the cubes hover in their places. */
const LANDING = SPIN + ROUND;

/** When the act is over and the mark stands: a host times what follows from this. */
export const markIntroRest = REST;
/** The same for the landing alone. */
export const markIntroLandingRest = REST - LANDING;

/** How far round the group has gone at a moment, in degrees. */
const turned = (t: number) => 360 * ease(span(t, SPIN, SPIN + ROUND));

/** Where one cube is at a moment, and how it is turned. */
function pose(c: (typeof cubes)[number], i: number, t: number) {
  const arrive = out(span(t, i * 120, i * 120 + FLY - 360));
  const angle = turned(t);
  const apart =
    APART * (ease(span(t, SPIN, SPIN + 500)) - ease(span(t, SPIN + ROUND - 500, SPIN + ROUND)));
  const down = span(t, LAND + i * 130, LAND + i * 130 + DOWN);
  // The cube's place on the page while the group turns, as a direction from the centre.
  const a = (angle * Math.PI) / 180;
  const ux = (c.ox * Math.cos(a) - c.oy * Math.sin(a)) / Math.hypot(c.ox, c.oy);
  const uy = (c.ox * Math.sin(a) + c.oy * Math.cos(a)) / Math.hypot(c.ox, c.oy);
  // Down to the page with a small press into it, then level.
  const height =
    down < 0.8 ? mix(HOVER, -0.04, ease(down / 0.8)) : mix(-0.04, 0, out((down - 0.8) / 0.2));
  const bob = 0.025 * Math.sin((t / 1000) * 2.4 + i) * arrive * (1 - clamp(down * 3));
  // How much it looks at the others: not on the way in, not once it is down.
  const looking = ease(span(t, LOOK, LOOK + 400)) * (1 - ease(clamp(down * 1.4)));
  // On the way down it turns right round, the way it was already turned to
  // look in, so its back is what lands toward us.
  const about = (c.ox < 0 ? 180 : -180) * ease(down);
  return {
    far: 1 - arrive,
    z: mix(FAR, height + bob, arrive),
    apart,
    angle,
    // Tumbling on the way in, then turned to the centre. A positive turn about
    // the upright axis faces right, and one about the level axis faces up.
    rx: c.rx * (1 - arrive) + 24 * uy * looking,
    ry: c.ry * (1 - arrive) - 28 * ux * looking + about,
    rz: c.rz * (1 - arrive),
    ex: -0.95 * ux * looking,
    ey: -0.8 * uy * looking,
    // How high it is, from 0 on the page to 1 at its hover, for its shadow.
    lift: clamp((height + bob) / HOVER) * arrive,
    seen: arrive,
  };
}

/**
 * The cubes' keyframes from a moment of the act to its end: for each, where
 * it is, its counter-turn, its own turn, its eyes and its shadow. key names
 * them, so the whole act and the landing alone can be on one page.
 */
function act(from: number, key: string) {
  const steps = Math.round(((REST - from) / 1000) * 24);
  const times = Array.from({ length: steps + 1 }, (_, k) => from + ((REST - from) * k) / steps);
  const rules = [
    track(
      `${key}-orbit`,
      times.map((t) => `transform:rotateZ(${n(turned(t))}deg)`),
    ),
  ];
  cubes.forEach((c, i) => {
    const poses = times.map((t) => pose(c, i, t));
    const place = (p: (typeof poses)[number]) =>
      `calc(${n(p.far * c.dx)}vmin + var(--u)*${n(p.apart * c.ox)}),calc(${n(p.far * c.dy)}vmin + var(--u)*${n(p.apart * c.oy)})`;
    rules.push(
      track(
        `${key}-arm-${i}`,
        poses.map((p) => `transform:translate3d(${place(p)},calc(var(--m)*${n(p.z)}))`),
      ),
      track(
        `${key}-upright-${i}`,
        poses.map((p) => `transform:rotateZ(${n(-p.angle)}deg)`),
      ),
      track(
        `${key}-turn-${i}`,
        poses.map(
          (p) => `transform:rotateX(${n(p.rx)}deg) rotateY(${n(p.ry)}deg) rotateZ(${n(p.rz)}deg)`,
        ),
      ),
      track(
        `${key}-eyes-${i}`,
        poses.map((p) => `translate:calc(var(--u)*${n(p.ex)}) calc(var(--u)*${n(p.ey)})`),
      ),
      // The shadow stays on the page under the cube: wide and faint while the
      // cube is high, and gone when it is down, since a square of the mark
      // has none.
      track(
        `${key}-shadow-${i}`,
        poses.map(
          (p) =>
            `transform:translate3d(calc(var(--u)*${n(p.apart * c.ox)}),calc(var(--u)*${n(p.apart * c.oy + 1.4 * p.lift)}),calc(var(--u)*${-DEPTH})) rotateZ(${n(-p.angle)}deg) scale(${n(1 + 0.45 * p.lift)});opacity:${n(p.seen * 0.3 * Math.min(1, p.lift * 6))}`,
        ),
      ),
    );
  });
  return rules.join("\n");
}

/*
 * The stylesheet. Where things are is said first, for everyone. What moves
 * is all inside the no-preference query: without it the cubes are not drawn
 * and the mark is the page's last frame.
 */
const sheetOf = (k: number) => {
  const tone = (pc: number) => `color-mix(in oklab, var(--ink) ${pc}%, var(--ground))`;
  const back = `translateZ(calc(var(--u)*${n((-DEPTH * k) / (SHEETS - 1))}))`;
  // The face and the back are the mark's own colour. Each sheet between is
  // lighter at the top than at the foot, so the top of the cube reads as lit
  // and its underside as in shade.
  const paint =
    k === 0 || k === SHEETS - 1
      ? "var(--ink)"
      : `linear-gradient(180deg,${tone(74 - k)},${tone(54 - k)} 45%,${tone(34 - k)})`;
  return `.mark-intro-sheet-${k}{transform:${back};background:${paint}}`;
};

const fixed = `
.mark-intro{position:relative;display:block;--m:var(--mark-intro-size,6rem);--u:calc(var(--m)/32);--ink:var(--mark-intro-ink,var(--aui-fg));--ground:var(--mark-intro-ground,var(--aui-bg));width:var(--m);height:var(--m)}
.mark-intro-flat{display:block;width:100%;height:100%;color:var(--ink)}
.mark-intro-flat>svg{display:block;width:100%;height:100%}
.mark-intro-solid{display:none;position:absolute;inset:0}
.mark-intro-view{position:absolute;inset:0;perspective:calc(var(--m)*6)}
.mark-intro-3d{position:absolute;inset:0;transform-style:preserve-3d}
.mark-intro-cube,.mark-intro-shadow{position:absolute;width:calc(var(--u)*9);height:calc(var(--u)*9)}
.mark-intro-cube{transform-style:preserve-3d}
.mark-intro-turn{transform-origin:50% 50% calc(var(--u)*-4.5)}
.mark-intro-sheet{position:absolute;inset:0;border-radius:calc(var(--u)*2.5)}
${Array.from({ length: SHEETS }, (_, k) => sheetOf(k)).join("\n")}
.mark-intro-shadow{border-radius:calc(var(--u)*2.5);background:#000;opacity:0;filter:blur(calc(var(--u)*1.2))}
.mark-intro-eyes{position:absolute;inset:0;transform-origin:50% 44%;transform:translateZ(.5px)}
.mark-intro-eyes>i{position:absolute;top:33.3%;width:14.4%;height:22.2%;border-radius:999px;background:var(--ground)}
.mark-intro-eyes>i:first-child{left:26.1%}
.mark-intro-eyes>i:last-child{left:59.4%}
`;

/**
 * What moves, from a moment of the act to its end. The whole act comes into
 * focus as it flies in. The landing alone starts in focus, and its rules are
 * said for its own root, so they win where both are on one page.
 */
function moving(from: number) {
  const whole = from === 0;
  const key = whole ? "mark-intro" : "mark-intro-landing";
  const at = whole ? "" : ".mark-intro-landing ";
  const len = REST - from;
  const focus = whole ? "mark-intro-focus 1300ms cubic-bezier(0.33, 1, 0.68, 1) both,\n      " : "";
  // A blink that is before the start is not played.
  const blinks = (i: number) =>
    [LOOK + 420 + i * 70, SPIN + ROUND + 60 + i * 40]
      .filter((when) => when >= from)
      .map((when) => `,\n      mark-intro-blink 240ms ease-in-out ${when - from}ms`)
      .join("");
  return `@media (prefers-reduced-motion: no-preference) {
  ${at}.mark-intro-solid {
    display: block;
    animation:
      ${focus}mark-intro-gone 1ms linear ${len}ms forwards;
  }
  ${at}.mark-intro-flat { animation: mark-intro-there 1ms linear ${len}ms backwards; }
  ${at}.mark-intro-orbit { animation: ${key}-orbit ${len}ms linear both; }
${cubes
  .map(
    (_, i) => `  ${at}.mark-intro-arm-${i} { animation: ${key}-arm-${i} ${len}ms linear both; }
  ${at}.mark-intro-upright-${i} { animation: ${key}-upright-${i} ${len}ms linear both; }
  ${at}.mark-intro-turn-${i} { animation: ${key}-turn-${i} ${len}ms linear both; }
  ${at}.mark-intro-shadow-${i} { animation: ${key}-shadow-${i} ${len}ms linear both; }
  ${at}.mark-intro-eyes-${i} {
    animation:
      ${key}-eyes-${i} ${len}ms linear both${blinks(i)};
  }`,
  )
  .join("\n")}
}
${act(from, key)}
@keyframes mark-intro-blink { 50% { scale: 1 0.1; } }
${whole ? "@keyframes mark-intro-focus { from { filter: blur(12px); } to { filter: blur(0); } }\n" : ""}@keyframes mark-intro-gone { from, to { visibility: hidden; } }
@keyframes mark-intro-there { from { visibility: hidden; } }
`;
}

/*
 * The cubes go hidden from the first moment of mark-intro-gone, not only at
 * its end: a browser may stop a 1ms animation a hair short of its end (the
 * landing's 1220ms delay ends at 1220.9999999999998 in Chrome), and between
 * visible and hidden it keeps visible until the very end, so the cubes would
 * stay drawn round the flat mark's edges.
 */

/** A stylesheet is made when it is first asked for, and once. */
const sheets = new Map<number, string>();
function styles(from: number) {
  let css = sheets.get(from);
  if (css === undefined) {
    css = fixed + moving(from);
    sheets.set(from, css);
  }
  return css;
}

const solid = "mark-intro-3d";

/**
 * The Humagen mark, arriving once and then still. With landing it plays the
 * end of the act alone: the cubes are in their places and go down.
 */
export function MarkIntro({
  className,
  style,
  landing = false,
}: {
  className?: string;
  style?: CSSProperties;
  landing?: boolean;
}) {
  const root = landing ? "mark-intro mark-intro-landing" : "mark-intro";
  return (
    <div className={className ? `${root} ${className}` : root} style={style}>
      <style>{styles(landing ? LANDING : 0)}</style>
      <div className="mark-intro-solid" aria-hidden="true">
        <div className="mark-intro-view">
          <div className={`mark-intro-orbit ${solid}`}>
            {cubes.map((c, i) => {
              const slot = { left: `calc(var(--u)*${c.x})`, top: `calc(var(--u)*${c.y})` };
              return (
                <div key={`${c.x}-${c.y}`} className={solid}>
                  <span className={`mark-intro-shadow mark-intro-shadow-${i}`} style={slot} />
                  <div className={`mark-intro-cube mark-intro-arm-${i}`} style={slot}>
                    <div className={`mark-intro-upright-${i} ${solid}`}>
                      <div className={`mark-intro-turn mark-intro-turn-${i} ${solid}`}>
                        {Array.from({ length: SHEETS }, (_, k) => SHEETS - 1 - k).map((k) => (
                          <span key={k} className={`mark-intro-sheet mark-intro-sheet-${k}`} />
                        ))}
                        <span className={`mark-intro-eyes mark-intro-eyes-${i}`}>
                          <i />
                          <i />
                        </span>
                      </div>
                    </div>
                  </div>
                </div>
              );
            })}
          </div>
        </div>
      </div>
      <span className="mark-intro-flat">
        <HumagenMark />
      </span>
    </div>
  );
}
