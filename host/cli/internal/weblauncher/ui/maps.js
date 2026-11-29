// The Maps view: the drive's map layers, drawn with MapLibre from the
// maplibre-vendor bundle, with the layer list from the host's maps.json.
// The catalogue margin becomes its panel; the map fills the workspace.
import { formatLatLon, formatTM35 } from "/geo.js";

const byId = id => document.getElementById(id);
function node(tag, className, text) {
  const element = document.createElement(tag);
  if (className) element.className = className;
  if (text !== undefined) element.textContent = text;
  return element;
}

// Other parts of the Maps view (pins, routes, print) are modules listed here.
// Each exports attach(maps, api) and adds what it offers through api: panel
// tabs {id, label, render(panel, maps)}, card actions {label, run(lngLat,
// feature, maps)}, and taps it wants before the card {(lngLat) => handled}.
const extensions = ["/route.js", "/pins.js", "/map-search.js", "/print.js"];
export const tabs = [];
export const cardActions = [];
export const tapHandlers = [];

let maps; // the live view once built: {map, layers, …}
let building;

// ── Style: the atlas palette ───────────────────────────────────────────
// Paper land, glacier water, ink lines and ochre notes, as on the cover
// plate. Overlay recipes keep their own colours.
const atlas = {
  paper:"#f7f7f2", sea:"#b9c9c6", shore:"#35585e", river:"#7f9e9e",
  forest:"#ebeee5", green:"#e8ece2", grass:"#f0f2ea", farm:"#f3f2ea", glacier:"#eef3f2",
  barren:"#efece4", urban:"#ebe9e2", industrial:"#e5e2da", building:"#dedad1", buildingLine:"#b5b1a6",
  ink:"#171b1c", road:"#4c5a59", minor:"#8f9895", path:"#8c7b5a", boundary:"#a18a64",
  label:"#1f2a29", muted:"#4c5a59", water:"#35585e", halo:"#f7f7f2", grid:"#687774"
};
const serif = ["EB Garamond Regular"], italic = ["EB Garamond Italic"], mono = ["Plex Mono Regular"];
const zoomed = (...stops) => ["interpolate",["exponential",1.4],["zoom"],...stops];
const name = ["coalesce",["get","name"],["get","name:en"],""];
// A zoom curve must be the outermost expression, so each stop picks a width
// for the given kinds and another for the rest.
const byKind = (kinds, ...stops) => ["interpolate",["exponential",1.4],["zoom"],
  ...stops.flatMap(([zoom, match, rest]) => [zoom, ["match",["get","kind"],kinds,match,rest]])];
const halo = {"text-halo-color":atlas.halo,"text-halo-width":1.4,"text-halo-blur":0.4};

// Stipple and hatch fills are drawn here, so the drive needs no sprite sheet.
export function addPatterns(map) {
  map.on("styleimagemissing", event => {
    const image = patternImage(event.id);
    if (image && !map.hasImage(event.id)) map.addImage(event.id, image);
  });
}
function patternImage(id) {
  const size = 12, data = new Uint8Array(size*size*4);
  const ink = id === "stipple" ? [118,138,112,150] : [128,140,120,110];
  const dot = (x,y) => { const i=(y*size+x)*4; data.set(ink,i); };
  if (id === "stipple") { dot(2,3); dot(8,9); dot(9,2); dot(3,9); }
  else if (id === "hatch") { for (let i=0;i<size;i++) dot(i,(size-1-i)); }
  else return null;
  return {width:size, height:size, data};
}

