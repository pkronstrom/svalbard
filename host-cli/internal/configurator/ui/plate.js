// The standard editions as a mountain range: one engraved peak per edition,
// rising with its size. The drawing is generated; the labels are live HTML
// laid over it, so they stay text and links.
import { el, gb } from "/app.js";

const W = 1000, H = 440, BASE = 372;
const NS = "http://www.w3.org/2000/svg";

function svg(tag, attrs = {}, ...children) {
  const node = document.createElementNS(NS, tag);
  for (const [k, v] of Object.entries(attrs)) node.setAttribute(k, v);
  node.append(...children);
  return node;
}

// A small deterministic random source, so the range is the same each visit.
function random(seed) {
  return () => (seed = (seed * 16807) % 2147483647) / 2147483647;
}

// slope walks from a to b in steps, jittering across the line.
function slope(a, b, steps, rough, rand) {
  const out = [];
  for (let i = 1; i < steps; i++) {
    const t = i / steps;
    const j = (rand() - .5) * rough * Math.sin(Math.PI * t);
    out.push([a[0] + (b[0] - a[0]) * t + j, a[1] + (b[1] - a[1]) * t + j * .6]);
  }
  return out;
}

const path = (pts) => "M" + pts.map((p) => p[0].toFixed(1) + " " + p[1].toFixed(1)).join(" L") + " Z";

// peak draws one mountain: a paper-filled silhouette, a hatched shadow
// face, and a few crest lines on the lit face.
function peak(i, x, y, half, rand) {
  const left = [x - half, BASE], top = [x, y], right = [x + half * 1.08, BASE];
  const up = slope(left, top, 14, 26, rand);
  const down = slope(top, right, 14, 30, rand);
  const foot = [x + half * .22, BASE];
  const id = "shade-" + i;
  const g = svg("g", { class: "peak" });
  g.append(
    svg("clipPath", { id }, svg("path", { d: path([top, ...down, right, foot]) })),
    svg("path", { d: path([left, ...up, top, ...down, right]), class: "fill" }),
    svg("rect", { x: x - half, y, width: half * 2.2, height: BASE - y, "clip-path": `url(#${id})`, fill: "url(#hatch)" }),
  );
  // Crest lines running down the lit face.
  for (let k = 0; k < 3 + Math.round(half / 60); k++) {
    const t = .18 + rand() * .55;
    const start = [x - (x - left[0]) * t * .35, y + (BASE - y) * t * .5];
    const end = [start[0] - half * (.25 + rand() * .3), start[1] + (BASE - y) * (.25 + rand() * .2)];
    g.append(svg("path", { d: "M" + [start, ...slope(start, end, 5, 10, rand), end].map((p) => p.join(" ")).join(" L"), class: "crest" }));
  }
  g.append(svg("path", { d: "M" + [left, ...up, top, ...down, right].map((p) => p[0].toFixed(1) + " " + p[1].toFixed(1)).join(" L"), class: "ridge" }));
  return g;
}

// editionsPlate draws presets as peaks, each label linking through onPick.
export function editionsPlate(presets, onPick) {
  const rand = random(20261128);
  const n = presets.length;
  const drawing = svg("svg", { viewBox: `0 0 ${W} ${H}`, class: "range", "aria-hidden": "true" },
    svg("defs", {}, svg("pattern", { id: "hatch", width: 5, height: 5, patternUnits: "userSpaceOnUse", patternTransform: "rotate(-62)" },
      svg("line", { x1: 0, y1: 0, x2: 0, y2: 5, class: "hatch" }))));
  // A low far ridge behind the range.
  const far = [[0, BASE - 18], ...slope([0, BASE - 18], [W, BASE - 34], 40, 22, rand), [W, BASE - 34], [W, BASE], [0, BASE]];
  drawing.append(svg("path", { d: path(far), class: "far" }));
  const labels = [];
  presets.forEach((p, i) => {
    const t = n > 1 ? i / (n - 1) : 1;
    const x = 70 + t * (W - 150);
    const y = BASE - (70 + Math.pow(t, .9) * 240);
    const half = 70 + t * 95;
    drawing.append(peak(i, x, y, half, rand));
    drawing.append(svg("line", { x1: x, y1: y - 6, x2: x, y2: y - 44, class: "leader" }), svg("circle", { cx: x, cy: y - 48, r: 3.5, class: "pin" }));
    labels.push(el("a", { class: "peak-label", href: "#", style: `left:${(x / W) * 100}%;top:${((y - 54) / H) * 100}%`,
      onclick: (e) => { e.preventDefault(); onPick(p); } },
      el("span", { class: "name" }, p.Label || p.Name), el("span", { class: "size" }, gb(p.TargetGB))));
  });
  // Water lines along the foot of the range.
  for (let k = 0; k < 7; k++) {
    const y = BASE + 6 + k * 7;
    const x0 = 20 + rand() * 120, x1 = W - 20 - rand() * 160;
    drawing.append(svg("path", { d: `M${x0} ${y} L${x1} ${y}`, class: "water", "stroke-dasharray": `${30 + rand() * 60} ${4 + rand() * 10}` }));
  }
  return el("div", { class: "plate-range" }, drawing, labels);
}
