// Print: a true-scale map page. The frame on the map is the page's ground
// footprint (paper size times scale), centred on the view; a hidden map
// renders it at print resolution and the page is assembled here as a PDF,
// with nothing fetched from anywhere.
import { addPatterns } from "/maps.js";
import { tm35, lonLat } from "/geo.js";

const papers = {A5: [148, 210], A4: [210, 297], A3: [297, 420], Letter: [215.9, 279.4]};
const scales = [10000, 20000, 25000, 50000, 100000, 250000];
const margin = 10, footer = 24; // millimetres
const settings = {paper: "A4", landscape: false, scale: 25000, grid: true, title: ""};
let maps, api, picking, busy = false;
// What the last render measured, for checking the scale: the rendered
// distance of one ground kilometre at the centre, in millimetres.
export let lastRender;

const earth = 6378137;
const toMercator = ([lon, lat]) => [earth * lon * Math.PI / 180, earth * Math.log(Math.tan(Math.PI / 4 + lat * Math.PI / 360))];
const fromMercator = ([x, y]) => [x / earth * 180 / Math.PI, (2 * Math.atan(Math.exp(y / earth)) - Math.PI / 2) * 180 / Math.PI];

// The map area of the page in millimetres, inside the margins and above the
// footer.
function mapArea() {
  let [w, h] = papers[settings.paper];
  if (settings.landscape) [w, h] = [h, w];
  return {paper: [w, h], map: [w - 2 * margin, h - 2 * margin - footer]};
}

// The frame's corners for a page centred at center: ground metres become Web
// Mercator metres by the scale factor at the centre's latitude.
function frame(center) {
  const [w, h] = mapArea().map;
  const k = 1 / Math.cos(center.lat * Math.PI / 180);
  const [cx, cy] = toMercator([center.lng, center.lat]);
  const hw = w / 1000 * settings.scale / 2 * k, hh = h / 1000 * settings.scale / 2 * k;
  return [fromMercator([cx - hw, cy - hh]), fromMercator([cx + hw, cy + hh])];
}

export function attach(view, extensionApi) {
  maps = view;
  api = extensionApi;
  const map = maps.map;
  map.addSource("print-frame", {type: "geojson", data: {type: "FeatureCollection", features: []}});
  map.addLayer({id: "print-frame-shade", type: "fill", source: "print-frame", filter: ["==", ["get", "part"], "outside"], paint: {"fill-color": "#171b1c", "fill-opacity": 0.18}});
  map.addLayer({id: "print-frame-line", type: "line", source: "print-frame", filter: ["==", ["get", "part"], "page"], paint: {"line-color": "#806a48", "line-width": 2, "line-dasharray": [4, 2]}});
  api.tabs.push({id: "print", label: "Print", render});
  api.tapHandlers.push(tapForFit);
  map.on("move", () => { if (active()) drawFrame(); });
  document.getElementById("map-tabs").addEventListener("click", () => setTimeout(drawFrame));
}

function active() {
  return document.querySelector("#map-tab-print[aria-selected=true]") !== null;
}

function drawFrame() {
  const source = maps.map.getSource("print-frame");
  if (!active()) { source.setData({type: "FeatureCollection", features: []}); return; }
  const [[w, s], [e, n]] = frame(maps.map.getCenter());
  const ring = [[w, s], [e, s], [e, n], [w, n], [w, s]];
  source.setData({type: "FeatureCollection", features: [
    {type: "Feature", properties: {part: "outside"}, geometry: {type: "Polygon", coordinates: [[[-179, -85], [179, -85], [179, 85], [-179, 85], [-179, -85]], ring.slice().reverse()]}},
    {type: "Feature", properties: {part: "page"}, geometry: {type: "LineString", coordinates: ring}}]});
}