// Protomaps basemaps (earth, water, roads, places…) get the full atlas plate.
function protomapsLayers(source) {
  const layer = (id, type, sourceLayer, extra) => ({id:source+"-"+id, type, source, "source-layer":sourceLayer, ...extra});
  const kind = (...kinds) => ["in",["get","kind"],["literal",kinds]];
  const polygons = ["==",["geometry-type"],"Polygon"], lines = ["==",["geometry-type"],"LineString"];
  return [
    layer("earth","fill","earth",{paint:{"fill-color":atlas.paper}}),
    layer("coast","line","earth",{paint:{"line-color":atlas.shore,"line-width":zoomed(5,0.4,12,0.9,16,1.4),"line-opacity":0.75}}),
    layer("landcover","fill","landcover",{paint:{"fill-color":["match",["get","kind"],
      "forest",atlas.forest,["grassland","scrub"],atlas.grass,"farmland",atlas.farm,"glacier",atlas.glacier,
      "barren",atlas.barren,"urban_area",atlas.urban,atlas.paper],"fill-opacity":0.9}}),
    layer("woods","fill","landcover",{filter:kind("forest"),minzoom:9,paint:{"fill-pattern":"stipple","fill-opacity":0.8}}),
    layer("landuse","fill","landuse",{filter:polygons,paint:{"fill-color":["match",["get","kind"],
      ["wood","forest","nature_reserve","national_park","protected_area"],atlas.forest,
      ["park","garden","golf_course","cemetery","grass","meadow","village_green","recreation_ground"],atlas.green,
      ["farmland","farmyard","orchard","allotments"],atlas.farm,
      ["industrial","commercial","railway","military","retail"],atlas.industrial,
      ["residential","school","university","hospital","college"],atlas.urban,
      ["beach","sand","bare_rock","scree"],atlas.barren, atlas.paper],"fill-opacity":0.85}}),
    layer("wetland","fill","landuse",{filter:kind("wetland","marsh","swamp","bog"),minzoom:10,paint:{"fill-pattern":"hatch","fill-opacity":0.7}}),
    layer("water","fill","water",{filter:polygons,paint:{"fill-color":atlas.sea}}),
    layer("shore","line","water",{filter:polygons,minzoom:8,paint:{"line-color":atlas.shore,"line-width":zoomed(8,0.3,14,0.8),"line-opacity":0.55}}),
    layer("rivers","line","water",{filter:lines,paint:{"line-color":atlas.river,
      "line-width":byKind(["river","canal"],[8,0.6,0.2],[14,2.2,0.7],[18,6,1.6])}}),
    layer("buildings","fill","buildings",{minzoom:13,paint:{"fill-color":atlas.building,"fill-outline-color":atlas.buildingLine}}),
    layer("boundaries","line","boundaries",{paint:{"line-color":atlas.boundary,
      "line-width":byKind(["country"],[3,0.8,0.4],[10,1.6,1]),
      "line-dasharray":["literal",[5,2,1,2]],"line-opacity":0.85}}),
    layer("paths","line","roads",{filter:kind("path","other"),minzoom:13,paint:{"line-color":atlas.path,"line-width":zoomed(13,0.5,18,1.4),"line-dasharray":["literal",[2,1.5]]}}),
    layer("rail","line","roads",{filter:kind("rail"),paint:{"line-color":atlas.ink,"line-width":zoomed(8,0.4,16,1.4),"line-dasharray":["literal",[6,3]]}}),
    layer("streets","line","roads",{filter:kind("minor_road","medium_road"),minzoom:11,
      layout:{"line-cap":"round","line-join":"round"},paint:{"line-color":atlas.minor,"line-width":zoomed(10,0.3,14,1,18,5)}}),
    // Main roads are engraved double lines: an ink casing around a paper core.
    layer("main-casing","line","roads",{filter:kind("highway","major_road"),layout:{"line-cap":"round","line-join":"round"},
      paint:{"line-color":atlas.road,"line-opacity":zoomed(5,0.55,10,0.9),"line-width":zoomed(5,0.4,9,0.8,12,2.6,16,7,18,14)}}),
    layer("main","line","roads",{filter:kind("highway","major_road"),minzoom:10,layout:{"line-cap":"round","line-join":"round"},
      paint:{"line-color":atlas.paper,"line-width":zoomed(10,0.5,12,1.4,16,5,18,11)}}),
    layer("water-names","symbol","water",{filter:["!=",name,""],minzoom:9,
      layout:{"text-field":name,"text-font":italic,"text-size":zoomed(9,11,16,15),"text-letter-spacing":0.08,
        "symbol-placement":["step",["zoom"],"point",11,"line"],"text-max-width":8},
      paint:{"text-color":atlas.water,...halo}}),
    layer("road-names","symbol","roads",{filter:["all",["!=",name,""],kind("highway","major_road","medium_road","minor_road")],minzoom:13,
      layout:{"text-field":name,"text-font":serif,"text-size":zoomed(13,10,18,14),"symbol-placement":"line","text-max-angle":30},
      paint:{"text-color":atlas.muted,...halo}}),
    layer("islands","symbol","earth",{filter:["!=",name,""],minzoom:10,
      layout:{"text-field":name,"text-font":italic,"text-size":12},paint:{"text-color":atlas.muted,...halo}}),
    layer("regions","symbol","places",{filter:kind("country","region"),maxzoom:10,
      layout:{"text-field":name,"text-font":serif,"text-transform":"uppercase","text-letter-spacing":0.3,
        "text-size":["match",["get","kind"],"country",15,11],"text-max-width":10},
      paint:{"text-color":atlas.muted,...halo}}),
    layer("neighbourhoods","symbol","places",{filter:kind("neighbourhood","macrohood"),minzoom:12,
      layout:{"text-field":name,"text-font":italic,"text-size":12,"text-max-width":8},paint:{"text-color":atlas.muted,...halo}}),
    // Cities in spaced capitals, towns and villages in plain serif, larger the earlier they appear.
    layer("places","symbol","places",{filter:kind("locality"),
      layout:{"text-field":name,"text-font":serif,"symbol-sort-key":["coalesce",["get","min_zoom"],20],"text-padding":4,
        "text-transform":["match",["get","kind_detail"],"city","uppercase","none"],
        "text-letter-spacing":["match",["get","kind_detail"],"city",0.12,0.02],
        "text-size":["interpolate",["linear"],["zoom"],5,["match",["get","kind_detail"],"city",12,10],
          12,["match",["get","kind_detail"],"city",18,["town"],15,13]],
        "text-max-width":8},
      paint:{"text-color":atlas.label,...halo}})
  ];
}

