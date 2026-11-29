// Pins: the person's own places, areas and lines on the map, kept as GeoJSON
// collections in the drive's workspace/maps/ folder. A save names the version
// it started from; if another tool changed the file meanwhile, the edit stays
// here and can be saved as a copy.
import { download } from "/maps.js";

const kinds = {pin: "Pin", area: "Area", line: "Line", route: "Route"};
const ink = "#806a48", ochre = "#b5562f";

let maps, api;
let list = [];            // collection summaries from the drive
const open = new Map();   // name -> {version, data, visible, conflict}
let active = "";          // the collection the panel shows
let drawing;              // {kind, points}
let focusFeature;         // a feature id whose name field takes focus

async function call(path, body) {
  const response = await fetch(path, body === undefined ? {} : {
    method: "POST",
    headers: {"Content-Type": "application/json", "X-Svalbard-Request": "1"},
    body: JSON.stringify(body)
  });
  const text = await response.text();
  let data;
  try { data = JSON.parse(text); } catch { data = {error: text.trim()}; }
  if (!response.ok) {
    const error = Error(data.error || text.trim() || response.statusText);
    error.status = response.status;
    throw error;
  }
  return data;
}
const collectionPath = name => "/api/maps/collections/" + encodeURIComponent(name);

export async function attach(view, extensionApi) {
  maps = view;
  api = extensionApi;
  const map = maps.map;
  map.addSource("pins", {type: "geojson", data: {type: "FeatureCollection", features: []}});
  map.addSource("pins-draft", {type: "geojson", data: {type: "FeatureCollection", features: []}});
  const polygons = ["==", ["geometry-type"], "Polygon"], lines = ["==", ["geometry-type"], "LineString"], points = ["==", ["geometry-type"], "Point"];
  map.addLayer({id: "pins-area", type: "fill", source: "pins", filter: polygons, paint: {"fill-color": ochre, "fill-opacity": 0.12}});
  map.addLayer({id: "pins-outline", type: "line", source: "pins", filter: ["any", polygons, lines],
    paint: {"line-color": ["case", ["==", ["get", "kind"], "route"], "#35585e", ochre], "line-width": ["case", ["==", ["get", "kind"], "route"], 4, 2],
      "line-dasharray": ["case", ["==", ["get", "kind"], "route"], ["literal", [1, 0]], ["literal", [3, 2]]]}});
  map.addLayer({id: "pins-point", type: "circle", source: "pins", filter: points,
    paint: {"circle-color": ochre, "circle-radius": 6, "circle-stroke-color": "#f7f7f2", "circle-stroke-width": 2}});
  map.addLayer({id: "pins-label", type: "symbol", source: "pins", filter: ["any", points, polygons],
    layout: {"text-field": ["get", "name"], "text-font": ["EB Garamond Italic"], "text-size": 13, "text-offset": [0, 1.1], "text-anchor": "top", "text-optional": true},
    paint: {"text-color": ink, "text-halo-color": "#f7f7f2", "text-halo-width": 1.4}});
  map.addLayer({id: "pins-draft-line", type: "line", source: "pins-draft", paint: {"line-color": ochre, "line-width": 2, "line-dasharray": [1, 1]}});
  map.addLayer({id: "pins-draft-point", type: "circle", source: "pins-draft", filter: points, paint: {"circle-color": "#f7f7f2", "circle-radius": 4, "circle-stroke-color": ochre, "circle-stroke-width": 2}});

  api.tabs.push({id: "pins", label: "Pins", render});
  api.cardActions.push({label: "⚑ Pin", run: pinHere});
  api.tapHandlers.push(tapWhileDrawing);
  document.addEventListener("keydown", event => {
    if (event.key === "Escape" && drawing) { drawing = undefined; redrawDraft(); api.refresh(); }
  });
  await refreshList();
  for (const summary of list) if (!summary.problem) await load(summary.name, true);
  redraw();
}

async function refreshList() {
  try { list = await call("/api/maps/collections"); }
  catch (error) { api.report("Your map collections could not be listed: " + error.message); list = []; }
}

async function load(name, visible) {
  const file = await call(collectionPath(name));
  const previous = open.get(name);
  open.set(name, {version: file.version, data: file.collection, visible: previous?.visible ?? visible, conflict: false});
  return open.get(name);
}

function redraw() {
  const features = [];
  for (const [name, entry] of open) {
    if (!entry.visible) continue;
    for (const feature of entry.data.features || []) {
      features.push({...feature, properties: {...feature.properties, kind: feature.properties?.kind || kindOf(feature), name: feature.properties?.name || "", collection: name}});
    }
  }
  maps.map.getSource("pins").setData({type: "FeatureCollection", features});
}
function kindOf(feature) {
  const type = feature.geometry?.type || "";
  return /Polygon/.test(type) ? "area" : /LineString/.test(type) ? "line" : "pin";
}

