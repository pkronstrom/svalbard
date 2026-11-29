"use strict";

const byId = id => document.getElementById(id);
// The atlas names the drive's menu groups. Which group an entry is in, its
// format and what can be done with it all come from the inventory; legacy
// lists the type names older catalogue links used.
const collections = [
  {name:"Reading room", types:["library"], legacy:["Archives", "Documents"], description:"Books, encyclopaedias & field guides"},
  {name:"Atlas", types:["maps"], legacy:["Maps"], description:"Maps, geography & the natural world"},
  {name:"Instruments", types:["apps", "Saved apps"], legacy:["Apps"], description:"Applications & saved work"},
  {name:"Intelligence", types:["local-ai", "skills"], legacy:["Local AI", "Skills"], description:"Assistants, models & skills"},
  {name:"Libraries", types:["libraries"], legacy:["Libraries"], description:"Software, source & documentation"},
  {name:"Tools", types:["tools", "datasets"], legacy:["Tools", "Datasets"], description:"Utilities, data & shell access"},
  {name:"Settings", types:["settings"], legacy:["Settings"], description:"Drive configuration"}
];
const legacyRoutes = new Map();
let indexCollapsed;
function collectionFilter(collection) {
  return "collection:" + collection.name;
}
function collectionOf(type) {
  return collections.find(collection => collection.types.includes(type) || collection.legacy?.includes(type));
}
const romanNumerals = ["I","II","III","IV","V","VI","VII","VIII","IX","X"];
function collectionURL(collection) {
  return "#overview?" + new URLSearchParams({type:collectionFilter(collection)});
}
const nameOrder = new Intl.Collator(undefined, {numeric: true, sensitivity: "base"});
const serviceStatus = {
  starting: "Starting…", running: "Running", stopping: "Stopping…", failed: "Failed"
};
const entries = new Map();
const states = new Map();
const activeRequests = new Set();
let inventory;
let selection;
let model = "";
// A dataset opened in an app, such as SQLiteViz, opens the app's one server
// at the dataset's launch path.
let launchPath = "";
let route = "";
let polling = false;
let closed = false;
let pollTimer;
let searchRead = 0;
let articleService = "";
let articleOpen = false;
let searchRequest = 0;
let shownQuery = "";
let queuedLaunch;
const shellItem = {label: "Terminal", group: "Tools", icon: "terminal", terminal: true,
  description: "Open your shell in the vault folder."};

function node(tag, css, text) {
  const element = document.createElement(tag);
  if (css) element.className = css;
  if (text) element.textContent = text;
  return element;
}

function button(label, css, click) {
  const element = node("button", "button " + css, label);
  element.type = "button";
  element.addEventListener("click", click);
  return element;
}

function externalLink(label, address) {
  const element = node("a", "button secondary", label + " ↗");
  element.href = address;
  element.target = "_blank";
  element.rel = "noopener noreferrer";
  return element;
}

function note(target, message, error = false) {
  target.textContent = message;
  target.classList.toggle("error", error);
  target.hidden = !message;
}

async function request(path, data) {
  const options = data === undefined ? {} : {
    method: "POST",
    headers: {"Content-Type": "application/json", "X-Svalbard-Request": "1"},
    body: JSON.stringify(data)
  };
  const response = await fetch(path, options);
  if (!response.ok) throw new Error((await response.text()).trim() || "The drive did not respond.");
  return response.json();
}

function itemSearchText(item) {
  const tags = Array.isArray(item.tags) ? item.tags : [];
  return [item.group, item.label, item.summary, item.description, item.note, item.savedPath, item.recipeId, item.id, item.format, ...tags]
    .filter(Boolean).join(" ").toLowerCase();
}

function overviewType(item) {
  return item.groupId || item.group;
}
function actionOf(item, kind) {
  return item.actions?.find(action => action.kind === kind);
}
// A collection's rows under their menu subheadings, in the drive's menu
// order: the first entry under a heading places the heading.
function sectionsOf(collection, items) {
  const sections = new Map();
  for (const type of collection.types) for (const item of items) {
    if (overviewType(item) !== type) continue;
    const heading = item.subheader || item.group;
    if (!sections.has(heading)) sections.set(heading, []);
    sections.get(heading).push(item);
  }
  return sections;
}

function previewURL(item) {
  if (!item.image?.url) return "";
  try {
    const url = new URL(item.image.url, location.origin);
    if (url.origin === location.origin && !url.username && !url.password) return url.href;
  } catch {
    // A missing or malformed preview uses the item icon.
  }
  return "";
}

function itemPreview(item, css) {
  const preview = node("div", "preview " + css);
  preview.dataset.type = overviewType(item);
  const src = previewURL(item);
  if (src) {
    const image = node("img");
    image.alt = item.image.alt || "";
    image.loading = "lazy";
    image.decoding = "async";
    image.className = "preview-image";
    image.addEventListener("load", () => { image.classList.add("loaded"); });
    image.addEventListener("error", () => { image.remove(); });
    preview.append(image);
    image.src = src;
  }
  return preview;
}