// The topographic database as a maastokartta in the atlas palette: water,
// farmland and mires under contours, roads and paths by class, then
// buildings, outdoor features and names. Water has no outline: MTK splits
// lakes along its map sheet edges, and an outline would draw those seams.
function topoLayers(source, names) {
  const layer = (id, type, sourceLayer, extra) => names.includes(sourceLayer) ? [{id:source+"-"+id, type, source, "source-layer":sourceLayer, ...extra}] : [];
  const polygons = ["==",["geometry-type"],"Polygon"];
  const roadWidth = cls => ["interpolate",["exponential",1.4],["zoom"],8,["case",["<",cls,12131],1.2,0.5],15,["case",["<",cls,12131],5,["<",cls,12141],3.2,1.8]];
  const index = ["==",["%",["coalesce",["get","elevation_m"],1],20],0];
  return [
    ...layer("farmland","fill","farmland",{paint:{"fill-color":"#f1ecd2","fill-opacity":0.9}}),
    ...layer("meadow","fill","meadow",{paint:{"fill-color":atlas.grass}}),
    ...layer("built-up","fill","built_up",{paint:{"fill-color":atlas.urban,"fill-opacity":0.8}}),
    ...layer("rock","fill","rock",{paint:{"fill-color":"#e2ded3"}}),
    ...layer("mire","fill","mire",{paint:{"fill-color":"#e4eae0","fill-opacity":0.9}}),
    ...layer("mire-stipple","fill","mire",{paint:{"fill-pattern":"stipple"}}),
    ...layer("water","fill","water",{filter:polygons,paint:{"fill-color":atlas.sea}}),
    ...layer("protected","line","protected",{paint:{"line-color":"#5f8a4f","line-width":zoomed(6,0.5,14,1.3),"line-dasharray":[3,2],"line-opacity":0.55}}),
    // Every fourth 5 m contour (20 m) is an index contour, drawn heavier.
    ...layer("contour","line","contour",{paint:{"line-color":atlas.boundary,"line-opacity":0.6,
      "line-width":["interpolate",["exponential",1.4],["zoom"],11,["case",index,0.5,0.2],15,["case",index,1.1,0.5]]}}),
    ...layer("stream","line","stream",{paint:{"line-color":atlas.river,"line-width":zoomed(11,0.5,15,1.4)}}),
    ...layer("cliff","line","cliff",{paint:{"line-color":atlas.ink,"line-width":zoomed(12,0.7,15,1.6)}}),
    ...layer("powerline","line","powerline",{paint:{"line-color":atlas.minor,"line-width":0.6}}),
    ...layer("railway","line","railway",{paint:{"line-color":atlas.ink,"line-width":zoomed(7,0.8,15,2.2),"line-dasharray":[4,2]}}),
    ...layer("path","line","path",{paint:{"line-color":atlas.path,"line-width":zoomed(12,0.7,16,1.8),"line-dasharray":[2,1.5]}}),
    ...layer("road-casing","line","road",{minzoom:11,paint:{"line-color":atlas.ink,"line-opacity":0.35,"line-gap-width":roadWidth(["get","_class"]),"line-width":0.6}}),
    ...layer("road","line","road",{paint:{"line-color":["case",["<",["get","_class"],12131],"#e7c68a","#fbfaf4"],"line-width":roadWidth(["get","_class"])}}),
    ...layer("building","fill","building",{minzoom:13,paint:{"fill-color":atlas.building,"fill-outline-color":atlas.buildingLine}}),
    ...layer("outdoor","circle","outdoor",{paint:{"circle-color":"#b5562f","circle-radius":zoomed(12,2,16,5),"circle-stroke-color":atlas.halo,"circle-stroke-width":1}}),
    ...layer("spot-height","symbol","spot_height",{layout:{"text-field":["to-string",["get","elevation_m"]],"text-font":mono,"text-size":10},paint:{"text-color":atlas.muted,...halo}}),
    ...layer("labels","symbol","label",{layout:{"text-field":["get","name"],"text-font":serif,
      "text-size":["interpolate",["linear"],["zoom"],8,10,15,["min",22,["max",11,["/",["coalesce",["get","_size"],120],10]]]],
      "symbol-sort-key":["-",0,["coalesce",["get","_size"],0]],"text-padding":4,"text-max-width":8},paint:{"text-color":atlas.label,...halo}})
  ];
}

