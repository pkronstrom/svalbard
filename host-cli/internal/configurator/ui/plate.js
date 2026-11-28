// The standard editions as a mountain range: an engraving with one summit
// per edition, rising with its size. The labels are live HTML pinned to
// the summits, so they stay text and links.
import { el, gb } from "/app.js";

// Summits of art/editions-range.webp, left to right, as fractions of the
// image's width and height.
const SUMMITS = [[.064, .749], [.156, .688], [.242, .628], [.329, .568], [.415, .511], [.500, .448], [.587, .376], [.678, .290], [.767, .214], [.856, .130], [.945, .035]];
// Room above the image for the tallest summit's label, as a fraction of
// the image's height.
const HEADROOM = .26;

function summit(i, n) {
  if (n === SUMMITS.length) return SUMMITS[i];
  const t = n > 1 ? i / (n - 1) : 1; // another count of editions: along the range's slope
  return [.064 + t * (.945 - .064), .749 - t * (.749 - .035)];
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
