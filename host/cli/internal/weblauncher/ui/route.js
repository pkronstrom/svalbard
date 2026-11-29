// Routes: from a start through stops to an end, on foot, by bike or by car,
// answered by the drive's routing graph. Points come from a card's Route
// from / Route to, a tap while the Route tab is open, or this computer's
// location. A route saves into a collection, exports as GPX and prints.
import { formatLatLon } from "/geo.js";
import { addToCollection, gpx } from "/pins.js";

const profiles = [["foot", "On foot"], ["bike", "By bike"], ["car", "By car"]];
const turns = {depart: "Start", straight: "Continue", "slight left": "Bear left", "slight right": "Bear right",
  left: "Turn left", right: "Turn right", "sharp left": "Sharp left", "sharp right": "Sharp right"};
let maps, api;
let points = [null, null]; // {lng, lat, name}; the first is the start, the last the end
let profile = "foot";
let result, problem = "", busy = false, saved = "";
let asked = 0; // the latest route request; older answers are dropped

export function attach(view, extensionApi) {
  maps = view;
  api = extensionApi;
  const map = maps.map;
  map.addSource("route", {type: "geojson", data: {type: "FeatureCollection", features: []}});
  map.addLayer({id: "route-casing", type: "line", source: "route", filter: ["==", ["get", "part"], "route"],
    layout: {"line-cap": "round", "line-join": "round"}, paint: {"line-color": "#f7f7f2", "line-width": 8}});
  map.addLayer({id: "route-line", type: "line", source: "route", filter: ["==", ["get", "part"], "route"],
    layout: {"line-cap": "round", "line-join": "round"}, paint: {"line-color": "#35585e", "line-width": 4.5}});
  map.addLayer({id: "route-walk-in", type: "line", source: "route", filter: ["==", ["get", "part"], "walk-in"],
    paint: {"line-color": "#35585e", "line-width": 2.5, "line-dasharray": [1, 1.5]}});
  map.addLayer({id: "route-nearby", type: "circle", source: "route", filter: ["==", ["get", "part"], "nearby"],
    paint: {"circle-color": "#f7f7f2", "circle-radius": 5, "circle-stroke-color": "#806a48", "circle-stroke-width": 2}});
  map.addLayer({id: "route-stops", type: "circle", source: "route", filter: ["==", ["get", "part"], "stop"],
    paint: {"circle-color": ["match", ["get", "role"], "start", "#3f7458", "end", "#913d3a", "#806a48"], "circle-radius": 8,
      "circle-stroke-color": "#f7f7f2", "circle-stroke-width": 2}});
  map.addLayer({id: "route-stop-labels", type: "symbol", source: "route", filter: ["==", ["get", "part"], "stop"],
    layout: {"text-field": ["get", "label"], "text-font": ["Plex Mono Regular"], "text-size": 10, "text-allow-overlap": true},
    paint: {"text-color": "#f7f7f2"}});
  api.tabs.push({id: "route", label: "Route", render});
  api.cardActions.push({label: "Route from", run: (lngLat, hit) => setPoint(0, lngLat, hit)},
    {label: "Route to", run: (lngLat, hit) => setPoint(points.length - 1, lngLat, hit)});
  api.tapHandlers.push(tapForRoute);
}

function active() {
  return document.querySelector("#map-tab-route[aria-selected=true]") !== null;
}

// A tap with the Route tab open fills the first empty point.
function tapForRoute(lngLat) {
  if (!active()) return false;
  const empty = points.findIndex(p => !p);
  if (empty < 0) return false;
  setPoint(empty, lngLat);
  return true;
}

function nameOf(lngLat, hit) {
  return hit?.feature?.properties?.name || hit?.feature?.properties?.nimi || formatLatLon(lngLat.lng, lngLat.lat);
}

function setPoint(index, lngLat, hit) {
  points[index] = {lng: lngLat.lng, lat: lngLat.lat, name: nameOf(lngLat, hit)};
  api.showTab("route");
  compute();
}

async function compute() {
  result = undefined;
  problem = "";
  saved = "";
  draw();
  const ask = ++asked;
  if (points.some(p => !p)) { busy = false; api.refresh(); return; }
  busy = true;
  api.refresh();
  let answer, failure = "";
  try {
    const response = await fetch("/api/maps/route", {method: "POST",
      headers: {"Content-Type": "application/json", "X-Svalbard-Request": "1"},
      body: JSON.stringify({profile, points: points.map(p => [p.lat, p.lng])})});
    const reply = await response.json().catch(() => ({error: "The drive did not answer."}));
    if (response.ok) answer = reply;
    else failure = reply.error || "No route.";
  } catch {
    failure = "The drive did not answer.";
  }
  // A newer request (another profile, a moved point) answers instead.
  if (ask !== asked) return;
  result = answer;
  problem = failure;
  busy = false;
  draw();
  api.refresh();
  if (result) fit();
}