// Any other basemap or overlay is styled per source layer: overlays by their
// recipe's style, basemaps by what the source layer's name suggests.
function paints(config, layerName) {
  if (config.category !== "basemap") {
    return config.style || {
      polygons: {"fill-color":atlas.boundary,"fill-opacity":0.28,"fill-outline-color":atlas.ink},
      lines: {"line-color":atlas.ink,"line-width":1.4},
      points: {"circle-color":atlas.boundary,"circle-radius":4,"circle-stroke-color":atlas.ink,"circle-stroke-width":1}
    };
  }
  const key = layerName.toLowerCase();
  if (["places","pois","physical_point","addresses"].includes(key)) return {};
  if (/korkeus|contour/.test(key)) return {lines:{"line-color":atlas.boundary,"line-width":0.5,"line-opacity":0.7}};
  if (/water|järvi|jarvi|meri|joki|vesi|lake|sea|river/.test(key)) return {polygons:{"fill-color":atlas.sea}, lines:{"line-color":atlas.river,"line-width":1}, points:{}};
  if (/road|tie|katu|street|path|polku/.test(key)) return {lines:{"line-color":atlas.road,"line-width":zoomed(8,0.4,16,2)}};
  if (/build|rakennus/.test(key)) return {polygons:{"fill-color":atlas.building,"fill-outline-color":atlas.buildingLine}};
  if (/forest|metsä|metsa|wood/.test(key)) return {polygons:{"fill-color":atlas.forest}};
  return {polygons:{"fill-color":atlas.urban,"fill-opacity":0.6}, lines:{"line-color":atlas.minor,"line-width":0.8}, points:{"circle-color":atlas.muted,"circle-radius":2}};
}
function vectorLayers(config, source, metadata) {
  const specs = metadata.vector_layers || [];
  const names = specs.map(layer => layer.id);
  if (!names.length && config.source_layer) names.push(config.source_layer);
  if (!names.length) throw Error("the archive names no vector layers");
  if (config.category === "basemap" && ["earth","water","roads","places"].every(n => names.includes(n))) return protomapsLayers(source);
  if (["mire","contour"].every(n => names.includes(n))) return topoLayers(source, names);
  // Other archives list layers alphabetically. Paint land and water before buildings and roads.
  const order = ["earth","landcover","landuse","water","buildings","boundaries","transit","roads","places"];
  const rank = n => order.includes(n) ? order.indexOf(n) : 3.5;
  names.sort((x,y) => rank(x) - rank(y));
  const geometry = new Map((metadata.tilestats?.layers || []).map(layer => [layer.layer, layer.geometry]));
  const layers = [];
  for (const layerName of names) {
    const style = paints(config, layerName);
    const add = (type, geom, paint) => {
      if (!paint || !Object.keys(paint).length) return;
      layers.push({id:source+"-"+layers.length, type, source, "source-layer":layerName, filter:["==",["geometry-type"],geom], paint});
    };
    // tilestats reports the predominant geometry. A service layer may mix all three.
    const geom = config.category === "basemap" ? geometry.get(layerName) : null;
    const props = (obj, prefix) => Object.fromEntries(Object.entries(obj || {}).filter(([key]) => key.startsWith(prefix)));
    if (!geom || geom === "Polygon") {
      add("fill","Polygon", props(style.polygons,"fill-"));
      add("line","Polygon", props(style.polygons,"line-"));
    }
    if (!geom || geom === "LineString") add("line","LineString", style.lines);
    if (!geom || geom === "Point") add("circle","Point", style.points);
    if (config.category === "basemap" && layerName === "places") {
      layers.push({id:source+"-labels", type:"symbol", source, "source-layer":layerName,
        layout:{"text-field":name, "text-font":serif, "text-size":["interpolate",["linear"],["zoom"],4,11,14,16], "text-padding":5,
          "symbol-sort-key":["coalesce",["get","min_zoom"],0]},
        paint:{"text-color":atlas.label,...halo}});
    }
  }
  return layers;
}

// The graticule: whole degrees, then half and tenth degrees as the map closes in.
function graticule(bounds) {
  const features = [];
  const format = (value, axis) => {
    const degrees = Math.floor(Math.abs(value) + 1e-9), minutes = Math.round((Math.abs(value) - degrees) * 60);
    return degrees + "°" + (minutes ? String(minutes).padStart(2,"0") + "′" : "") + (axis === "lat" ? (value < 0 ? "S" : "N") : (value < 0 ? "W" : "E"));
  };
  const [[w,s],[e,n]] = bounds;
  for (const [step, level] of [[1,0],[0.5,1],[0.1,2]]) {
    const skip = v => level && Math.abs(v/(step*(level===1?2:5)) - Math.round(v/(step*(level===1?2:5)))) < 1e-6;
    for (let lon = Math.ceil(w/step)*step; lon <= e + 1e-9; lon += step) {
      const v = Math.round(lon*10)/10;
      if (!skip(v)) features.push({type:"Feature",properties:{level,label:format(v,"lon")},geometry:{type:"LineString",coordinates:[[v,s],[v,n]]}});
    }
    for (let lat = Math.ceil(s/step)*step; lat <= n + 1e-9; lat += step) {
      const v = Math.round(lat*10)/10;
      if (skip(v)) continue;
      const points = [];
      for (let x = w; x <= e + 1e-9; x += (e-w)/64) points.push([x, v]);
      features.push({type:"Feature",properties:{level,label:format(v,"lat")},geometry:{type:"LineString",coordinates:points}});
    }
  }
  return {type:"FeatureCollection",features};
}
// One line layer and one label layer per level: degrees always, half degrees
// from zoom 8, tenths from zoom 11.
function graticuleLayers() {
  const lines = [], labels = [];
  for (const [level, minzoom] of [[0,0],[1,8],[2,11]]) {
    const filter = ["==",["get","level"],level];
    lines.push({id:"graticule-"+level,type:"line",source:"graticule",filter,minzoom,
      paint:{"line-color":atlas.grid,"line-width":level ? 0.4 : 0.6,"line-opacity":0.55,"line-dasharray":["literal",[2,3]]}});
    labels.push({id:"graticule-labels-"+level,type:"symbol",source:"graticule",filter,minzoom,
      layout:{"text-field":["get","label"],"text-font":mono,"text-size":10,"symbol-placement":"line","symbol-spacing":420,"text-letter-spacing":0.05},
      paint:{"text-color":atlas.grid,...halo}});
  }
  return [...lines, ...labels];
}

// ── Loading ────────────────────────────────────────────────────────────
function loadScript(src) {
  return new Promise((resolve, reject) => {
    const script = document.createElement("script");
    script.src = src;
    script.onload = resolve;
    script.onerror = () => reject(Error("The map library could not be loaded from the drive."));
    document.head.append(script);
  });
}
async function loadLibraries() {
  if (window.maplibregl && window.pmtiles) return;
  const css = document.createElement("link");
  css.rel = "stylesheet";
  css.href = "/map-vendor/maplibre-gl.css";
  document.head.append(css);
  await loadScript("/map-vendor/maplibre-gl.js");
  await loadScript("/map-vendor/pmtiles.js");
}