// Two taps mark a rectangle; the page takes the orientation and the largest
// scale whose frame holds it.
function tapForFit(lngLat) {
  if (!picking) return false;
  picking.push(lngLat);
  if (picking.length < 2) { api.refresh(); return true; }
  const [a, b] = picking;
  picking = undefined;
  const center = {lng: (a.lng + b.lng) / 2, lat: (a.lat + b.lat) / 2};
  const cos = Math.cos(center.lat * Math.PI / 180);
  const width = Math.abs(toMercator([a.lng, a.lat])[0] - toMercator([b.lng, b.lat])[0]) * cos;
  const height = Math.abs(toMercator([a.lng, a.lat])[1] - toMercator([b.lng, b.lat])[1]) * cos;
  settings.landscape = width > height;
  const [w, h] = mapArea().map;
  const needed = Math.max(width / (w / 1000), height / (h / 1000));
  settings.scale = scales.find(scale => scale >= needed) || scales.at(-1);
  maps.map.jumpTo({center: [center.lng, center.lat]});
  drawFrame();
  api.refresh();
  return true;
}

function render(panel) {
  const node = api.node;
  panel.replaceChildren();
  const section = node("section", "map-group print-settings");
  const field = (label, control) => { const row = node("label", "print-field"); row.append(node("span", "", label), control); return row; };
  const select = (options, value, onChange, label) => {
    const element = node("select");
    element.setAttribute("aria-label", label);
    for (const [key, text] of options) element.append(new Option(text, key));
    element.value = String(value);
    element.addEventListener("change", () => { onChange(element.value); drawFrame(); api.refresh(); });
    return element;
  };
  section.append(node("h3", "map-group-title", "Page"),
    field("Paper", select(Object.keys(papers).map(p => [p, p]), settings.paper, v => { settings.paper = v; }, "Paper")),
    field("Orientation", select([["portrait", "Portrait"], ["landscape", "Landscape"]], settings.landscape ? "landscape" : "portrait", v => { settings.landscape = v === "landscape"; }, "Orientation")),
    field("Scale", select(scales.map(s => [s, "1:" + s.toLocaleString("fi-FI")]), settings.scale, v => { settings.scale = Number(v); }, "Scale")));
  const title = node("input");
  title.value = settings.title;
  title.placeholder = "Title (optional)";
  title.setAttribute("aria-label", "Title");
  title.addEventListener("change", () => { settings.title = title.value; });
  const grid = node("input");
  grid.type = "checkbox";
  grid.checked = settings.grid;
  grid.addEventListener("change", () => { settings.grid = grid.checked; });
  const gridRow = node("label", "map-grid");
  gridRow.append(grid, node("span", "", "ETRS-TM35FIN grid"));
  section.append(field("Title", title), gridRow);
  const [w, h] = mapArea().map;
  const km = v => (v * settings.scale / 1e6).toLocaleString(undefined, {maximumFractionDigits: 1});
  section.append(node("p", "map-layer-about", `The frame covers ${km(w)} × ${km(h)} km. Pan the map to place it; visible layers and pins print as shown.`));
  const fit = api.node("button", "text-button", picking ? `Tap the ${picking.length ? "opposite" : "first"} corner on the map…` : "Fit to an area: tap two corners");
  fit.type = "button";
  fit.addEventListener("click", () => { picking = picking ? undefined : []; api.refresh(); });
  section.append(fit);
  const actions = node("div", "pins-tools");
  const pdf = node("button", "button primary", busy ? "Rendering…" : "Save PDF");
  const png = node("button", "button secondary", "Save PNG");
  pdf.type = png.type = "button";
  pdf.disabled = png.disabled = busy;
  pdf.addEventListener("click", () => run("pdf"));
  png.addEventListener("click", () => run("png"));
  actions.append(pdf, png);
  section.append(actions);
  panel.append(section);
  setTimeout(drawFrame);
}

async function run(kind) {
  busy = true;
  api.refresh();
  try {
    const page = await renderPage();
    const name = (settings.title || "map").replace(/[^\p{L}\p{N} _-]+/gu, "").trim() || "map";
    if (kind === "png") api.download(name + ".png", "image/png", page.png);
    else api.download(name + ".pdf", "application/pdf", pdfDocument(page));
  } catch (error) {
    api.report("Not printed: " + error.message);
  } finally {
    busy = false;
    api.refresh();
  }
}