function draw() {
  const features = [];
  if (result) {
    features.push({type: "Feature", properties: {part: "route"}, geometry: {type: "LineString", coordinates: result.geometry}});
    // Where a point is off the road, a dotted line walks in to it.
    const ends = [result.geometry[0], result.geometry[result.geometry.length - 1]];
    [[points[0], ends[0], result.snaps[0]], [points[points.length - 1], ends[1], result.snaps[result.snaps.length - 1]]].forEach(([p, end, gap]) => {
      if (p && gap > 20) features.push({type: "Feature", properties: {part: "walk-in"}, geometry: {type: "LineString", coordinates: [[p.lng, p.lat], end]}});
    });
  }
  for (const place of result?.nearby || []) {
    features.push({type: "Feature", properties: {part: "nearby", name: place.name}, geometry: {type: "Point", coordinates: [place.lon, place.lat]}});
  }
  points.forEach((p, i) => {
    if (!p) return;
    const role = i === 0 ? "start" : i === points.length - 1 ? "end" : "stop";
    const label = i === 0 ? "A" : i === points.length - 1 ? "B" : String(i);
    features.push({type: "Feature", properties: {part: "stop", role, label}, geometry: {type: "Point", coordinates: [p.lng, p.lat]}});
  });
  maps.map.getSource("route").setData({type: "FeatureCollection", features});
}

function fit() {
  const bounds = new maplibregl.LngLatBounds();
  for (const c of result.geometry) bounds.extend(c);
  maps.map.fitBounds(bounds, {padding: {top: 70, bottom: 90, left: 70, right: 90}, maxZoom: 15, duration: 400});
}

const distance = m => m >= 1000 ? (m / 1000).toLocaleString(undefined, {maximumFractionDigits: 1}) + " km" : Math.round(m) + " m";
const duration = s => { const min = Math.max(1, Math.round(s / 60)); return min >= 60 ? Math.floor(min / 60) + " h " + (min % 60) + " min" : min + " min"; };

function routeFeature() {
  const from = points[0].name, to = points[points.length - 1].name;
  return {type: "Feature", geometry: {type: "LineString", coordinates: result.geometry},
    properties: {name: from + " → " + to, kind: "route", profile, length: result.length, duration: result.duration,
      waypoints: points.map(p => [Number(p.lng.toFixed(6)), Number(p.lat.toFixed(6))]), note: "", created: new Date().toISOString()}};
}

function render(panel) {
  const node = api.node;
  panel.replaceChildren();
  const section = node("section", "map-group route-plan");
  section.append(node("h3", "map-group-title", "Route"));
  const list = node("ol", "route-points");
  points.forEach((p, i) => {
    const row = node("li", "route-point");
    const role = i === 0 ? "From" : i === points.length - 1 ? "To" : "Via";
    row.append(node("span", "route-role", role));
    row.append(node("span", "route-name", p ? p.name : (points.findIndex(x => !x) === i ? "Tap the map, or use a place's card" : "—")));
    const clear = node("button", "text-button", i > 0 && i < points.length - 1 ? "Remove" : "Clear");
    clear.type = "button";
    clear.setAttribute("aria-label", (i > 0 && i < points.length - 1 ? "Remove stop " : "Clear ") + role.toLowerCase());
    clear.hidden = !p && (i === 0 || i === points.length - 1);
    clear.addEventListener("click", () => {
      if (i > 0 && i < points.length - 1) points.splice(i, 1);
      else points[i] = null;
      compute();
    });
    row.append(clear);
    list.append(row);
  });
  section.append(list);
  const tools = node("div", "pins-tools");
  const here = node("button", "text-button", "Start from my location");
  here.type = "button";
  here.addEventListener("click", () => {
    if (!navigator.geolocation) { problem = "This browser cannot find its position."; api.refresh(); return; }
    navigator.geolocation.getCurrentPosition(position => setPoint(0, {lng: position.coords.longitude, lat: position.coords.latitude}, {feature: {properties: {name: "My location"}}}),
      () => { problem = "This computer could not find its position. Tap the map instead."; api.refresh(); }, {enableHighAccuracy: true, timeout: 15000});
  });
  const stop = node("button", "text-button", "Add a stop");
  stop.type = "button";
  stop.disabled = points.length >= 10;
  stop.addEventListener("click", () => { points.splice(points.length - 1, 0, null); compute(); });
  const swap = node("button", "text-button", "Reverse");
  swap.type = "button";
  swap.addEventListener("click", () => { points.reverse(); compute(); });
  tools.append(here, stop, swap);
  section.append(tools);
  const modes = node("div", "route-profiles");
  modes.setAttribute("role", "group");
  modes.setAttribute("aria-label", "Way of travel");
  for (const [key, label] of profiles) {
    const button = node("button", "button " + (key === profile ? "primary" : "secondary"), label);
    button.type = "button";
    button.setAttribute("aria-pressed", String(key === profile));
    button.addEventListener("click", () => { profile = key; compute(); });
    modes.append(button);
  }
  section.append(modes);
  if (busy) section.append(node("p", "map-layer-about", "Finding the route…"));
  if (problem) section.append(node("p", "map-layer-about error", problem));
  panel.append(section);
  if (result) panel.append(renderResult());
}