const viewKey = "svalbard-maps:view";
function savedView() {
  try { return JSON.parse(sessionStorage.getItem(viewKey)) || {}; } catch { return {}; }
}

async function build() {
  const status = byId("maps-status");
  const reply = await fetch("/api/maps").then(response => {
    if (!response.ok) throw Error("The drive did not list its maps.");
    return response.json();
  });
  if (!reply.layers.length || !reply.vendor) {
    throw Error(reply.problem || "No map layers are installed on this drive. Add a map, such as osm-finland, with the Svalbard host.");
  }
  await loadLibraries();
  const protocol = new pmtiles.Protocol();
  maplibregl.addProtocol("pmtiles", protocol.tile);
  const errors = [];
  const archives = (await Promise.all(reply.layers.map(async (config, i) => {
    try {
      const url = new URL(config.url, location.origin).href;
      const archive = new pmtiles.PMTiles(url);
      protocol.add(archive);
      const header = await archive.getHeader();
      const source = "layer-" + i;
      const vector = header.tileType === pmtiles.TileType.Mvt;
      const raster = [pmtiles.TileType.Png, pmtiles.TileType.Jpeg, pmtiles.TileType.Webp, pmtiles.TileType.Avif].includes(header.tileType);
      if (!vector && !raster) throw Error("unsupported tile format");
      const layers = vector ? vectorLayers(config, source, await archive.getMetadata()) : [{id:source+"-image", type:"raster", source,
        paint:{"raster-saturation":-0.55,"raster-contrast":-0.06,"raster-brightness-max":0.97}}];
      const definition = {type:vector ? "vector" : "raster", url:"pmtiles://"+url, attribution:attributionHTML(config)};
      if (!vector) definition.tileSize = 256;
      return {config, source, definition, layers, header, basemap: config.category === "basemap"};
    } catch (error) {
      errors.push(config.name + ": " + error.message);
    }
  }))).filter(Boolean);
  if (!archives.length) throw Error("No map layer could be read. " + errors.join(" · "));
  for (const id of reply.missing || []) errors.push(id + ": the file is missing from the drive");

  const saved = savedView();
  const enabled = Array.isArray(saved.enabled) ? new Set(saved.enabled) : null;
  const base = archives.find(a => a.basemap && a.config.id === saved.base) || archives.find(a => a.basemap);
  for (const a of archives) a.visible = a.basemap ? a === base : !enabled || enabled.has(a.config.id);

  const sources = {}, fills = [], labels = [];
  for (const a of [...archives.filter(x => x.basemap), ...archives.filter(x => !x.basemap)]) {
    sources[a.source] = a.definition;
    for (const layer of a.layers) {
      layer.layout = {...layer.layout, visibility: a.visible ? "visible" : "none"};
      (layer.type === "symbol" ? labels : fills).push(layer);
    }
  }
  // The sea is the page's background where a basemap draws its land in paper.
  const background = base && base.layers.some(l => l.id.endsWith("-earth")) ? atlas.sea : atlas.paper;
  const extent = archives.reduce((b,{header:h}) => [[Math.min(b[0][0],h.minLon),Math.min(b[0][1],h.minLat)],[Math.max(b[1][0],h.maxLon),Math.max(b[1][1],h.maxLat)]],[[180,90],[-180,-90]]);
  const pad = 2;
  sources.graticule = {type:"geojson", data:graticule([[Math.max(-180,Math.floor(extent[0][0])-pad),Math.max(-85,Math.floor(extent[0][1])-pad)],
    [Math.min(180,Math.ceil(extent[1][0])+pad),Math.min(85,Math.ceil(extent[1][1])+pad)]])};
  const grid = graticuleLayers();
  const gridOn = saved.graticule !== false;
  for (const layer of grid) layer.layout = {...layer.layout, visibility: gridOn ? "visible" : "none"};
  const lines = grid.filter(l => l.type === "line"), gridLabels = grid.filter(l => l.type === "symbol");

  const h = (base || archives.find(a => a.visible) || archives[0]).header;
  const map = new maplibregl.Map({
    container: "maps-canvas",
    style: {version:8, glyphs: location.origin + "/vendor/map-glyphs/{fontstack}/{range}.pbf", sources,
      layers:[{id:"paper",type:"background",paint:{"background-color":background}}, ...fills, ...lines, ...labels, ...gridLabels]},
    bounds:[[h.minLon,h.minLat],[h.maxLon,h.maxLat]], fitBoundsOptions:{padding:32,maxZoom:15},
    attributionControl:{compact:true}
  });
  if (Array.isArray(saved.center) && saved.center.every(Number.isFinite) && Number.isFinite(saved.zoom)) {
    map.jumpTo({center:saved.center, zoom:saved.zoom});
  }
  addPatterns(map);
  map.addControl(new maplibregl.NavigationControl({showCompass:true}), "top-right");
  // The browser asks before it shares a position; offline it may have none.
  const locate = new maplibregl.GeolocateControl({positionOptions:{enableHighAccuracy:true}, trackUserLocation:false, showAccuracyCircle:true});
  locate.on("error", () => report("This computer could not find its position. Tap the map to read a place's coordinates instead."));
  map.addControl(locate, "top-right");
  map.addControl(new maplibregl.ScaleControl({unit:"metric", maxWidth:120}), "bottom-left");

  maps = {map, archives, base, grid, gridOn, errors, protocol};
  const remember = () => {
    const c = map.getCenter();
    byId("maps-position").textContent = formatLatLon(c.lng, c.lat);
    try {
      sessionStorage.setItem(viewKey, JSON.stringify({center:[c.lng,c.lat], zoom:map.getZoom(), base:maps.base?.config.id,
        enabled:archives.filter(a => !a.basemap && a.visible).map(a => a.config.id), graticule:maps.gridOn}));
    } catch {}
    if (location.hash.startsWith("#maps")) {
      history.replaceState(history.state, "", "#maps?" + new URLSearchParams({at:[c.lat.toFixed(5), c.lng.toFixed(5), map.getZoom().toFixed(2)].join(",")}));
    }
  };
  maps.remember = remember;
  map.on("moveend", remember);
  map.on("error", event => report(event.error?.message || "A map tile could not be read."));
  map.on("click", event => showCard(event.lngLat, event.point));
  map.on("mousemove", event => {
    const ids = overlayLayerIds();
    map.getCanvas().style.cursor = ids.length && map.queryRenderedFeatures(hitBox(event.point),{layers:ids}).length ? "pointer" : "";
  });
  await new Promise(resolve => map.once("load", resolve));
  remember();
  status.textContent = errors.join(" · ");
  const api = {tabs, cardActions, tapHandlers, showTab, report, refresh: () => renderPanel(), node, download};
  for (const path of extensions) {
    try { await (await import(path)).attach(maps, api); }
    catch (error) { errors.push(error.message); status.textContent = errors.join(" · "); }
  }
  return maps;
}