// renderPage draws the frame in a hidden map at print resolution.
async function renderPage() {
  const center = maps.map.getCenter();
  const {paper, map: [w, h]} = mapArea();
  const gl = maps.map.getCanvas().getContext("webgl2") || maps.map.getCanvas().getContext("webgl");
  const limit = Math.min(gl?.getParameter(gl.MAX_RENDERBUFFER_SIZE) || 4096, 8192);
  let dpi = 300;
  while (dpi > 100 && Math.max(w, h) / 25.4 * dpi > limit) dpi -= 50;
  const cssWidth = w / 25.4 * 96, cssHeight = h / 25.4 * 96;
  const container = document.createElement("div");
  container.style.cssText = `position:fixed;left:-100000px;top:0;width:${cssWidth}px;height:${cssHeight}px`;
  document.body.append(container);
  // Ground metres per CSS pixel at the centre, and the zoom that gives it on
  // MapLibre's 512-pixel world.
  const metresPerPixel = settings.scale * 0.0254 / 96;
  const zoom = Math.log2(40075016.686 * Math.cos(center.lat * Math.PI / 180) / 512 / metresPerPixel);
  const style = maps.map.getStyle();
  style.layers = style.layers.filter(layer => !layer.id.startsWith("print-frame") && !layer.id.startsWith("pins-draft"));
  if (settings.grid) addGrid(style, center, w, h);
  const printMap = new maplibregl.Map({container, style, center, zoom, interactive: false, attributionControl: false,
    pixelRatio: dpi / 96, preserveDrawingBuffer: true, fadeDuration: 0, canvasContextAttributes: {preserveDrawingBuffer: true}});
  addPatterns(printMap);
  try {
    await new Promise((resolve, reject) => {
      const timer = setTimeout(() => reject(Error("the map took too long to draw")), 60000);
      printMap.once("idle", () => { clearTimeout(timer); resolve(); });
    });
    // Measure the scale the page really has: one ground kilometre east of
    // the centre, in millimetres on paper.
    const east = fromMercator([toMercator([center.lng, center.lat])[0] + 1000 / Math.cos(center.lat * Math.PI / 180), toMercator([center.lng, center.lat])[1]]);
    const a = printMap.project([center.lng, center.lat]), b = printMap.project(east);
    const mmPerKm = Math.hypot(b.x - a.x, b.y - a.y) / 96 * 25.4;
    const canvas = printMap.getCanvas();
    const jpeg = await new Promise(resolve => canvas.toBlob(resolve, "image/jpeg", 0.9));
    const png = await new Promise(resolve => canvas.toBlob(resolve, "image/png"));
    // Web Mercator keeps the scale exact only at the centre's latitude.
    const [[, south], [, north]] = frame(center);
    const drift = Math.max(...[south, north].map(lat => Math.abs(Math.cos(center.lat * Math.PI / 180) / Math.cos(lat * Math.PI / 180) - 1))) * 100;
    lastRender = {mmPerKm, dpi, scale: settings.scale, width: canvas.width, height: canvas.height, paper};
    return {jpeg: new Uint8Array(await jpeg.arrayBuffer()), png, pixels: [canvas.width, canvas.height], dpi, drift, center, paper, w, h,
      layers: maps.archives.filter(a => a.visible).map(a => a.config), mmPerKm};
  } finally {
    printMap.remove();
    container.remove();
  }
}

