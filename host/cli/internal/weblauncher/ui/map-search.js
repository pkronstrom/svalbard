// The search box above the map panel: typed coordinates, the person's pins
// and the drive's place names, in that order. Picking one flies there and
// opens its card.
import { parseCoordinate, formatLatLon } from "/geo.js";
import { showPlace } from "/maps.js";
import { findPins } from "/pins.js";

let maps, api, timer, asked = 0;

// The zoom a found place opens at: towns and big lakes wider than ponds.
const zoomFor = rank => Math.max(9, 15 - Math.max(0, (rank || 1) - 1) * 0.75);

export function attach(view, extensionApi) {
  maps = view;
  api = extensionApi;
  const form = document.getElementById("map-search");
  const input = document.getElementById("map-query");
  form.hidden = false;
  form.addEventListener("submit", event => {
    event.preventDefault();
    document.querySelector("#map-results button")?.click();
  });
  input.addEventListener("input", () => {
    clearTimeout(timer);
    timer = setTimeout(() => search(input.value), 180);
  });
  input.addEventListener("keydown", event => {
    if (event.key === "Escape") { input.value = ""; search(""); }
    if (event.key === "ArrowDown") { event.preventDefault(); document.querySelector("#map-results button")?.focus(); }
  });
  document.getElementById("map-results").addEventListener("keydown", event => {
    const buttons = [...document.querySelectorAll("#map-results button")];
    const at = buttons.indexOf(document.activeElement);
    if (event.key === "ArrowDown" && at < buttons.length - 1) { event.preventDefault(); buttons[at + 1].focus(); }
    if (event.key === "ArrowUp") { event.preventDefault(); (at > 0 ? buttons[at - 1] : input).focus(); }
    if (event.key === "Escape") { input.value = ""; search(""); input.focus(); }
  });
}

function show(results, note) {
  const list = document.getElementById("map-results");
  const panel = document.getElementById("map-tab-panel");
  const tabs = document.getElementById("map-tabs");
  const searching = results !== null;
  list.hidden = !searching;
  panel.hidden = searching;
  if (searching) tabs.hidden = true; else api.refresh();
  if (!searching) return;
  list.replaceChildren();
  for (const result of results) {
    const item = api.node("li");
    const button = api.node("button", "map-result");
    button.type = "button";
    button.append(api.node("span", "map-result-name", result.name), api.node("span", "map-result-about", result.about));
    button.addEventListener("click", result.pick);
    item.append(button);
    list.append(item);
  }
  if (note) list.append(api.node("li", "map-result-note", note));
  if (!results.length && !note) list.append(api.node("li", "map-result-note", "Nothing found."));
}

async function search(text) {
  const query = text.trim();
  const ask = ++asked;
  if (!query) { show(null); return; }
  const results = [];
  const point = parseCoordinate(query);
  if (point) {
    const [lng, lat] = point;
    results.push({name: formatLatLon(lng, lat), about: "Coordinates", pick: () => showPlace({lng, lat}, {name: formatLatLon(lng, lat), zoom: Math.max(maps.map.getZoom(), 13)})});
  }
  for (const pin of findPins(query)) {
    results.push({name: pin.name, about: [pin.kind, pin.collection].filter(Boolean).join(" · "),
      pick: () => showPlace(pin.lngLat, {name: pin.name, kind: pin.kind, source: pin.collection, zoom: Math.max(maps.map.getZoom(), 14)})});
  }
  show(results, query.length > 1 ? "Searching place names…" : "");
  if (query.length < 2 || point) { if (ask === asked) show(results, ""); return; }
  const center = maps.map.getCenter();
  let reply;
  try {
    const response = await fetch("/api/maps/places?" + new URLSearchParams({q: query, near: center.lat.toFixed(4) + "," + center.lng.toFixed(4)}));
    reply = await response.json();
  } catch {
    reply = {places: [], problem: "Place names could not be searched."};
  }
  if (ask !== asked) return;
  for (const place of reply.places || []) {
    results.push({name: place.name, about: [place.kind, place.area].filter(Boolean).join(" · "),
      pick: () => showPlace({lng: place.lon, lat: place.lat}, {name: place.name, kind: [place.kind, place.kindEn].filter(Boolean).join(" / "),
        area: place.area, names: place.names, elevation: place.elevation, source: place.source, zoom: zoomFor(place.rank)})});
  }
  show(results, reply.problem || "");
}