function attributionHTML(config) {
  const span = document.createElement("span");
  if (config.license_url && /^https?:\/\//i.test(config.license_url)) {
    const link = document.createElement("a");
    link.href = config.license_url;
    link.target = "_blank";
    link.rel = "noopener";
    link.textContent = config.attribution || config.name;
    span.append(link);
  } else {
    span.textContent = config.attribution || "";
  }
  return span.innerHTML;
}

function report(message) {
  const status = byId("maps-status");
  if (status) status.textContent = message;
}

// ── Layers ─────────────────────────────────────────────────────────────
export function setVisible(archive, visible) {
  archive.visible = visible;
  for (const layer of archive.layers) maps.map.setLayoutProperty(layer.id, "visibility", visible ? "visible" : "none");
}
function setBase(archive) {
  for (const a of maps.archives.filter(x => x.basemap)) setVisible(a, a === archive);
  maps.base = archive;
  const earth = archive?.layers.some(l => l.id.endsWith("-earth"));
  maps.map.setPaintProperty("paper", "background-color", earth ? atlas.sea : atlas.paper);
}
function fitArchive(archive) {
  const h = archive.header;
  maps.map.fitBounds([[h.minLon,h.minLat],[h.maxLon,h.maxLat]], {padding:32, maxZoom:15, duration:0});
}

const sizeNumber = new Intl.NumberFormat(undefined, {maximumFractionDigits:1});
function size(bytes) {
  if (!bytes) return "";
  const power = Math.min(3, Math.floor(Math.log(bytes) / Math.log(1024)));
  return sizeNumber.format(bytes / 1024 ** power) + " " + ["B","KiB","MiB","GiB"][power];
}
const groupNames = {water:"Water", food:"Food and foraging", shelter:"Shelter", medical:"Medical", context:"Land and protection"};
const groupName = category => groupNames[category] || (category ? category.charAt(0).toUpperCase() + category.slice(1) : "Other layers");

function layerRow(archive, input) {
  const row = node("li", "map-layer");
  const label = node("label");
  label.append(input, node("span", "map-layer-name", archive.config.name));
  const meta = node("span", "map-layer-size", size(archive.config.size_bytes));
  label.append(meta);
  row.append(label);
  if (archive.config.description) row.append(node("p", "map-layer-about", archive.config.description));
  const fit = node("button", "text-button map-layer-fit", "Show area");
  fit.type = "button";
  fit.setAttribute("aria-label", "Show the area of " + archive.config.name);
  fit.addEventListener("click", () => fitArchive(archive));
  row.append(fit);
  return row;
}