// addGrid draws ETRS-TM35FIN grid lines, every kilometre at 1:25 000 and
// coarser at smaller scales, labelled in kilometres.
function addGrid(style, center, w, h) {
  const step = settings.scale <= 25000 ? 1000 : settings.scale <= 50000 ? 2000 : settings.scale <= 100000 ? 5000 : 10000;
  const [[west, south], [east, north]] = frame(center);
  const corners = [[west, south], [east, south], [east, north], [west, north]].map(([lon, lat]) => tm35(lon, lat));
  const [minE, maxE] = [Math.min(...corners.map(c => c[0])), Math.max(...corners.map(c => c[0]))];
  const [minN, maxN] = [Math.min(...corners.map(c => c[1])), Math.max(...corners.map(c => c[1]))];
  const features = [];
  const line = (points, label) => features.push({type: "Feature", properties: {label}, geometry: {type: "LineString", coordinates: points.map(([e, n]) => lonLat(e, n))}});
  for (let e = Math.ceil(minE / step) * step; e <= maxE; e += step) {
    const points = [];
    for (let n = minN; n <= maxN; n += (maxN - minN) / 16) points.push([e, n]);
    line(points, String(Math.round(e / 1000)));
  }
  for (let n = Math.ceil(minN / step) * step; n <= maxN; n += step) {
    const points = [];
    for (let e = minE; e <= maxE; e += (maxE - minE) / 16) points.push([e, n]);
    line(points, String(Math.round(n / 1000)));
  }
  style.sources["print-grid"] = {type: "geojson", data: {type: "FeatureCollection", features}};
  style.layers.push({id: "print-grid", type: "line", source: "print-grid", paint: {"line-color": "#1f4f8f", "line-width": 0.6, "line-opacity": 0.7}},
    {id: "print-grid-labels", type: "symbol", source: "print-grid", layout: {"text-field": ["get", "label"], "text-font": ["Plex Mono Regular"], "text-size": 9,
      "symbol-placement": "line", "symbol-spacing": 260}, paint: {"text-color": "#1f4f8f", "text-halo-color": "#f7f7f2", "text-halo-width": 1.2}});
}

// ── PDF ───────────────────────────────────────────────────────────────
// One page: the map as a JPEG image and the furniture as text and lines in
// Helvetica, which every PDF reader has.
const pt = mm => mm / 25.4 * 72;
function latin1(text) {
  const chars = {"–": 0x96, "—": 0x97, "’": 0x92, "“": 0x93, "”": 0x94, "•": 0x95, "…": 0x85, "€": 0x80, "š": 0x9a, "Š": 0x8a, "ž": 0x9e, "Ž": 0x8e};
  let out = "";
  for (const c of String(text)) {
    const code = chars[c] ?? c.charCodeAt(0);
    const byte = code <= 255 ? code : 63;
    out += byte === 40 || byte === 41 || byte === 92 ? "\\" + String.fromCharCode(byte) : String.fromCharCode(byte);
  }
  return out;
}