function renderResult() {
  const node = api.node;
  const section = node("section", "map-group route-result");
  section.setAttribute("aria-label", "Route result");
  section.append(node("p", "route-summary", distance(result.length) + " · " + duration(result.duration)));
  if (result.profile?.length > 1) {
    section.append(node("p", "map-layer-about route-climb", `↑ ${Math.round(result.climb || 0)} m  ↓ ${Math.round(result.descent || 0)} m`));
    section.append(profileChart(result.profile));
  }
  const gaps = [result.snaps[0], result.snaps[result.snaps.length - 1]];
  if (gaps[0] > 50) section.append(node("p", "map-layer-about", `The start is ${distance(gaps[0])} from the nearest ${profile === "car" ? "road" : "road or path"}; the dotted line walks in.`));
  if (gaps[1] > 50) section.append(node("p", "map-layer-about", `The end is ${distance(gaps[1])} from the nearest ${profile === "car" ? "road" : "road or path"}.`));
  const tools = node("div", "pins-tools");
  const save = node("button", "button secondary", saved || "Save");
  save.type = "button";
  save.disabled = Boolean(saved);
  save.addEventListener("click", async () => {
    save.disabled = true;
    const ok = await addToCollection("Routes", routeFeature()).catch(() => false) === true;
    saved = ok ? "Saved to Routes" : "";
    if (!ok) problem = "The route was not saved.";
    api.refresh();
  });
  const gpxButton = node("button", "button secondary", "GPX");
  gpxButton.type = "button";
  gpxButton.addEventListener("click", () => {
    const feature = routeFeature();
    api.download(feature.properties.name.replace(/[^\p{L}\p{N} _-]+/gu, " ").trim() + ".gpx", "application/gpx+xml", gpx(feature.properties.name, {features: [feature]}));
  });
  const print = node("button", "button secondary", "Print");
  print.type = "button";
  print.addEventListener("click", () => { fit(); api.showTab("print"); });
  tools.append(save, gpxButton, print);
  section.append(tools);
  const steps = node("ol", "route-steps");
  steps.setAttribute("aria-label", "Directions");
  for (const step of result.steps) {
    const item = node("li", "route-step");
    const road = step.name || "the " + step.class;
    item.append(node("span", "route-step-text", (turns[step.turn] || step.turn) + (step.turn === "depart" ? " on " : " onto ") + road),
      node("span", "map-layer-size", distance(step.length)));
    item.addEventListener("click", () => maps.map.flyTo({center: [step.at.Lon, step.at.Lat], zoom: Math.max(maps.map.getZoom(), 15)}));
    steps.append(item);
  }
  if (result.nearby?.length) {
    section.append(node("h4", "map-subgroup", "Along the route"));
    const along = node("ol", "route-steps route-nearby");
    along.setAttribute("aria-label", "Along the route");
    for (const place of result.nearby) {
      const item = node("li", "route-step");
      item.append(node("span", "route-step-text", place.name + (place.kindEn && place.kindEn !== place.name ? " · " + place.kindEn : "")),
        node("span", "map-layer-size", "at " + distance(place.along) + (place.off > 30 ? ", " + distance(place.off) + " off" : "")));
      item.addEventListener("click", () => maps.map.flyTo({center: [place.lon, place.lat], zoom: Math.max(maps.map.getZoom(), 15)}));
      along.append(item);
    }
    section.append(along);
  }
  section.append(steps, node("p", "map-layer-about route-source", "Routes: " + result.source + ". Times assume steady travel at the speed limit or a walking or cycling pace."));
  return section;
}

// profileChart draws the route's height along its length as a small line
// chart, lowest and highest point labelled.
function profileChart(profile) {
  const width = 280, height = 64, pad = 2;
  const length = profile[profile.length - 1][0] || 1;
  const heights = profile.map(p => p[1]);
  const low = Math.min(...heights), high = Math.max(...heights);
  const span = Math.max(high - low, 10);
  const x = d => pad + (d / length) * (width - 2 * pad);
  const y = h => height - pad - ((h - low) / span) * (height - 2 * pad);
  const points = profile.map(([d, h]) => x(d).toFixed(1) + "," + y(h).toFixed(1)).join(" ");
  const ns = "http://www.w3.org/2000/svg";
  const svg = document.createElementNS(ns, "svg");
  svg.setAttribute("viewBox", `0 0 ${width} ${height}`);
  svg.setAttribute("class", "route-profile");
  svg.setAttribute("role", "img");
  svg.setAttribute("aria-label", `Height along the route, from ${Math.round(low)} to ${Math.round(high)} metres`);
  const area = document.createElementNS(ns, "polygon");
  area.setAttribute("points", `${x(0)},${height - pad} ${points} ${x(length)},${height - pad}`);
  area.setAttribute("class", "route-profile-area");
  const line = document.createElementNS(ns, "polyline");
  line.setAttribute("points", points);
  line.setAttribute("class", "route-profile-line");
  svg.append(area, line);
  const wrap = api.node("figure", "route-profile-figure");
  wrap.append(svg, api.node("figcaption", "map-layer-size", `${Math.round(low)}–${Math.round(high)} m above sea level`));
  return wrap;
}