function renderLayers(panel) {
  panel.replaceChildren();
  const basemaps = maps.archives.filter(a => a.basemap), overlays = maps.archives.filter(a => !a.basemap);
  const baseSection = node("section", "map-group");
  baseSection.append(node("h3", "map-group-title", "Basemap"));
  const baseList = node("ul", "map-layers");
  for (const archive of basemaps) {
    const input = node("input");
    input.type = "radio";
    input.name = "map-basemap";
    input.checked = archive === maps.base;
    input.addEventListener("change", () => { setBase(archive); maps.remember(); });
    baseList.append(layerRow(archive, input));
  }
  const plain = node("input");
  plain.type = "radio";
  plain.name = "map-basemap";
  plain.checked = !maps.base;
  plain.addEventListener("change", () => { setBase(null); maps.remember(); });
  const plainRow = node("li", "map-layer");
  const plainLabel = node("label");
  plainLabel.append(plain, node("span", "map-layer-name", "Plain paper"));
  plainRow.append(plainLabel);
  if (!basemaps.length) plainRow.append(node("p", "map-layer-about", "No basemap on this drive. Add one, such as osm-finland or mml-topo-finland, with the Svalbard host."));
  baseList.append(plainRow);
  baseSection.append(baseList);
  panel.append(baseSection);

  if (overlays.length) {
    const section = node("section", "map-group");
    const head = node("div", "map-group-head");
    head.append(node("h3", "map-group-title", "Overlays"));
    const inputs = [];
    const all = (visible) => () => {
      for (const [archive, input] of inputs) { input.checked = visible; setVisible(archive, visible); }
      maps.remember();
    };
    const showAll = node("button", "text-button", "All"), hideAll = node("button", "text-button", "None");
    showAll.type = hideAll.type = "button";
    showAll.setAttribute("aria-label", "Show all overlays");
    hideAll.setAttribute("aria-label", "Hide all overlays");
    showAll.addEventListener("click", all(true));
    hideAll.addEventListener("click", all(false));
    head.append(showAll, hideAll);
    section.append(head);
    const groups = new Map();
    for (const archive of overlays) {
      const key = groupName(archive.config.category);
      if (!groups.has(key)) groups.set(key, []);
      groups.get(key).push(archive);
    }
    for (const [title, members] of [...groups].sort((x, y) => x[0].localeCompare(y[0]))) {
      section.append(node("h4", "map-subgroup", title));
      const list = node("ul", "map-layers");
      for (const archive of members.sort((x, y) => x.config.name.localeCompare(y.config.name))) {
        const input = node("input");
        input.type = "checkbox";
        input.checked = archive.visible;
        input.addEventListener("change", () => { setVisible(archive, input.checked); maps.remember(); });
        inputs.push([archive, input]);
        list.append(layerRow(archive, input));
      }
      section.append(list);
    }
    panel.append(section);
  }

  const gridSection = node("section", "map-group");
  gridSection.append(node("h3", "map-group-title", "Grid"));
  const gridLabel = node("label", "map-grid");
  const gridInput = node("input");
  gridInput.type = "checkbox";
  gridInput.checked = maps.gridOn;
  gridInput.addEventListener("change", () => {
    maps.gridOn = gridInput.checked;
    for (const layer of maps.grid) maps.map.setLayoutProperty(layer.id, "visibility", maps.gridOn ? "visible" : "none");
    maps.remember();
  });
  gridLabel.append(gridInput, node("span", "", "Graticule"));
  gridSection.append(gridLabel);
  panel.append(gridSection);
}

// ── The panel ──────────────────────────────────────────────────────────
const layersTab = {id:"layers", label:"Layers", render: renderLayers};
let activeTab = "layers";

function renderPanel() {
  const panel = byId("map-panel");
  const all = [layersTab, ...tabs];
  const list = byId("map-tabs");
  list.replaceChildren();
  list.hidden = all.length < 2;
  for (const tab of all) {
    const button = node("button", "map-tab", tab.label);
    button.type = "button";
    button.setAttribute("role", "tab");
    button.id = "map-tab-" + tab.id;
    button.setAttribute("aria-selected", String(tab.id === activeTab));
    button.setAttribute("aria-controls", "map-tab-panel");
    button.addEventListener("click", () => { activeTab = tab.id; renderPanel(); });
    list.append(button);
  }
  const body = byId("map-tab-panel");
  body.setAttribute("aria-labelledby", "map-tab-" + activeTab);
  (all.find(tab => tab.id === activeTab) || layersTab).render(body, maps);
  panel.hidden = false;
}
export function showTab(id) {
  activeTab = id;
  if (maps) renderPanel();
}

// export saves text as a download named name.
export function download(name, type, text) {
  const link = document.createElement("a");
  link.href = URL.createObjectURL(new Blob([text], {type}));
  link.download = name;
  document.body.append(link);
  link.click();
  link.remove();
  setTimeout(() => URL.revokeObjectURL(link.href), 1000);
}

// ── The card: one slip for whatever was tapped ─────────────────────────
const hitBox = point => [[point.x-6,point.y-6],[point.x+6,point.y+6]];
function overlayLayerIds() {
  return maps.archives.filter(a => !a.basemap && a.visible).flatMap(a => a.layers.map(l => l.id));
}
function archiveOf(layerId) {
  return maps.archives.find(a => layerId.startsWith(a.source + "-"));
}

// One feature as a slip: its layer, its name, then its other properties.
// Identifiers, projected coordinates and tile bookkeeping are left out.
function featureDetails(config, properties) {
  const section = node("section", "feature-details");
  section.append(node("h2", "", config.name));
  const entries = Object.entries(properties || {}).filter(([key, value]) =>
    value !== null && value !== "" && !/^(id|fid|ogc_fid|gml_id|objectid|x|y|easting|northing|_.*|tippecanoe.*)$/i.test(key));
  const nameKey = entries.find(([key]) => /^(name|nimi|label|title)$/i.test(key));
  if (nameKey) section.append(node("h3", "", String(nameKey[1])));
  const list = node("dl");
  for (const [key, value] of entries.slice(0, 14)) {
    if (nameKey && key === nameKey[0]) continue;
    const text = String(value);
    list.append(node("dt", "", key.replace(/[_-]+/g, " ").replace(/^./, c => c.toUpperCase())),
      node("dd", "", text.length > 300 ? text.slice(0, 297) + "…" : text));
  }
  if (list.childElementCount) section.append(list);
  return section;
}