export function pdfDocument(page) {
  const [W, H] = page.paper.map(pt);
  const ops = [];
  const text = (x, y, size, value) => ops.push(`BT /F1 ${size} Tf ${x.toFixed(2)} ${y.toFixed(2)} Td (${latin1(value)}) Tj ET`);
  const mapX = pt(margin), mapY = pt(margin + footer), mapW = pt(page.w), mapH = pt(page.h);
  ops.push(`q ${mapW.toFixed(2)} 0 0 ${mapH.toFixed(2)} ${mapX.toFixed(2)} ${mapY.toFixed(2)} cm /Im1 Do Q`);
  ops.push(`0.4 w ${mapX.toFixed(2)} ${mapY.toFixed(2)} ${mapW.toFixed(2)} ${mapH.toFixed(2)} re S`);
  // North arrow in the map's top right corner: the page's top is true north.
  const ax = mapX + mapW - pt(8), ay = mapY + mapH - pt(14);
  ops.push(`1 1 1 rg ${(ax - pt(4)).toFixed(2)} ${(ay - pt(2)).toFixed(2)} ${pt(8).toFixed(2)} ${pt(13).toFixed(2)} re f 0 0 0 rg`);
  ops.push(`${ax.toFixed(2)} ${(ay + pt(9)).toFixed(2)} m ${(ax - pt(2.5)).toFixed(2)} ${ay.toFixed(2)} l ${ax.toFixed(2)} ${(ay + pt(2.5)).toFixed(2)} l ${(ax + pt(2.5)).toFixed(2)} ${ay.toFixed(2)} l f`);
  text(ax - pt(1.3), ay + pt(10), 8, "N");
  // Scale bar: about 40 mm, rounded to 1, 2 or 5 times a power of ten metres.
  const target = 40 / 1000 * settings.scale;
  const power = 10 ** Math.floor(Math.log10(target));
  const ground = [1, 2, 5, 10].map(f => f * power).reduce((best, v) => Math.abs(v - target) < Math.abs(best - target) ? v : best);
  const barMM = ground * 1000 / settings.scale;
  const bx = pt(margin), by = pt(margin + footer - 8), segment = pt(barMM / 4);
  for (let i = 0; i < 4; i++) ops.push(`${i % 2 ? "1 1 1" : "0 0 0"} rg 0 0 0 RG 0.4 w ${(bx + i * segment).toFixed(2)} ${by.toFixed(2)} ${segment.toFixed(2)} ${pt(1.6).toFixed(2)} re B`);
  ops.push("0 0 0 rg");
  const metres = v => v >= 1000 ? (v / 1000).toLocaleString("en") + " km" : v + " m";
  text(bx, by - pt(3.2), 7, "0");
  text(bx + pt(barMM) - pt(3), by - pt(3.2), 7, metres(ground));
  text(bx + pt(barMM) + pt(4), by, 9, "1:" + settings.scale.toLocaleString("fi-FI"));
  const title = settings.title || "Map";
  text(pt(margin), pt(margin + footer - 15), 11, title);
  const date = new Date().toISOString().slice(0, 10);
  const centre = `${page.center.lat.toFixed(5)} N ${page.center.lng.toFixed(5)} E`;
  const grid = settings.grid ? `Grid ETRS-TM35FIN, ${settings.scale <= 25000 ? 1 : settings.scale <= 50000 ? 2 : settings.scale <= 100000 ? 5 : 10} km. ` : "";
  text(pt(margin), pt(margin + footer - 19.5), 7, `${date}. Centre ${centre}. ${grid}Scale exact at the centre; up to ${page.drift.toFixed(2)} % off at the top and bottom edges (Web Mercator). Printed at ${page.dpi} dpi.`);
  const legend = page.layers.map(l => l.name).join(" · ");
  const sources = [...new Set(page.layers.map(l => l.attribution).filter(Boolean))].join("; ");
  // Footer lines, from the map's lower edge (34 mm up the page) down.
  text(pt(margin), pt(margin + footer - 22), 6, ("Layers: " + legend).slice(0, 190));
  text(pt(margin), pt(margin + footer - 24.5), 6, ("Sources: " + sources).slice(0, 200));
  const content = ops.join("\n");

  const parts = [];
  const offsets = [];
  let length = 0;
  const push = chunk => { const bytes = typeof chunk === "string" ? latin1Bytes(chunk) : chunk; parts.push(bytes); length += bytes.length; };
  const object = (n, body, stream) => {
    offsets[n] = length;
    if (stream) {
      push(`${n} 0 obj\n${body}\nstream\n`);
      push(stream);
      push("\nendstream\nendobj\n");
    } else push(`${n} 0 obj\n${body}\nendobj\n`);
  };
  push("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n");
  object(1, "<< /Type /Catalog /Pages 2 0 R >>");
  object(2, "<< /Type /Pages /Kids [3 0 R] /Count 1 >>");
  object(3, `<< /Type /Page /Parent 2 0 R /MediaBox [0 0 ${W.toFixed(2)} ${H.toFixed(2)}] /Resources << /Font << /F1 4 0 R >> /XObject << /Im1 5 0 R >> >> /Contents 6 0 R >>`);
  object(4, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>");
  object(5, `<< /Type /XObject /Subtype /Image /Width ${page.pixels[0]} /Height ${page.pixels[1]} /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /DCTDecode /Length ${page.jpeg.length} >>`, page.jpeg);
  const contentBytes = latin1Bytes(content);
  object(6, `<< /Length ${contentBytes.length} >>`, contentBytes);
  const xref = length;
  let table = `xref\n0 7\n0000000000 65535 f \n`;
  for (let n = 1; n <= 6; n++) table += String(offsets[n]).padStart(10, "0") + " 00000 n \n";
  push(table + `trailer\n<< /Size 7 /Root 1 0 R >>\nstartxref\n${xref}\n%%EOF\n`);
  return new Blob(parts, {type: "application/pdf"});
}

function latin1Bytes(text) {
  const bytes = new Uint8Array(text.length);
  for (let i = 0; i < text.length; i++) bytes[i] = text.charCodeAt(i) & 0xff;
  return bytes;
}