// save writes one open collection and says whether it was written; a
// refused save keeps the edit here.
async function save(name) {
  const entry = open.get(name);
  let written = false;
  try {
    const reply = await call(collectionPath(name), {version: entry.version, collection: entry.data});
    entry.version = reply.version;
    entry.conflict = false;
    written = true;
  } catch (error) {
    if (error.status === 409) entry.conflict = true;
    else api.report("Not saved: " + error.message);
  }
  await refreshList();
  redraw();
  api.refresh();
  return written;
}

async function create(name, data = {type: "FeatureCollection", features: []}) {
  const reply = await call(collectionPath(name), {version: "", collection: data});
  open.set(name, {version: reply.version, data, visible: true, conflict: false});
  active = name;
  await refreshList();
  redraw();
}

function freeName(base) {
  const taken = new Set(list.map(c => c.name.toLowerCase()));
  if (!taken.has(base.toLowerCase())) return base;
  for (let i = 2; ; i++) if (!taken.has((base + " " + i).toLowerCase())) return base + " " + i;
}

function newID() {
  return crypto.randomUUID?.() || String(Date.now()) + Math.random().toString(16).slice(2);
}

// ── From the card ──────────────────────────────────────────────────────
async function pinHere(lngLat, hit) {
  try {
    if (!active || !open.has(active)) {
      const existing = list.find(c => c.name === "Pins" && !c.problem);
      if (existing) { active = "Pins"; if (!open.has("Pins")) await load("Pins", true); }
      else await create(freeName("Pins"));
    }
    const properties = {name: hit?.feature?.properties?.name || hit?.feature?.properties?.nimi || "Pin", kind: "pin", note: "", created: new Date().toISOString()};
    if (hit) {
      properties.layer = hit.archive.config.name;
      for (const [key, value] of Object.entries(hit.feature.properties || {})) {
        if (!(key in properties) && !/^(_|tippecanoe)/.test(key) && value !== null && value !== "") properties[key] = value;
      }
    }
    const feature = {type: "Feature", id: newID(), geometry: {type: "Point", coordinates: [round(lngLat.lng), round(lngLat.lat)]}, properties};
    open.get(active).data.features.push(feature);
    open.get(active).visible = true;
    await save(active);
    // The new pin's name takes focus, ready to be named.
    focusFeature = feature.id;
    api.showTab("pins");
  } catch (error) {
    api.report("Not pinned: " + error.message);
  }
}
const round = value => Math.round(value * 1e6) / 1e6;

// ── Drawing areas and lines ────────────────────────────────────────────
function tapWhileDrawing(lngLat) {
  if (!drawing) return false;
  drawing.points.push([round(lngLat.lng), round(lngLat.lat)]);
  redrawDraft();
  api.refresh();
  return true;
}
function redrawDraft() {
  const features = [];
  if (drawing) {
    const ring = drawing.kind === "area" && drawing.points.length > 2 ? [...drawing.points, drawing.points[0]] : drawing.points;
    if (ring.length > 1) features.push({type: "Feature", geometry: {type: "LineString", coordinates: ring}, properties: {}});
    for (const point of drawing.points) features.push({type: "Feature", geometry: {type: "Point", coordinates: point}, properties: {}});
  }
  maps.map.getSource("pins-draft").setData({type: "FeatureCollection", features});
}
async function finishDrawing() {
  const {kind, points} = drawing;
  drawing = undefined;
  redrawDraft();
  const geometry = kind === "area" ? {type: "Polygon", coordinates: [[...points, points[0]]]} : {type: "LineString", coordinates: points};
  const feature = {type: "Feature", id: newID(), geometry, properties: {name: kinds[kind], kind, note: "", created: new Date().toISOString()}};
  open.get(active).data.features.push(feature);
  await save(active);
  focusFeature = feature.id;
  api.refresh();
}