let popup;
function showCard(lngLat, point) {
  if (tapHandlers.some(handle => handle(lngLat))) return;
  const map = maps.map;
  const sections = [], features = [];
  const ids = overlayLayerIds();
  // Areas answer for the exact point; small points and thin lines get a margin.
  // At low zoom one point can sit under several merged areas; the topmost
  // area answers for its overlay. Nearby points each get their own slip.
  if (ids.length) {
    let hits = map.queryRenderedFeatures(point, {layers:ids});
    const exact = hits.length > 0;
    if (!exact) hits = map.queryRenderedFeatures(hitBox(point), {layers:ids});
    const seen = new Set();
    for (const feature of hits) {
      const a = archiveOf(feature.layer.id);
      const key = exact || /Polygon/.test(feature.geometry.type) ? a.source : a.source + ":" + (feature.id ?? JSON.stringify(feature.properties));
      if (seen.has(key) || sections.length >= 3) continue;
      seen.add(key);
      sections.push(featureDetails(a.config, feature.properties));
      features.push({feature, archive:a});
    }
  }
  // Without an overlay feature, a named basemap feature (a lake, a hill) answers.
  if (!sections.length && maps.base) {
    const named = map.queryRenderedFeatures(hitBox(point), {layers:maps.base.layers.map(l => l.id)})
      .find(f => f.properties?.name || f.properties?.type);
    if (named) {
      sections.push(featureDetails(maps.base.config, named.properties));
      features.push({feature:named, archive:maps.base});
    }
  }
  openCard(lngLat, sections, features);
}

// openCard pins a card at lngLat: the given sections, the place's
// coordinates, and the actions other parts offer for it.
function openCard(lngLat, sections, features) {
  const map = maps.map;
  const body = node("div", "map-card");
  body.append(...sections);
  const place = node("section", "map-card-place");
  const where = node("p", "map-card-coordinates");
  where.append(node("span", "", formatLatLon(lngLat.lng, lngLat.lat)), node("span", "", formatTM35(lngLat.lng, lngLat.lat) + " (ETRS-TM35FIN)"));
  const copy = node("button", "text-button", "Copy");
  copy.type = "button";
  copy.setAttribute("aria-label", "Copy coordinates");
  copy.addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText(lngLat.lat.toFixed(6) + ", " + lngLat.lng.toFixed(6));
      copy.textContent = "Copied";
    } catch { copy.textContent = "Copy failed"; }
  });
  place.append(where, copy);
  body.append(place);
  if (cardActions.length) {
    const actions = node("div", "map-card-actions");
    for (const action of cardActions) {
      const button = node("button", "button secondary", action.label);
      button.type = "button";
      button.addEventListener("click", () => { popup?.remove(); action.run(lngLat, features[0], maps); });
      actions.append(button);
    }
    body.append(actions);
  }
  popup?.remove();
  popup = new maplibregl.Popup({maxWidth:"none", focusAfterOpen:false}).setLngLat(lngLat).setDOMContent(body).addTo(map);
}

// ── Opening and closing ────────────────────────────────────────────────
// open shows the Maps view. params may name a layer to show and fit
// (layer=<id>) or a place (at=lat,lon,zoom).
export async function open(params) {
  byId("maps-view").hidden = false;
  document.body.classList.add("maps-route");
  try {
    building ||= build();
    await building;
  } catch (error) {
    building = undefined;
    report(error.message);
    byId("maps-canvas").replaceChildren();
    byId("map-panel").hidden = true;
    return;
  }
  renderPanel();
  maps.map.resize();
  const layer = params.get("layer");
  const archive = layer && maps.archives.find(a => a.config.id === layer);
  if (archive) {
    if (archive.basemap) setBase(archive);
    else setVisible(archive, true);
    fitArchive(archive);
    renderPanel();
  }
  const at = (params.get("at") || "").split(",").map(Number);
  if (at.length === 3 && at.every(Number.isFinite)) maps.map.jumpTo({center:[at[1], at[0]], zoom:at[2]});
  maps.remember();
}

// showPlace flies to a found place and opens its card. place has a name and
// may have kind, area, elevation, source and zoom.
export function showPlace(lngLat, place) {
  if (!maps) return;
  const section = node("section", "feature-details");
  if (place.source) section.append(node("h2", "", place.source));
  section.append(node("h3", "", place.name));
  const list = node("dl");
  for (const [term, value] of [["Kind", place.kind], ["Area", place.area], ["Also", place.names], ["Elevation", place.elevation != null ? place.elevation + " m" : ""]]) {
    if (value) list.append(node("dt", "", term), node("dd", "", value));
  }
  if (list.childElementCount) section.append(list);
  maps.map.flyTo({center:[lngLat.lng, lngLat.lat], zoom: place.zoom ?? Math.max(maps.map.getZoom(), 13), duration: 600});
  const hit = {feature:{properties:{name:place.name, kind:place.kind, area:place.area}}, archive:{config:{name:place.source || "Search"}}};
  maps.map.once("moveend", () => openCard(lngLat, [section], [hit]));
}

export function close() {
  popup?.remove();
  byId("maps-view").hidden = true;
  byId("map-panel").hidden = true;
  document.body.classList.remove("maps-route");
}

export function current() {
  return maps;
}