// One short code per row, as a bibliographic register would print it.
function formatOf(item) { return item.format || "—"; }
// The label's remainder after a dash is a subtitle; installer boilerplate and
// summaries that only repeat the title are not.
function itemSubtitle(item) {
  const title = displayTitle(item);
  const remainder = item.label?.slice(title.length).replace(/^[\s—–-]+/, "") || "";
  let summary = (item.summary || item.description || "").trim();
  if (summary.startsWith(title)) summary = summary.slice(title.length).replace(/^[\s—–:,-]+/, "");
  // "Browse the X archive." or "Open X." only restate the label.
  const restated = summary.replace(/^(browse|open|start)\s+(the\s+)?/i, "").replace(/(\s+(archive|map|app|document))?\.?$/i, "").toLowerCase();
  if (restated !== summary.toLowerCase() && [title, item.label].some(text => text?.toLowerCase() === restated)) summary = "";
  const text = /\p{L}/u.test(summary) ? summary : remainder;
  return text && text[0].toUpperCase() + text.slice(1);
}
const sizeNumber = new Intl.NumberFormat(undefined, {maximumFractionDigits:1});
function sizeOf(item) {
  if (!item.bytes) return "—";
  const power = Math.min(3, Math.floor(Math.log(item.bytes) / Math.log(1024)));
  return sizeNumber.format(item.bytes / 1024 ** power) + " " + ["B","KiB","MiB","GiB"][power];
}
// A map entry opens the Maps view with its layer shown and fitted.
function mapRoute(item) {
  return "maps?" + new URLSearchParams({layer:item.id});
}
function overviewRow(item, level) {
  const row = node("li", "overview-row");
  const link = node("a", "register-link");
  link.href = "#" + (actionOf(item, "map") ? mapRoute(item) : item.route);
  // A library or skill's id is a path; its version says more.
  const accession = item.kind === "source" ? item.note || "" : item.id || item.savedPath?.replace(/\/index\.html?$/i, "") || "—";
  const id = node("span", "register-id", accession.length>18 ? accession.slice(0,10)+"…"+accession.slice(-7) : accession);
  id.title = accession;
  const content = node("div", "overview-copy");
  const copy = node("div");
  const title = node("h" + level, "overview-name", displayTitle(item));
  copy.append(title);
  const summary = itemSubtitle(item);
  if (summary) copy.append(node("p", "overview-summary", summary));
  if(item.missing) copy.append(node("p","error","File missing from drive"));
  content.append(copy);

  link.setAttribute("aria-label", "Open " + item.label);
  link.append(id, content, node("span","register-format",formatOf(item)), node("span","register-size",sizeOf(item)));
  if (item.service) link.lastElementChild.append(serviceMark(item.service));
  link.addEventListener("click", event => {
    if (event.button || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
    event.preventDefault();
    history.replaceState({...history.state, selected:item.route, scroll:window.scrollY}, "");
    history.pushState({catalogue:location.hash,returnState:history.state}, "", link.hash);
    renderRoute();
    window.scrollTo(0,0);
    byId("item-title").focus({preventScroll:true});

  });
  row.append(link);
  return row;
}

function buildNavigation(data) {
  inventory = data;
  initIndex();
  byId("vault").textContent = data.drive + (data.preset ? " · " + data.preset : "");
  // Search always finds the drive's items; its articles too when indexed.
  byId("search-nav").hidden = false;
  byId("maps-nav").hidden = !data.hasMaps;

  data.groups.forEach((group, index) => {
    const items = group.items.filter(item => item.kind !== "search");
    if (!items.length) return;
    items.forEach((item, position) => {
      const legacy = "item-" + index + "-" + position;
      const stable = "resource/" + encodeURIComponent(group.id || group.label) + "/" + encodeURIComponent(item.id || item.source || item.label);
      const entry = {...item, group: group.label, groupId: group.id || group.label, route: entries.has(stable) ? legacy : stable};
      legacyRoutes.set(legacy, entry.route);
      entries.set(entry.route, entry);
    });
  });
  syncOverviewTypes();
}

function syncOverviewTypes() {
  const items = Array.from(entries.values());
  renderCollections(items);
  for (const [id,label,values] of [["overview-subject","All subjects",items.flatMap(item=>item.tags || [])], ["overview-format","All formats",items.map(formatOf)]]) {
    const select = byId(id), previous = select.value;
    select.replaceChildren(new Option(label,""), ...Array.from(new Set(values)).sort(nameOrder.compare).map(value=>new Option(value,value)));
    if (values.includes(previous)) select.value = previous;
  }
  const control = byId("overview-type");
  const selected = control.value;
  control.replaceChildren(new Option("All collections", ""), ...availableCollections(items).map(c => new Option(c.name, collectionFilter(c))));
  if ([...control.options].some(option => option.value === selected)) control.value = selected;
}

// Collections in cover order; a type no collection claims becomes its own.
function availableCollections(items) {
  const types = new Set(items.map(overviewType));
  const known = new Set(collections.flatMap(collection => collection.types));
  const additional = [...types].filter(type => !known.has(type)).sort(nameOrder.compare).map(name => ({name, types:[name]}));
  return [...collections, ...additional].filter(collection => collection.types.some(type => types.has(type)));
}

function renderCollections(items) {
  const counts = new Map();
  for (const item of items) {
    const type = overviewType(item);
    counts.set(type, (counts.get(type) || 0) + 1);
  }
  const available = availableCollections(items);
  byId("collections").replaceChildren(...available.map(collection => {
    const {name, types, description} = collection;
    const count = types.reduce((sum,type) => sum + (counts.get(type) || 0),0);
    const line = node("li");
    const link = node("a", "collection-link");
    link.href = collectionURL(collection);
    link.append(node("span", "collection-name", name), node("span", "collection-count", String(count).padStart(2, "0")));
    if (description) link.append(node("span", "collection-description", description));
    line.append(link);
    return line;
  }));
  renderIndex(available,items);
  byId("cover-total").textContent = items.length + (items.length === 1 ? " entry" : " entries") + " in the catalogue";
}

function renderHome() {
  const items = Array.from(entries.values());
  const count = items.length;

  byId("home-content").hidden = !count;
  const terms = byId("overview-filter").value.trim().toLowerCase().split(/\s+/);
  const query = byId("overview-filter").value.trim();
  const articles = byId("article-search");
  articles.hidden = !query;
  articles.textContent = "Search everything for “" + query + "” →";
  articles.href = "#search?" + new URLSearchParams({q:query});
  const selected = byId("overview-type").value;
  const shown = availableCollections(items);
  const collection = shown.find(group => selected === collectionFilter(group));
  const visible = items.filter(item => {
    if (collection && !collection.types.includes(overviewType(item))) return false;
    if (byId("overview-subject").value && !item.tags?.includes(byId("overview-subject").value)) return false;
    if (byId("overview-format").value && formatOf(item) !== byId("overview-format").value) return false;
    const description = query ? itemSearchText(item) : "";
    return terms.every(term => description.includes(term));
  });
  const byName = byId("overview-order").value === "name";
  if (byName) visible.sort((a, b) => nameOrder.compare(a.label, b.label));
  const output = byId("home-links");
  output.replaceChildren();
  const resultCount = visible.length;
  byId("home-title").textContent = collection?.name || "Catalogue";
  note(byId("collection-description"), collection?.description || "");
  byId("refresh").hidden = collection?.name !== "Instruments";
  note(byId("inventory-summary"), count ? resultCount + (resultCount === 1 ? " entry" : " entries") : "Empty catalogue");
  byId("clear-filters").hidden = !collection && !query && !byId("overview-format").value && !byId("overview-subject").value;
  const filtered = query || byId("overview-format").value || byId("overview-subject").value;
  note(byId("overview-results"), filtered && !resultCount ? "No matches. Try another term or clear a filter." : "");

  let level = 2;
  const register = rows => {
    const list = node("ul", "overview-rows");
    list.setAttribute("role", "list");
    list.append(...rows.map(item => overviewRow(item, level)));
    return list;
  };
  if (byName) { output.append(register(visible)); return; }
  level = collection ? 3 : 4;
  // By collection: each collection's rows under the drive's menu subheadings.
  for (const [position, group] of (collection ? [collection] : shown).entries()) {
    const sections = sectionsOf(group, visible);
    if (!sections.size) continue;
    const section = node("section", "register-group");
    if (!collection) {
      const heading = node("h2", "overview-heading");
      heading.append(node("span", "overview-numeral", (romanNumerals[shown.indexOf(group)] || position + 1) + "."), group.name);
      section.append(heading);
    }
    for (const [title, rows] of sections) {
      if (sections.size > 1) section.append(node(collection ? "h2" : "h3", "overview-subheading", title));
      section.append(register(rows));
    }
    output.append(section);
  }
}

function markSelection() {
  for(const link of document.querySelectorAll(".resource-link[aria-current]")) if(link.hash!=="#"+selection?.route) link.removeAttribute("aria-current");
  const type = selection ? overviewType(selection) : byId("overview-type").value;
  const current = collections.find(c => collectionFilter(c) === type) || collectionOf(type);
  for (const link of document.querySelectorAll(".collection-label")) {
    if ((selection || route === "overview") && link.dataset.collection === (current ? collectionFilter(current) : type)) link.setAttribute("aria-current","location");
    else link.removeAttribute("aria-current");
  }
  const fromSearch = articleOpen && (route === "read" || history.state?.fromSearch);
  const view = fromSearch ? "search" : selection && route !== "terminal" ? "overview" : route;
  for (const link of byId("work-nav").querySelectorAll("a")) {
    if (link.hash === "#" + view) link.setAttribute("aria-current", route === view ? "page" : "location");
    else link.removeAttribute("aria-current");
  }
}

function isActive(state) {
  return ["starting", "running", "stopping"].includes(state?.status);
}

function updateServiceMark(mark, state) {
  mark.hidden = !isActive(state);
  const label = serviceUnknown ? "Unknown" : state?.status === "running" ? "Served" : serviceStatus[state?.status] || "";
  mark.dataset.status=serviceUnknown?"unknown":state?.status || "stopped";
  mark.textContent = label;
  mark.title = label;
  mark.setAttribute("aria-label", label);
}

// Focus view keeps the content in the window and hides everything else but
// one toolbar; the corner icon puts the content alone into fullscreen.
const fullscreenIcon='<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4 9V4h5M15 4h5v5M20 15v5h-5M9 20H4v-5"/></svg>';
function focusControl() {
  const focus=button("Focus view","quiet-button",()=>{
    document.body.classList.toggle("reader-focus");
    syncFocusLabels();
  });
  focus.dataset.focusView="";
  const controls=document.createDocumentFragment();
  controls.append(focus);
  if(document.fullscreenEnabled){
    const full=button("","quiet-button icon-button",async()=>{
      if(document.fullscreenElement) return document.exitFullscreen();
      const reader=byId("reader");
      await (reader.hidden ? byId("source-view") : reader).requestFullscreen().catch(()=>{});
    });
    full.innerHTML=fullscreenIcon;
    full.dataset.fullscreen="";
    controls.append(full);
  }
  syncFocusLabels(controls);
  return controls;
}
function syncFocusLabels(root=document) {
  const focused=document.body.classList.contains("reader-focus"), full=Boolean(document.fullscreenElement);
  for(const el of root.querySelectorAll("[data-focus-view]")){el.textContent=focused?"Exit focus view":"Focus view";el.setAttribute("aria-pressed",String(focused));}
  for(const el of root.querySelectorAll("[data-fullscreen]")){el.title=full?"Exit full screen":"Full screen";el.setAttribute("aria-label",el.title);}
}
document.addEventListener("fullscreenchange",()=>syncFocusLabels());
document.addEventListener("keydown",event=>{if(event.key==="Escape" && !document.fullscreenElement && document.body.classList.contains("reader-focus")){document.body.classList.remove("reader-focus");syncFocusLabels();}});
function serviceDisclosure(container, id, state, stop) {
  const panel = node("div", "service-panel");
  panel.id = id;
  panel.hidden = true;
  const toggle = button("Inspector", "inspector-toggle", () => {
    panel.hidden = !panel.hidden;
    toggle.setAttribute("aria-expanded", String(!panel.hidden));
  });
  toggle.setAttribute("aria-expanded", "false");
  toggle.setAttribute("aria-controls", id);
  toggle.setAttribute("aria-label", "Inspector");
  const item=selection;
  for(const [label,value] of [["Accession",item?.id || item?.savedPath],["Path",item?.source || item?.savedPath || item?.parts?.[0]?.path],["Format",item && formatOf(item)],["Size",item?.bytes && sizeOf(item)],["Recipe",item?.recipeId]]) {
    if(value)panel.append(node("span","service-state",label+" · "+value));
  }
  if(item?.id)panel.append(button("Copy ID","quiet-button",async event=>{const el=event.currentTarget;try{await navigator.clipboard.writeText(item.id);el.textContent="Copied";}catch{el.textContent=item.id;}}));
  if(state) {
    panel.append(node("span", "service-state", "Service · " + registerState(state.status)));
    const service=item?.service || articleService;
    const records=registry.records.filter(r=>r.keys.includes(service));
    const affected=[...new Set(records.flatMap(r=>r.resources))];
    if(affected.length>1)panel.append(node("span","service-state","Shared by "+affected.join(", ")));
    panel.append(node("span","service-state","Stopping interrupts other open views of this resource."));
    if(stop)panel.append(stop);
    if(records.length===1 && records[0].status==="running")panel.append(button("Restart service","quiet-button",()=>controlServices("restart",records[0])));
    const register=node("a","button quiet-button","Service register");register.href="#services";panel.append(register);
  }
  container.append(toggle, panel);
}

function showState(key, state) {
  if (JSON.stringify(states.get(key)) === JSON.stringify(state)) return;
  states.set(key, state);
  for (const badge of document.querySelectorAll('[data-service="' + CSS.escape(key) + '"]')) updateServiceMark(badge, state);
  if (selection?.service === key && !articleOpen) renderItem();
  if (state.status === "stopped" && queuedLaunch?.service === key) {
    const item = queuedLaunch;
    queuedLaunch = undefined;
    if (selection === item) act(item);
  }
  if (articleOpen && articleService === key && unavailableReader(state)) {
    byId("reader-frame")?.remove();byId("archive-text")?.remove();byId("archive-tools")?.remove();
    const message=byId("reader-status");note(message,"Service stopped. ");
    message.append(button("Reopen","quiet-button",renderRoute));
  }
}

function schedulePoll(delay) {
  clearTimeout(pollTimer);
  if (!document.hidden) pollTimer = setTimeout(poll, delay);
}

// reloadInventory lists what an update added to or removed from the drive
// while the atlas was open; the page being read stays as it is.
async function reloadInventory() {
  const data = await request("/api/inventory");
  entries.clear();
  legacyRoutes.clear();
  buildNavigation(data);
  await refreshPages();
}

// closeAtlas stops the atlas and every service it started, then says so.
async function closeAtlas() {
  const button = byId("close-atlas");
  button.disabled = true;
  try {
    await request("/api/quit", {});
  } catch (error) {
    button.disabled = false;
    button.querySelector(".tab-label").textContent = "Could not close: " + error.message;
    return;
  }
  closed = true;
  clearTimeout(pollTimer);
  const notice = node("main", "closed-notice");
  notice.append(node("h1", "", "Svalbard is closed"), node("p", "", "Its readers and services have stopped. You can close this tab; open Svalbard from the drive again to come back."));
  document.body.className = "closed";
  document.body.replaceChildren(notice);
}

async function poll() {
  if (polling || closed || document.hidden) return;
  polling = true;
  const connection = byId("connection");
  const previouslyUnknown=serviceUnknown;
  try {
    registry = await request("/api/registry");
    serviceUnknown = false;
    // A failed reload is tried again on the next poll.
    if (registry.inventory !== inventory.generation) await reloadInventory().catch(() => {});
    for (const [key, state] of Object.entries(registry.jobs)) showState(key, state);
    connection.classList.remove("offline");
    connection.lastElementChild.textContent = "Local session";
  } catch {
    serviceUnknown=true;
    connection.classList.add("offline");
    connection.lastElementChild.textContent = "Disconnected";
  } finally {
    if(serviceUnknown!==previouslyUnknown) {
      for(const badge of document.querySelectorAll("[data-service]"))updateServiceMark(badge,states.get(badge.dataset.service));
      if(selection?.service && !articleOpen)renderItem();
    }
    renderServices();
    polling = false;
    const active = [...states.values()].some(isActive);
    schedulePoll(active || route === "services" || byId("service-drawer").open ? 1000 : 10000);
  }
}

async function act(item, stop = false) {
  if (activeRequests.has(item.service)) return;
  activeRequests.add(item.service);
  const status = byId("item-status");
  const controls = byId("item-controls");
  if (item === selection) {
    controls.querySelectorAll("button").forEach(button => { button.disabled = true; });
    note(status, stop ? "Stopping…" : "Starting…");
  }
  let result;
  try {
    const data = model && actionOf(item, "serve")?.chooseModel && !stop ? {model} : {};
    result = await request("/api/services/" + item.service + (stop ? "/stop" : ""), data);
  } catch (error) {
    if (item === selection) {
      controls.querySelectorAll("button").forEach(button => { button.disabled = false; });
      note(status, error.message, true);
    }
  } finally {
    activeRequests.delete(item.service);
  }
  if (result) { showState(item.service, result); schedulePoll(250); }
}

// An open action shows the entry that owns the service, such as Open WebUI
// for a model or SQLiteViz for a database, and starts it there.
let pendingOpen;
function openWith(action) {
  const owners = [...entries.values()].filter(entry => entry.service === action.service && actionOf(entry, "serve"));
  const owner = owners.find(entry => !entry.launchPath) || owners[0];
  if (!owner) return;
  pendingOpen = action;
  location.hash = "#" + owner.route;
}

// The entry for a recipe, such as a companion or the tool data opens in.
function entryOfRecipe(id) {
  return [...entries.values()].find(entry => entry.recipeId === id);
}

// The tools an item opens in, each with the open action of the item's menu
// row for that tool: its own row for the first tool, <item>@<tool> for the
// others. A row folded into a dataset left its action on the dataset. A tool
// without a row, such as a command-line tool, is left out.
function openWithActions(item) {
  const found = [];
  if (!item.recipeId) return found;
  for (const tool of item.relations?.opened_by || []) {
    const app = [...entries.values()].find(entry => entry.recipeId === tool && entry.service);
    if (!app) continue;
    const own = item.actions?.find(action => action.kind === "open" && action.service === app.service);
    const row = [...entries.values()].find(entry => entry.service === app.service && [item.recipeId, item.recipeId + "@" + tool].includes(entry.id));
    const action = own || (row && {kind: "open", service: row.service, launchPath: row.launchPath || ""});
    if (action) found.push({label: displayTitle(app), action});
  }
  return found;
}

// renderRelations lists what the item's recipe needs, is served by, goes
// with and opens in, each line only when it names something.
function renderRelations(item) {
  const target = byId("item-recipe");
  target.replaceChildren();
  const relations = item.relations || {};
  const name = id => { const entry = entryOfRecipe(id); return entry ? displayTitle(entry) : id; };
  const line = (label, parts) => {
    if (!parts.length) return;
    const row = node("p", "", label + ": ");
    parts.forEach((part, index) => row.append(index ? ", " : "", part));
    target.append(row);
  };
  line("Needs", (relations.needs || []).map(name));
  line("Served by", (relations.served_by || []).map(name));
  line("Goes with", (relations.companions || []).map(id => {
    const partner = entryOfRecipe(id);
    if (!partner) return id;
    const section = collections.find(collection => collection.types.includes(overviewType(partner)))?.name || partner.group;
    const link = node("a", "", displayTitle(partner) + " · " + section);
    link.href = "#" + partner.route;
    return link;
  }));
  line("Open with", openWithActions(item).map(({label, action}) => button(label, "text-button", () => openWith(action))));
  target.hidden = !target.childElementCount;
}

function closeReader() {
  byId("reader").hidden = true;
  delete byId("viewport").dataset.reader;
  byId("reader-frame")?.remove();
  byId("archive-tools")?.remove();
  byId("archive-text")?.remove();
  byId("archive-results")?.remove();
  byId("reader").classList.remove("archive");
  byId("search-disclosure").replaceChildren();
  note(byId("reader-status"), "");
}

// appAddress opens a launch path in the running app at url. {origin} in the
// path is the app server's origin, escaped as a query value, as the drive's
// apps.LaunchURL fills it in: an app handed a file's URL needs it absolute.
function appAddress(url, path) {
  if (!path.includes("{origin}")) return url + path;
  try {
    return url + path.replaceAll("{origin}", encodeURIComponent(new URL(url).origin));
  } catch {
    return url;
  }
}

function readerURL(address) {
  try {
    const url = new URL(address);
    const local = url.protocol === "http:" && ["127.0.0.1", "localhost"].includes(url.hostname);
    if (local && url.origin !== location.origin && !url.username && !url.password) return url;
  } catch {
    // A missing or stale browser history entry has no usable address.
  }
  return null;
}

function showReader(label, address, kind, fromSearch = false) {
  const url = readerURL(address);
  if (!url) return false;

  let frame = byId("reader-frame");
  if (frame?.dataset.original !== url.href) {
    frame?.remove();
    byId("archive-tools")?.remove();
    byId("archive-text")?.remove();
    byId("archive-results")?.remove();
    frame = node("iframe");
    frame.id = "reader-frame";
    frame.dataset.original = url.href;
    frame.referrerPolicy = "no-referrer";
    const pdf = url.pathname.toLowerCase().endsWith(".pdf");
    let embedded = url;
    const archivedPDF = pdf && kind === "browse" && archiveFrameURL(url);
    if (pdf && (kind === "documents" || archivedPDF)) {
      embedded = new URL("/.svalbard-reader/", archivedPDF || url);
      const resume = !url.hash && !fromSearch && pdfStartPage(selection);
      embedded.searchParams.set("file", url.pathname + (resume ? "#page=" + resume : url.hash));
      if (resume) frame.dataset.resumed = "1";
    } else if (!pdf) {
      frame.setAttribute("sandbox", "allow-scripts allow-same-origin allow-forms allow-downloads");
      if (kind === "browse" && url.pathname === "/viewer" && url.hash) {
        embedded = new URL("/content/" + encodeURIComponent(decodeURIComponent(url.hash.slice(1))) + "/", url);
      }
    }
    const archive = kind === "browse" && !pdf && selection?.source?.endsWith(".zim");
    byId("reader").classList.toggle("archive", Boolean(archive));
    if (archive) archiveToolbar(selection, frame, fromSearch);
    if (!archive) frame.src = embedded.href;
    else if(!frame.hidden) {frame.hidden=true;adaptArchive(selection,frame,url);}
    byId("reader").append(frame);
  }
  frame.title = label;
  byId("reader").hidden = false;
  byId("reader-bar").hidden = !fromSearch;
  byId("reader-link").href = url.href;
  byId("reader-title").textContent = label;
  byId("viewport").dataset.reader = fromSearch ? "search" : "item";
  return true;
}

function archiveToolbar(item, frame, fromSearch) {
  const tools = node("form", "archive-tools");
  tools.id = "archive-tools";
  const home = node("a", "button quiet-button", "Contents");
  home.href = "#" + item.route;
  const field = node("input");
  field.type = "search"; field.required = true; field.maxLength = 500;
  field.placeholder = "Search " + displayTitle(item) + "…"; field.setAttribute("aria-label", "Search this archive");
  const submit = node("button", "button secondary", "Search");
  submit.type = "submit";
  // A back step beside the page, for readers far from the browser's own; it
  // also steps back inside an archive's original layout.
  const back = button("←", "quiet-button icon-button archive-back", () => history.back());
  back.title = "Back"; back.setAttribute("aria-label", "Back");
  tools.append(back, home, field, submit);
  const results = node("div", "archive-results");
  results.id = "archive-results";
  (fromSearch ? byId("article-tools") : byId("reader-tools")).append(tools);
  byId("reader").append(results);
  home.onclick = event => {
    if (location.hash === home.hash) { event.preventDefault(); renderRoute(); }
  };
  tools.onsubmit = event => {
    event.preventDefault();
    const query = field.value.trim();
    if (query) location.hash = item.route + "?" + new URLSearchParams({within:query});
  };
  const query = new URLSearchParams(location.hash.split("?")[1]).get("within");
  if (fromSearch || !query) return;
  field.value = query;
  frame.hidden = true;
  results.setAttribute("role", "region");
  results.setAttribute("aria-label", "Archive results");
  results.textContent = "Searching archive…";
  request("/api/archives/" + item.service + "/search", {query}).then(hits => {
    if (!results.isConnected) return;
    results.replaceChildren(node("p","catalog-count", hits?.length ? hits.length + " results" : "No matching articles."));
    const list = node("ol", "results");
    for (const hit of hits || []) {
      const row = node("li");
      const link = node("a", "result-link", hit.Title || hit.Path);
      link.href = "#" + item.route + "?" + new URLSearchParams({source:item.source,path:hit.Path,label:hit.Title});
      link.onclick = event => {
        if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
        event.preventDefault();
        history.pushState({fromArchiveSearch:true}, "", link.hash);
        renderRoute();
      };
      row.append(link, node("p", "", hit.Snippet));
      list.append(row);
    }
    results.append(list);
  }).catch(error => note(results, error.message, true));
}

function savedAddress(item, base) {
  const path = item.savedPath.split("/").map(encodeURIComponent).join("/");
  return new URL(path, base).href;
}

function renderItem() {
  const item = selection;
  const controls = byId("item-controls");
  const focused = controls.contains(document.activeElement);
  const status = byId("item-status");
  const output = byId("item-output");
  byId("terminal-panel").hidden = !item.terminal;
  controls.replaceChildren();
  note(status, "");
  note(output, "");
  if (item.missing) { serviceDisclosure(controls,"item-inspector-panel"); note(status,"The installed file is missing. Restore it from the host, then reopen the drive.",true);return; }
  // A tool listed under "Open with" is not offered twice.
  const offered = new Set(openWithActions(item).map(({action}) => action.service));
  for (const action of item.actions || []) {
    if (action.kind === "map") {
      const open = node("a", "button primary", action.label);
      open.href = "#" + mapRoute(item);
      controls.append(open);
    }
    if (action.kind === "open" && !offered.has(action.service)) controls.append(button(action.label, "secondary", () => openWith(action)));
    if (action.kind === "download") {
      const original=node("a","button secondary", action.label);
      original.href="/api/download?"+new URLSearchParams({id:item.id});original.download="";controls.append(original);
    }
  }
  const serve = actionOf(item, "serve");
  if (!serve) {
    if (item.parts?.length || ["ebook","dataset"].includes(item.view))controls.append(focusControl());
    serviceDisclosure(controls,"item-inspector-panel");
    if (item.terminal) renderTerminal();
    return;
  }

  const state = states.get(item.service) || {status:serviceUnknown?"unknown":"stopped"};
  byId("item-kind").textContent=[formatOf(item),item.bytes && sizeOf(item),serviceUnknown?"Service unknown":state.status==="running"?"● Served":""].filter(Boolean).join(" · ");
  const active = ["starting", "running", "stopping"].includes(state.status);
  if (!active) {
    if (serve.chooseModel && inventory.models?.length > 1) {
      const select = node("select");
      select.setAttribute("aria-label", "Model for Open WebUI");
      select.append(new Option("Drive default model", ""));
      for (const choice of inventory.models) select.append(new Option(choice.label, choice.file));
      select.value = model;
      select.addEventListener("change", () => { model = select.value; });
      controls.append(select);
    }
    controls.append(button(state.status === "failed" ? "Retry" : serve.label, "primary", () => act(item)));
  }
  let reading = false;
  if (state.status === "running") {
    const links = state.links || [];
    for (const link of links) {
      if (link.label === "MCP endpoint") {
        controls.append(node("code", "", link.url));
        continue;
      }
      const address = item.savedPath ? savedAddress(item, link.url) : appAddress(link.url, launchPath || item.launchPath || "");
      if (!reading && item.view === "reader") reading = showReader(item.label, address, item.icon);
      const label = reading ? "New tab" : link.label;
      controls.append(externalLink(label, address));
    }
  }
  if (!reading) closeReader();

  if (active) {
    const stop = button(reading ? "Stop serving" : "Stop", "quiet-button", () => {
      const record=registry.records.find(r=>r.keys.includes(item.service));
      if(record?.inference && !confirm("Stop this service and interrupt ongoing inference?"))return;
      if(record?.keys.length>1 && !confirm("Release "+displayTitle(item)+"? Other views of this resource will be interrupted. Shared resources: "+record.resources.join(", ")))return;
      act(item,true);
    });
    stop.disabled = state.status === "stopping";
    if(reading) controls.append(focusControl());

    serviceDisclosure(controls, "item-inspector-panel", state, stop);
    if (!reading) note(status, state.status==="starting" && item.view==="reader" ? "Opening…" : serviceStatus[state.status]);
  }
  if (!active) serviceDisclosure(controls,"item-inspector-panel",state);
  if (state.status === "failed") note(status, state.text, true);
  if (state.status === "done") note(output, state.text);
  if (focused) controls.querySelector("button:not(:disabled), a, select")?.focus();
}

let drawerOpener;
function toggleSidebar(open) {
  if(open)drawerOpener=document.activeElement;
  byId("viewport").inert=open;
  byId("crumbs").inert=open;
  document.querySelector(".skip").inert=open;
  document.body.classList.toggle("sidebar-open", open);
  if (matchMedia("(max-width:768px)").matches) byId("rail-toggle").setAttribute("aria-expanded", String(open));
}

function updateRail(collapsed) {
  document.body.classList.toggle("rail", collapsed);
  const toggle = byId("rail-toggle");
  toggle.setAttribute("aria-expanded", String(!collapsed));
  toggle.title = collapsed ? "Expand catalogue margin" : "Collapse catalogue margin";
  toggle.setAttribute("aria-label", toggle.title);
}
byId("rail-toggle").addEventListener("click", event => {
  if (matchMedia("(max-width:768px)").matches) {
    const open=!document.body.classList.contains("sidebar-open");toggleSidebar(open);
    if(open && !event.detail)document.querySelector(".collection-label")?.focus();
    return;
  }
  indexCollapsed = !document.body.classList.contains("rail");
  updateRail(indexCollapsed); storeIndex();
});
function syncCatalogueURL() {
  const params = new URLSearchParams();
  if (byId("overview-filter").value) params.set("q", byId("overview-filter").value);
  if (byId("overview-type").value) params.set("type", byId("overview-type").value);
  if (byId("overview-order").value === "name") params.set("order", "name");
  for (const field of ["subject","format"]) if (byId("overview-"+field).value) params.set(field,byId("overview-"+field).value);
  history.replaceState(null, "", "#overview" + (params.size ? "?" + params : ""));
  renderHome();
  markSelection();
}

function renderRoute() {
  savePDFPosition(); // leaving a document keeps its page
  if (!inventory) return;
  const previousRoute = route;
  const returningFromResult = articleOpen;
  articleOpen=false;articleService="";
  const navigation = history.state;
  byId("catalogue-crumb").href = navigation?.catalogue?.startsWith("#overview") ? navigation.catalogue : "#overview";
  const [hashRoute, options] = location.hash.slice(1).split("?");
  route = legacyRoutes.get(hashRoute) || hashRoute || "cover";
  const params = new URLSearchParams(options);
  if (route === "overview") {
    for (const field of ["subject","format"]) byId("overview-"+field).value = params.get(field) || "";
    byId("overview-filter").value = params.get("q") || "";
    const type = params.get("type") || "";
    const legacy = type && !type.startsWith("collection:") && collectionOf(type);
    byId("overview-type").value = legacy ? collectionFilter(legacy) : type;
    byId("overview-order").value = params.get("order") === "name" ? "name" : "grouped";
    renderHome();
  }
  selection = route === "terminal" ? shellItem : entries.get(route);
  articleOpen = Boolean((inventory.hasSearch || selection?.icon === "browse") && params.has("source") && params.has("path") && (route==="read" || (selection?.source===params.get("source") || (selection?.source?.endsWith(".zim") && params.get("source").startsWith(selection.source+"/")))));
  const inSearch = route === "search" || (inventory.hasSearch && articleOpen);
  const inMaps = route === "maps" && inventory.hasMaps;
  if (!selection && !inSearch && !inMaps && route !== "overview" && route !== "services") route = "cover";
  // Focus view belongs to a resource; the catalogue and search keep the shell.
  if (!selection && !articleOpen && document.body.classList.contains("reader-focus")) { document.body.classList.remove("reader-focus"); syncFocusLabels(); }
  // The map panel takes the margin, so Maps opens with it showing.
  updateRail(route === "cover" || (!inMaps && (indexCollapsed ?? false)) || (inMaps && previousRoute === "maps" && document.body.classList.contains("rail")));
  byId("cover").hidden = route !== "cover";
  byId("crumbs").hidden = route === "cover";
  const parent = selection && collections.find(group => group.types.includes(overviewType(selection)));
  const crumb = byId("crumb-leaf");
  crumb.hidden = !parent && !inSearch && !inMaps;
  crumb.textContent = parent?.name || (inSearch ? "Search" : inMaps ? "Maps" : "");
  crumb.href = parent ? collectionURL(parent) : inMaps ? "#maps" : "#search";
  byId("source-view").classList.remove("error");
  byId("source-view").hidden = true;

  ++searchRead;
  const opening = pendingOpen && pendingOpen.service === selection?.service ? pendingOpen : undefined;
  pendingOpen = undefined;
  model = opening?.model || "";
  launchPath = opening?.launchPath || "";
  if (queuedLaunch !== selection) queuedLaunch = undefined;
  closeReader();
  const details = byId("details");
  details.hidden = !selection || articleOpen;
  details.classList.toggle("terminal-page", Boolean(selection?.terminal));
  // Readers open into a compact running header straight away, so the page
  // does not jump when the service becomes ready.
  details.classList.toggle("reader-item", Boolean(selection && (selection.view === "ebook" || selection.format === "MD" || (selection.service && selection.view === "reader"))));
  byId("overview").hidden = route !== "overview";
  byId("services-panel").hidden = route !== "services";
  if (route === "services") { renderServices(); schedulePoll(0); }
  byId("search-panel").hidden = route !== "search";
  markSelection();
  toggleSidebar(false);
  if (inMaps) {
    import("/maps.js").then(view => { if (route === "maps") view.open(params); }).catch(error => note(byId("maps-status"), error.message, true));
    return;
  }
  if (previousRoute === "maps") import("/maps.js").then(view => view.close());

  if (articleOpen) {
    openArticle(params,searchRead);
    return;
  }
  if (route === "search") {
    const focusResult = () => {
      if (returningFromResult && route === "search") {
        byId("search-results").querySelectorAll("a")[navigation?.position]?.focus({preventScroll:true});
        window.scrollTo(0,navigation.scroll || 0);
      }
    };
    const searchQuery = params.get("q") ?? navigation?.query;
    if (typeof searchQuery === "string") {
      byId("query").value = searchQuery;
      if (searchQuery !== shownQuery) {
        runSearch().then(focusResult);
      } else {
        focusResult();
      }
    }
    return;
  }

  if (selection) {
    revealResource(selection);
    loadPDFPosition(selection);
    byId("item-title").textContent = displayTitle(selection);
    byId("item-kind").textContent = [formatOf(selection),selection.bytes && sizeOf(selection)].filter(Boolean).join(" · ");
    byId("item-description").textContent = itemSubtitle(selection);
    renderRelations(selection);
    const preview = byId("item-preview");
    preview.hidden = !previewURL(selection);
    if (!preview.hidden) preview.replaceChildren(itemPreview(selection, "detail-preview"));
    renderItem();
    const item = selection;
    if (previousRoute !== route && !item.missing && item.service && (item.view === "reader" || opening)) {
      const status=states.get(item.service)?.status;
      if(status==="stopping")queuedLaunch=item;
      else if(status!=="running" && status!=="starting")act(item);
    }
    const panel=byId("source-view");
    if (item.parts?.length) renderSource(item);
    else {
      const adapter = ["ebook","dataset","preferences"].includes(item.view) ? item.view : "";
      if (adapter) {
        panel.hidden=false;panel.replaceChildren();
        import("/views.js").then(views => {
          if (selection!==item) return;
          return adapter==="preferences" ? views.preferences(item,panel,terminalKey) : views[adapter](item,panel);
        }).catch(error=>{if(selection===item)note(panel,error.message,true);});
      }
    }
  }
}

async function refreshPages(event) {
  const refresh = byId("refresh");
  const status = byId("workspace-status");
  refresh.disabled = true;
  try {
    const pages = await request("/api/workspace");
    for (const [route, entry] of entries) if (entry.savedPath) entries.delete(route);
    for (const page of pages) {
      const entry = {
        route: "saved/" + encodeURIComponent(page.path), label: page.name.charAt(0).toUpperCase() + page.name.slice(1), note: page.path,
        group: "Saved apps", icon: "workspace", kind: "launch", service: inventory.workspace,
        format: "APP", view: "reader", actions: [{kind: "serve", label: "Open", service: inventory.workspace}],
        savedPath: page.path
      };
      entries.set(entry.route, entry);
    }
    note(status, pages.length || !event ? "" : "No saved HTML apps yet. Save an .html file under workspace/ on the drive.");
    syncOverviewTypes();
    if (route === "overview") renderRoute();
    if (location.hash.startsWith("#saved/") && (!selection || !entries.has(route))) renderRoute();
    else markSelection();
  } catch (error) {
    note(status, error.message, true);
  } finally {
    refresh.disabled = false;
  }
}

byId("dismiss-sidebar").addEventListener("click", () => {
  toggleSidebar(false);
  (drawerOpener || byId("rail-toggle")).focus();
});
byId("work-nav").addEventListener("click", event => {
  const link = event.target.closest("a");
  if (link && !event.ctrlKey && !event.metaKey && !event.shiftKey && !event.altKey) {
    const fromMenu = document.body.classList.contains("sidebar-open");
    toggleSidebar(false);
    if (fromMenu) byId("main").focus({preventScroll: true});
    window.scrollTo(0, 0);
  }
});
byId("nav").addEventListener("click", event => {
  if (event.target.closest("a")) toggleSidebar(false);
});
byId("catalogue-crumb").onclick=event=>{
  const origin=history.state;
  if(!origin?.catalogue?.startsWith("#overview") || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey)return;
  event.preventDefault();
  history.pushState(origin.returnState,"",origin.catalogue);renderRoute();
  const link=[...byId("home-links").querySelectorAll("a")].find(a=>a.hash.slice(1)===origin.returnState?.selected);
  (link || byId("home-title")).focus({preventScroll:true});window.scrollTo(0,origin.returnState?.scroll||0);
};
function openGlobalSearch() {
  if (route !== "search") {
    history.pushState(null, "", "#search");
    renderRoute();
  }
  byId("query").focus();
}
matchMedia("(max-width:768px)").addEventListener("change",()=>toggleSidebar(false));
byId("search-shortcut").textContent = /Mac|iPhone|iPad/.test(navigator.platform) ? "⌘ K" : "Ctrl K";
byId("cover-search").addEventListener("submit", event => {
  event.preventDefault();
  const q = byId("cover-query").value.trim();
  location.hash = q ? "search?" + new URLSearchParams({q}) : "search";
});
document.addEventListener("keydown", event => {
  if ((event.metaKey || event.ctrlKey) && !event.altKey && event.key.toLowerCase() === "k") {
    event.preventDefault();
    openGlobalSearch();
  }
  if(event.key==="Tab" && document.body.classList.contains("sidebar-open")) {
    const controls=[...document.querySelectorAll(".spine a,.spine button, #sidebar a, #sidebar button:not(:disabled)")].filter(el=>el.getClientRects().length && !el.hidden);
    const index=controls.indexOf(document.activeElement);
    event.preventDefault();
    controls[(index+(event.shiftKey?-1:1)+controls.length)%controls.length].focus();
  }
  if (event.key === "Escape" && document.body.classList.contains("sidebar-open")) {
    toggleSidebar(false);
    (drawerOpener || byId("rail-toggle")).focus();
  }
});
document.querySelector(".skip").addEventListener("click", event => {
  event.preventDefault();
  byId("main").focus();
});
for (const field of ["subject","format"]) byId("overview-"+field).addEventListener("change",syncCatalogueURL);
byId("clear-filters").onclick=()=>{for (const id of ["filter","type","subject","format"])byId("overview-"+id).value="";syncCatalogueURL();byId("overview-filter").focus();};
byId("overview-filter").addEventListener("input", syncCatalogueURL);
byId("overview-type").addEventListener("change", syncCatalogueURL);
byId("overview-order").addEventListener("change", syncCatalogueURL);
byId("refresh").addEventListener("click", refreshPages);
byId("close-atlas").addEventListener("click", closeAtlas);
byId("back-to-search").addEventListener("click",leaveArticle);
byId("search-form").addEventListener("submit", event => {
  event.preventDefault();
  runSearch();
});
window.addEventListener("hashchange", () => {
  renderRoute();
  if (articleOpen) return;
  if (route === "overview") {
    const previous = history.state?.selected;
    const link = previous && [...byId("home-links").querySelectorAll("a")].find(a => a.hash.slice(1) === previous);
    (link || byId("home-title")).focus({preventScroll:true});
    if (link) window.scrollTo(0,history.state.scroll || 0);
  }
  else if (route === "services") byId("services-title").focus({preventScroll:true});
  else if (selection) byId("item-title").focus({preventScroll:true});
  else if (route === "search" && history.state?.position == null) byId("query").focus({preventScroll:true});
});

request("/api/inventory")
  .then(data => {
    initServiceDrawer();
    buildNavigation(data);
    renderRoute();
    refreshPages();
    poll();
    renderServices();
    document.addEventListener("visibilitychange", () => schedulePoll(0));
  })
  .catch(error => note(byId("cover-total"), error.message, true));
