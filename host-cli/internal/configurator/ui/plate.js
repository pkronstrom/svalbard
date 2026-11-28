// The standard editions as a mountain range: an engraving with one summit
// per edition, rising with its size. The labels are live HTML pinned to
// the summits, so they stay text and links.
import { el, gb } from "/app.js";

// Summits of art/editions-range.webp, left to right, as fractions of the
// image's width and height.
const SUMMITS = [[.074, .713], [.197, .638], [.317, .555], [.437, .467], [.558, .367], [.680, .272], [.806, .159], [.923, .030]];
// Room above the image for the tallest summit's label, as a fraction of
// the image's height.
const HEADROOM = .26;

function summit(i, n) {
  if (n === SUMMITS.length) return SUMMITS[i];
  const t = n > 1 ? i / (n - 1) : 1; // another count of editions: along the range's slope
  return [.074 + t * (.923 - .074), .713 - t * (.713 - .030)];
}

// editionsPlate pins presets to the summits, each label linking through
// onPick.
export function editionsPlate(presets, onPick) {
  const n = presets.length;
  return el("div", { class: "plate-range", style: `--headroom:${HEADROOM}` },
    el("img", { src: "/art/editions-range.webp", alt: "", width: 1800, height: 600, decoding: "async" }),
    presets.map((p, i) => {
      const [x, y] = summit(i, n);
      return el("a", { class: "peak-label", href: "#", style: `left:${x * 100}%;top:${((HEADROOM + y) / (1 + HEADROOM)) * 100}%`,
        onclick: (e) => { e.preventDefault(); onPick(p); } },
        el("span", { class: "name" }, p.Label || p.Name), el("span", { class: "size" }, gb(p.TargetGB)), el("span", { class: "leader", "aria-hidden": "true" }));
    }));
}
