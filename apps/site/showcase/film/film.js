// The film is a pure function of time: seek(t) draws the exact frame at t seconds.
// Order: hook, build-up, pivot, problem, the ask, how long it took, the review, the fix, the result, the name.
// Every number and line is from urmzd/humagen#713 and its public job logs. See ../recording.md.
export const DURATION = 31;
const at = {
  checks: 0,
  one: 4.2,
  zero: 6.5,
  line: 10,
  ask: 12.5,
  time: 15.2,
  review: 17.3,
  fix: 22.2,
  full: 24.7,
  end: 27.2,
};
const order = Object.keys(at);
const $ = (q) => document.querySelector(q);
const clamp = (x) => Math.min(1, Math.max(0, x));
const span = (t, a, b) => clamp((t - a) / (b - a));
const mix = (a, b, p) => a + (b - a) * p;
const out = (p) => (p >= 1 ? 1 : 1 - 2 ** (-10 * p));
const both = (p) => (p < 0.5 ? 4 * p ** 3 : 1 - (-2 * p + 2) ** 3 / 2);
const TICK =
  '<svg viewBox="0 0 24 24" fill="none" stroke="#111" stroke-width="4" stroke-linecap="round" stroke-linejoin="round"><path d="M4 12.5 9.5 18 20 6.5"/></svg>';
// The 17 checks that ran on commit 80aaa052, all green. "Slack Block Kit" is the one that validated nothing.
const names = [
  "Format",
  "Lint",
  "Public face",
  "API contract and client",
  "Helm chart",
  "Build",
  "Build documentation",
  "UI, console and Slack",
  "Distribution",
  "Container image",
  "Console screens (light)",
  "Console screens (dark)",
  "Test (platform)",
  "Test (rest)",
  "Test (httpapi)",
  "Test",
  "Slack Block Kit",
];
$("#checks ul").innerHTML = names
  .map((n) => `<li><span class="tick">${TICK}</span>${n}</li>`)
  .join("");
$("#one .tick").innerHTML = TICK;
const rows = [...document.querySelectorAll("#checks li")];
const LOG = "No projects matched the filters";
const ASK = "@humagen review please";
const show = (el, p, y = 34) => {
  el.style.opacity = p;
  el.style.transform = `translateY(${(1 - p) * y}px)`;
};
const typed = (s, t, a, b) => s.slice(0, Math.round(s.length * span(t, a, b)));

const draw = {
  checks(t) {
    let n = 0;
    rows.forEach((r, i) => {
      const p = out(span(t, 0.25 + i * 0.125, 0.7 + i * 0.125));
      // The last check stays lit while the others step back.
      r.style.opacity = i < rows.length - 1 ? p * mix(1, 0.22, both(span(t, 2.75, 3.15))) : p;
      r.style.transform = `translateX(${(1 - p) * 26}px)`;
      r.firstChild.style.scale = 0.4 + 0.6 * p;
      if (t >= 0.33 + i * 0.125) n = i + 1;
    });
    $("#checks b").textContent = n;
    show($("#checks .twist"), out(span(t, 2.75, 3.25)));
  },
  one(t) {
    show($("#one .row"), out(span(t, 0, 0.5)), 60);
    show($("#one .say"), out(span(t, 0.55, 1.05)));
  },
  zero(t) {
    const second = t >= 1.7;
    $("#zero .log-side").style.display = second ? "none" : "grid";
    $("#zero .num-side").style.display = second ? "grid" : "none";
    $("#zero .log").textContent = typed(LOG, t, 0.1, 0.95);
    const p = out(span(t, 1.7, 2.2));
    $("#zero .num").style.scale = mix(1.25, 1, p);
    $("#zero .num").style.opacity = p;
    show($("#zero .say"), out(span(t, 2.15, 2.65)));
  },
  line(t) {
    show($("#line .code"), out(span(t, 0, 0.5)));
    show($("#line .file"), out(span(t, 0, 0.5)));
    const m = $("#line mark");
    const p = out(span(t, 0.7, 1.1));
    m.style.background = `oklch(0.7 0.18 25 / ${28 * p}%)`;
    show($("#line .say"), out(span(t, 1, 1.5)));
  },
  ask(t) {
    show($("#ask .box"), out(span(t, 0, 0.5)), 60);
    $("#ask .typed").textContent = typed(ASK, t, 0.45, 1.75);
    $("#ask .caret").style.opacity = t < 1.8 || t % 0.8 < 0.45 ? 1 : 0;
    const press = Math.sin(span(t, 2.2, 2.5) * Math.PI);
    $("#ask .btn").style.scale = 1 - 0.07 * press;
    $("#ask .btn").style.opacity = t < 1.75 ? 0.4 : 1;
  },
  time(t) {
    // Asked at 02:52:47 and finished at 02:55:26: 2 minutes and 39 seconds.
    const s = Math.round(159 * (1 - (1 - span(t, 0.1, 1.1)) ** 3));
    $("#time .num").textContent = `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
    show($("#time .say"), out(span(t, 0.4, 0.9)));
  },
  review(t) {
    // The whole card first. Then the camera goes to the one finding that matters.
    const p = both(span(t, 1.7, 2.6));
    const z = mix(1.25, 1.4, p);
    const [cx, cy] = [mix(695, 654, p), mix(384, 562, p)];
    const card = $("#review .card");
    card.style.transform = `translate(${960 - cx * z}px, ${540 - cy * z + (1 - out(span(t, 0, 0.6))) * 90}px) scale(${z})`;
    card.style.opacity = out(span(t, 0, 0.45));
  },
  fix(t) {
    show($("#fix .file"), out(span(t, 0, 0.5)));
    show($("#fix .bad"), out(span(t, 0, 0.5)));
    show($("#fix .good"), out(span(t, 0.55, 1.05)));
    show($("#fix .say"), out(span(t, 1.1, 1.6)));
  },
  full(t) {
    $("#full .num").textContent = Math.round(162 * (1 - (1 - span(t, 0.1, 1.1)) ** 3));
    show($("#full .say"), out(span(t, 0.9, 1.4)));
  },
  end(t) {
    [...document.querySelectorAll("#end .mark i")].forEach((s, i) => {
      const [x, y] = [i % 2, i > 1 ? 1 : 0];
      const p = out(span(t, 0.05 + i * 0.09, 0.75 + i * 0.09));
      s.style.left = `${x * 112}px`;
      s.style.top = `${y * 112}px`;
      s.style.opacity = p;
      s.style.transform = `translate(${(x ? 1 : -1) * (1 - p) * 150}px, ${(y ? 1 : -1) * (1 - p) * 110}px)`;
    });
    show($("#end .big"), out(span(t, 0.6, 1.1)));
    show($("#end .say"), out(span(t, 1.05, 1.6)));
    show($("#end .free"), out(span(t, 1.5, 2.05)));
  },
};

function seek(t) {
  const now = order.findLast((k) => t >= at[k]) ?? order[0];
  for (const k of order) $(`#${k}`).style.display = k === now ? "block" : "none";
  draw[now](t - at[now]);
}
const ready = Promise.all([document.fonts.ready, $("#review img").decode()]);
seek(0);
window.film = { ready, seek, DURATION };
if (!navigator.webdriver) {
  const zero = performance.now();
  const tick = () => {
    seek(((performance.now() - zero) / 1000) % DURATION);
    requestAnimationFrame(tick);
  };
  ready.then(tick);
}