// ── Export ─────────────────────────────────────────────────────────────
const escapeXML = text => String(text).replace(/[<>&"']/g, c => ({"<": "&lt;", ">": "&gt;", "&": "&amp;", '"': "&quot;", "'": "&apos;"}[c]));
// gpx turns pins into waypoints and lines, routes and area outlines into tracks.
export function gpx(name, collection) {
  const points = [], tracks = [];
  const point = ([lon, lat]) => `lat="${lat}" lon="${lon}"`;
  for (const feature of collection.features || []) {
    const title = escapeXML(feature.properties?.name || "");
    const note = feature.properties?.note ? `<desc>${escapeXML(feature.properties.note)}</desc>` : "";
    const g = feature.geometry || {};
    const lines = g.type === "LineString" ? [g.coordinates] : g.type === "MultiLineString" ? g.coordinates
      : g.type === "Polygon" ? [g.coordinates[0]] : g.type === "MultiPolygon" ? g.coordinates.map(p => p[0]) : [];
    if (g.type === "Point") points.push(`  <wpt ${point(g.coordinates)}><name>${title}</name>${note}</wpt>`);
    if (g.type === "MultiPoint") for (const c of g.coordinates) points.push(`  <wpt ${point(c)}><name>${title}</name>${note}</wpt>`);
    for (const line of lines) {
      tracks.push(`  <trk><name>${title}</name>${note}<trkseg>${line.map(c => `<trkpt ${point(c)}/>`).join("")}</trkseg></trk>`);
    }
  }
  return `<?xml version="1.0" encoding="UTF-8"?>\n<gpx version="1.1" creator="Svalbard" xmlns="http://www.topografix.com/GPX/1/1">\n  <metadata><name>${escapeXML(name)}</name></metadata>\n${[...points, ...tracks].join("\n")}\n</gpx>\n`;
}

// ── The Pins tab ───────────────────────────────────────────────────────
function button(label, onClick, className = "text-button") {
  const element = api.node("button", className, label);
  element.type = "button";
  element.addEventListener("click", onClick);
  return element;
}

function render(panel) {
  const node = api.node;
  panel.replaceChildren();
  const section = node("section", "map-group");
  section.append(node("h3", "map-group-title", "Collections"));
  const form = node("form", "pins-new");
  const input = node("input");
  input.placeholder = "New collection";
  input.setAttribute("aria-label", "New collection name");
  input.maxLength = 63;
  form.append(input, button("Create", () => {}, "button secondary"));
  form.lastChild.type = "submit";
  form.addEventListener("submit", async event => {
    event.preventDefault();
    const name = input.value.trim();
    if (!name) return;
    try { await create(freeName(name)); api.refresh(); }
    catch (error) { api.report("Not created: " + error.message); }
  });
  section.append(form);
  const rows = node("ul", "map-layers");
  if (!list.length) section.append(node("p", "map-layer-about", "Nothing pinned yet. Tap the map and choose ⚑ Pin, or create a collection to draw areas and lines."));
  for (const summary of list) {
    const row = node("li", "map-layer");
    const label = node("label");
    const visible = node("input");
    visible.type = "checkbox";
    visible.disabled = Boolean(summary.problem);
    visible.checked = open.get(summary.name)?.visible ?? false;
    visible.setAttribute("aria-label", "Show " + summary.name + " on the map");
    visible.addEventListener("change", async () => {
      const entry = open.get(summary.name) || await load(summary.name, true);
      entry.visible = visible.checked;
      redraw();
    });
    const name = button(summary.name, async () => {
      if (!open.has(summary.name)) await load(summary.name, true);
      active = summary.name;
      api.refresh();
    }, "pins-name");
    name.disabled = Boolean(summary.problem);
    if (summary.name === active) name.setAttribute("aria-current", "true");
    label.append(visible, name, node("span", "map-layer-size", summary.problem ? "" : summary.features + (summary.features === 1 ? " item" : " items")));
    row.append(label);
    if (summary.problem) row.append(node("p", "map-layer-about error", summary.problem));
    rows.append(row);
  }
  section.append(rows);
  panel.append(section);
  if (active && open.has(active)) panel.append(renderCollection(active));
}

function renderCollection(name) {
  const node = api.node;
  const entry = open.get(name);
  const section = node("section", "map-group pins-collection");
  section.setAttribute("aria-label", "Collection " + name);
  const head = node("div", "map-group-head");
  head.append(node("h3", "pins-title", name));
  section.append(head);
  if (entry.conflict) {
    const warning = node("div", "pins-conflict");
    warning.setAttribute("role", "alert");
    warning.append(node("p", "", "This collection changed elsewhere since you opened it, so your change is not saved."),
      button("Reload", async () => { await load(name); redraw(); api.refresh(); }),
      button("Save mine as a copy", async () => {
        const copy = freeName(name + " (copy)");
        try { await create(copy, entry.data); await load(name); redraw(); api.refresh(); }
        catch (error) { api.report("Not saved: " + error.message); }
      }));
    section.append(warning);
  }
  const tools = node("div", "pins-tools");
  if (drawing) {
    const need = drawing.kind === "area" ? 3 : 2;
    tools.append(node("p", "map-layer-about", `Drawing ${drawing.kind === "area" ? "an area" : "a line"}: tap the map to add points (${drawing.points.length} so far).`));
    const finish = button("Finish", finishDrawing, "button primary");
    finish.disabled = drawing.points.length < need;
    tools.append(finish, button("Cancel", () => { drawing = undefined; redrawDraft(); api.refresh(); }));
  } else {
    tools.append(button("Draw area", () => { drawing = {kind: "area", points: []}; api.refresh(); }, "button secondary"),
      button("Draw line", () => { drawing = {kind: "line", points: []}; api.refresh(); }, "button secondary"));
  }
  section.append(tools);

  const items = node("ol", "pins-features");
  for (const feature of entry.data.features || []) {
    const item = node("li", "pins-feature");
    const kind = feature.properties?.kind || kindOf(feature);
    const title = node("input", "pins-feature-name");
    title.value = feature.properties?.name || "";
    title.setAttribute("aria-label", (kinds[kind] || "Item") + " name");
    title.addEventListener("change", () => { feature.properties = {...feature.properties, name: title.value}; save(name); });
    const note = node("textarea", "pins-feature-note");
    note.rows = 1;
    note.value = feature.properties?.note || "";
    note.placeholder = "Note";
    note.setAttribute("aria-label", (kinds[kind] || "Item") + " note");
    note.addEventListener("change", () => { feature.properties = {...feature.properties, note: note.value}; save(name); });
    const row = node("div", "pins-feature-actions");
    row.append(node("span", "map-layer-size", kinds[kind] || "Item"),
      button("Show", () => showFeature(feature)),
      button("Remove", () => {
        entry.data.features = entry.data.features.filter(f => f !== feature);
        save(name);
      }));
    item.append(title, note, row);
    items.append(item);
    if (feature.id === focusFeature) queueMicrotask(() => { title.focus(); title.select(); focusFeature = undefined; });
  }
  section.append(items);

  const more = node("div", "pins-tools");
  more.append(button("GeoJSON", () => download(name + ".geojson", "application/geo+json", JSON.stringify(entry.data, null, 2) + "\n")),
    button("GPX", () => download(name + ".gpx", "application/gpx+xml", gpx(name, entry.data))));
  const rename = node("form", "pins-new");
  const newName = node("input");
  newName.value = name;
  newName.setAttribute("aria-label", "Collection name");
  rename.append(newName, button("Rename", () => {}));
  rename.lastChild.type = "submit";
  rename.addEventListener("submit", async event => {
    event.preventDefault();
    const to = newName.value.trim();
    if (!to || to === name) return;
    try {
      await call(collectionPath(name), {version: entry.version, renameTo: to});
      open.set(to, entry);
      open.delete(name);
      active = to;
      await refreshList();
      redraw();
      api.refresh();
    } catch (error) { api.report("Not renamed: " + error.message); }
  });
  const remove = button("Delete collection", async () => {
    if (remove.dataset.armed !== "1") { remove.dataset.armed = "1"; remove.textContent = "Delete " + name + "? Click again"; return; }
    try {
      await call(collectionPath(name), {version: entry.version, delete: true});
      open.delete(name);
      active = "";
      await refreshList();
      redraw();
      api.refresh();
    } catch (error) { api.report("Not deleted: " + error.message); }
  });
  section.append(node("p", "map-group-title pins-export", "Export"), more, rename, remove);
  return section;
}

function showFeature(feature) {
  const coordinates = JSON.stringify(feature.geometry?.coordinates || []).match(/-?\d+(\.\d+)?,-?\d+(\.\d+)?/g) || [];
  const bounds = new maplibregl.LngLatBounds();
  for (const pair of coordinates) bounds.extend(pair.split(",").map(Number));
  if (!bounds.isEmpty()) maps.map.fitBounds(bounds, {padding: 80, maxZoom: 15});
}

// findPins lists the open collections' items whose name or note contains
// every typed word, with a point to show each at.
export function findPins(query) {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  if (!words.length) return [];
  const found = [];
  for (const [name, entry] of open) {
    for (const feature of entry.data.features || []) {
      const text = ((feature.properties?.name || "") + " " + (feature.properties?.note || "")).toLowerCase();
      if (!words.every(word => text.includes(word))) continue;
      const pair = JSON.stringify(feature.geometry?.coordinates || []).match(/-?\d+(?:\.\d+)?,-?\d+(?:\.\d+)?/);
      if (!pair) continue;
      const [lng, lat] = pair[0].split(",").map(Number);
      found.push({name: feature.properties?.name || kinds[kindOf(feature)], collection: name, kind: kinds[feature.properties?.kind || kindOf(feature)], lngLat: {lng, lat}});
    }
  }
  return found.slice(0, 10);
}

// addToCollection adds a feature to the named collection, creating it when
// it is new, saves it and shows it in the Pins tab.
export async function addToCollection(name, feature) {
  feature = {...feature, id: feature.id || newID()};
  if (!open.has(name)) {
    if (list.some(c => c.name === name && !c.problem)) await load(name, true);
    else await create(name);
  }
  const entry = open.get(name);
  entry.visible = true;
  entry.data.features.push(feature);
  active = name;
  return save(name);
}
