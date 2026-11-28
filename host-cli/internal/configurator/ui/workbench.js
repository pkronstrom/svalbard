// The workbench: the catalogue grouped by collection, ticked in place, with
// a rail that shows what the draft changes and how full the drive gets. An
// item's details open in place of the rail; the drive's settings open in a dialog.
import { app, $, el, icon, gb, api, banner, fail, changeDraft, saveDraft, startJob, render, loadVault } from "/app.js";

const plates = { zim: "books", pdf: "books", epub: "books", books: "books", gguf: "brain", model: "brain", pmtiles: "compass", gpkg: "compass", map: "compass", dataset: "crystals", sqlite: "crystals", app: "telescope" };
const plateFor = (type) => "/atlas/engraving-" + (plates[type] || "cog") + ".webp";

function selection() {
  const d = app.draft;
  return { items: new Set(d.items), explicit: new Set(d.explicit), auto: new Set(d.auto || []) };
}

function matches(item) {
  const v = app.view;
  if (v.type && item.Type !== v.type) return false;
  if (v.tag && !(item.Tags || []).includes(v.tag)) return false;
  if (!v.filter) return true;
  const text = (item.ID + " " + item.Description + " " + (item.Summary || "") + " " + (item.Tags || []).join(" ")).toLowerCase();
  return v.filter.toLowerCase().split(/\s+/).every((word) => text.includes(word));
}

function checkbox(state, label, onchange) {
  const box = el("button", { type: "button", class: "box" + (state === "auto" ? " auto" : ""), role: "checkbox",
    "aria-checked": state === "auto" ? "true" : String(state), "aria-label": label,
    title: state === "auto" ? "Added automatically because a selected item needs it" : null, onclick: onchange });
  box.append(icon("check"));
  return box;
}

function itemState(id, sel) {
  if (sel.explicit.has(id)) return true;
  if (sel.auto.has(id)) return "auto";
  return false;
}

function toggle(id, sel) {
  const state = itemState(id, sel);
  if (state === "auto") return banner(id + " stays because a selected item needs it. Remove that item to drop it.");
  changeDraft([id], state !== true);
}

function openDetail(id) {
  app.view.detail = id;
  render();
}

function itemRow(item, sel) {
  const state = itemState(item.ID, sel);
  return el("div", { class: "item" + (state === "auto" ? " auto" : "") + (app.view.detail === item.ID ? " open" : "") },
    checkbox(state, "Select " + item.ID, () => toggle(item.ID, sel)),
    el("button", { type: "button", class: "name", onclick: () => openDetail(item.ID) },
      el("b", {}, item.ID), el("span", {}, state === "auto" ? "Added automatically · " + item.Description : item.Description)),
    el("span", { class: "kind" }, item.Type),
    el("span", { class: "num" }, gb(item.SizeGB)));
}

function itemCard(item, sel) {
  const state = itemState(item.ID, sel);
  const plate = el("div", { class: "plate", style: "background-image:url(" + plateFor(item.Type) + ")" });
  if (item.PreviewURL) {
    const img = el("img", { src: "/api/items/" + encodeURIComponent(item.ID) + "/preview", alt: item.PreviewAlt || "", loading: "lazy" });
    img.addEventListener("error", () => img.remove());
    previewWithKey(img);
    plate.append(img);
  }
  return el("div", { class: "card" + (state ? " on" : "") },
    plate,
    el("div", { class: "meta" },
      el("button", { type: "button", class: "name", onclick: () => openDetail(item.ID) }, item.ID),
      checkbox(state, "Select " + item.ID, () => toggle(item.ID, sel)),
      el("span", { class: "num" }, item.Type + " · " + gb(item.SizeGB))));
}

// Image requests cannot carry the key header, so previews load through fetch.
function previewWithKey(img) {
  const src = img.getAttribute("src");
  img.removeAttribute("src");
  fetch(src, { headers: { "X-Svalbard-Key": sessionStorage.getItem("svalbard-configurator-key") } })
    .then((r) => (r.ok ? r.blob() : Promise.reject()))
    .then((blob) => { img.src = URL.createObjectURL(blob); })
    .catch(() => img.remove());
}

function packState(ids, sel) {
  const on = ids.filter((id) => sel.items.has(id)).length;
  return on === 0 ? false : on === ids.length ? true : "mixed";
}

function renderList(sel) {
  const cat = app.catalog;
  const groups = [];
  for (const group of cat.Groups || []) {
    const packs = [];
    for (const pack of group.Packs || []) {
      const items = (pack.Items || []).map((id) => cat.Items[id]).filter((it) => it && matches(it));
      if (items.length) packs.push({ pack, items });
    }
    if (packs.length) groups.push({ group, packs });
  }
  const filtering = Boolean(app.view.filter || app.view.type || app.view.tag);
  if (!groups.length) return [el("p", { class: "none" }, "Nothing matches. Clear the filter to see the whole catalogue.")];
  return groups.map(({ group, packs }) => {
    const all = group.Packs.flatMap((p) => p.Items || []);
    const chosen = all.filter((id) => sel.items.has(id));
    const size = chosen.reduce((sum, id) => sum + ((cat.Items[id] || {}).SizeGB || 0), 0);
    // A filter shows every match, so it opens every group that has one.
    const open = filtering || app.view.open.has(group.Name);
    const toggle = () => { open ? app.view.open.delete(group.Name) : app.view.open.add(group.Name); refreshList(); };
    return el("section", { class: "group" + (open ? " open" : ""), id: "g-" + group.Name },
      el("h3", {}, el("button", { type: "button", "aria-expanded": String(open), disabled: filtering, onclick: toggle },
        icon("chevron"), group.Name, el("span", { class: "num" }, chosen.length + " of " + new Set(all).size + " · " + gb(size)))),
      open && packs.map(({ pack, items }) => el("div", { class: "pack" },
        pack.Name !== "individual-items" ? el("div", { class: "pack-head" },
          checkbox(packState(pack.Items, sel), "Select the whole " + pack.Name + " pack",
            () => changeDraft(pack.Items, packState(pack.Items, sel) !== true)),
          el("span", { class: "pack-name" }, pack.Name), el("span", { class: "desc" }, pack.Description),
          el("span", { class: "num" }, (pack.Items || []).filter((id) => sel.items.has(id)).length + "/" + (pack.Items || []).length)) : null,
        app.view.mode === "cards"
          ? el("div", { class: "cards" }, items.map((it) => itemCard(it, sel)))
          : items.map((it) => itemRow(it, sel)),
      )));
  });
}

function renderIndex(sel) {
  const cat = app.catalog;
  return el("aside", { class: "index", "aria-label": "Collections" },
    el("h2", {}, "Collections"),
    el("ol", {}, (cat.Groups || []).map((group) => {
      const all = [...new Set(group.Packs.flatMap((p) => p.Items || []))];
      return el("li", {}, el("a", { href: "#workbench", class: app.view.group === group.Name ? "current" : null,
        onclick: (e) => { e.preventDefault(); app.view.group = group.Name; app.view.open.add(group.Name); refreshList(); document.getElementById("g-" + group.Name)?.scrollIntoView({ behavior: "smooth" }); } },
        group.Name, el("span", { class: "num" }, all.filter((id) => sel.items.has(id)).length + "/" + all.length)));
    })));
}

function renderTools() {
  const cat = app.catalog;
  const types = [...new Set(Object.values(cat.Items).map((it) => it.Type).filter(Boolean))].sort();
  const tags = [...new Set(Object.values(cat.Items).flatMap((it) => it.Tags || []).filter(Boolean))].sort();
  const filter = el("input", { class: "input", type: "search", value: app.view.filter, placeholder: "Filter by name, tag or description", "aria-label": "Filter the catalogue" });
  filter.addEventListener("input", () => { app.view.filter = filter.value; refreshList(); });
  const select = (name, options, label) => el("select", { class: "input", "aria-label": label,
    onchange: (e) => { app.view[name] = e.target.value; refreshList(); } },
    el("option", { value: "" }, label), options.map((o) => el("option", { value: o, selected: app.view[name] === o }, o)));
  const mode = (m, label) => el("button", { type: "button", "aria-pressed": String(app.view.mode === m),
    onclick: () => { app.view.mode = m; render(); } }, label);
  return el("div", { class: "tools" }, filter, select("type", types, "All types"), select("tag", tags, "Any tag"),
    el("div", { class: "seg", role: "group", "aria-label": "Show as" }, mode("tree", "List"), mode("cards", "Cards")));
}

function refreshList() {
  const host = $("#items");
  if (host) host.replaceChildren(...renderList(selection()));
}

function sizeOf(ids) {
  return ids.reduce((sum, id) => sum + ((app.catalog.Items[id] || {}).SizeGB || 0), 0);
}

function renderRail(sel) {
  const d = app.draft;
  const plan = d.plan.Detail || {};
  const used = d.new ? 0 : (app.vault?.summary?.UsedGB || 0);
  const capacity = used + (d.plan.FreeGB || 0);
  const after = used + (plan.download_gb || 0) - (plan.remove_gb || 0);
  const over = capacity > 0 && after > capacity;
  const pct = capacity > 0 ? Math.min(100, (after / capacity) * 100) : 0;
  const ticks = [0, .25, .5, .75, 1].map((f) => el("span", {}, f === 1 ? gb(capacity) : Math.round(capacity * f)));
  const updates = app.vault?.updates || [];
  const autoNames = (d.auto || []).slice(0, 4);
  return [
    el("h2", {}, d.new ? "New drive" : "Selection"),
    el("p", { class: "capacity" + (over ? " over" : "") }, gb(after) + " of " + gb(capacity) + (over ? " · does not fit" : "")),
    el("div", { class: "scale" + (over ? " over" : ""), role: "img", "aria-label": Math.round(pct) + "% of the drive used after applying" },
      el("div", { class: "bar" }), el("div", { class: "used", style: "width:" + pct + "%" }), el("div", { class: "ticks" }, ticks)),
    el("dl", {},
      el("dt", {}, "To download"), el("dd", {}, "+" + (plan.download || []).length + " · " + gb(plan.download_gb || 0)),
      el("dt", {}, "To remove"), el("dd", {}, "−" + (plan.remove || []).length + " · " + gb(plan.remove_gb || 0)),
      d.new ? null : [el("dt", {}, "Updates"), el("dd", {}, updates.length + " · " + gb(updates.reduce((s, u) => s + (u.size_gb || 0), 0)))],
    ),
    autoNames.length ? el("p", { class: "note" }, autoNames.join(", ") + ((d.auto || []).length > 4 ? " and others" : "") +
      " come along because selected items need them.") : null,
    (d.missing || []).length ? el("p", { class: "note" }, "Not in this catalogue: " + d.missing.join(", ") + ".") : null,
    updates.length ? el("div", { class: "updates" },
      el("span", { class: "rail-label" }, "Updates available"),
      updates.slice(0, 5).map((u) => el("span", {}, u.id, " ", el("span", { class: "num" }, gb(u.size_gb || 0)))),
      el("button", { class: "ghost", onclick: () => startJob("update", { ids: updates.map((u) => u.id) }) }, "Update all")) : null,
    d.new ? null : renderDrive(d),
    el("div", { class: "rail-actions" },
      d.new ? null : el("button", { class: "ghost", disabled: !d.unsaved, onclick: saveDraft }, d.unsaved ? "Save selection" : "Saved"),
      el("button", { class: "btn", disabled: over || sel.items.size === 0, onclick: () => { location.hash = "#review"; } },
        d.new ? "Review & create" : "Review & apply")),
  ];
}

function renderDetail(id, sel) {
  const item = app.catalog.Items[id];
  if (!item) { app.view.detail = ""; return renderRail(sel); }
  const state = itemState(id, sel);
  const plate = el("div", { class: "plate", style: "background-image:url(" + plateFor(item.Type) + ")" });
  if (item.PreviewURL) {
    const img = el("img", { src: "/api/items/" + encodeURIComponent(id) + "/preview", alt: item.PreviewAlt || "" });
    previewWithKey(img);
    plate.append(img);
  }
  return [el("div", { class: "detail" },
    el("button", { type: "button", class: "back", onclick: () => { app.view.detail = ""; render(); } }, icon("back"), "Selection"),
    plate,
    el("h2", {}, id),
    item.Summary ? el("p", {}, item.Summary) : null,
    el("p", { class: item.Summary ? "muted" : null }, item.Description),
    el("dl", {},
      el("dt", {}, "Size"), el("dd", {}, gb(item.SizeGB) + (item.PerPlatform ? " for these platforms" : "")),
      el("dt", {}, "Kind"), el("dd", {}, item.Type),
      item.License ? [el("dt", {}, "License"), el("dd", {}, item.License)] : null,
      (item.Requires || []).length ? [el("dt", {}, "Needs"), el("dd", {}, item.Requires.join(", "))] : null,
      (item.InPresets || []).length ? [el("dt", {}, "In presets"), el("dd", {}, item.InPresets.length + "")] : null),
    (item.Tags || []).length ? el("div", { class: "tags" }, item.Tags.map((t) => el("span", { class: "tag" }, t))) : null,
    (item.Relations || []).length ? el("ul", { class: "relations" }, item.Relations.map((line) => el("li", {}, line))) : null,
    state === "auto" ? el("p", { class: "note" }, "Added automatically because a selected item needs it.")
      : el("button", { class: state ? "ghost" : "btn", onclick: () => changeDraft([id], !state) }, state ? "Remove from drive" : "Add to drive"))];
}

const platformNames = { "macos-arm64": "Mac, Apple silicon", "macos-x86_64": "Mac, Intel", "linux-x86_64": "Linux, x86-64", "linux-arm64": "Linux, ARM" };
const strategyNames = { keyword: "Keyword", semantic: "Keyword and meaning", full: "Full", none: "None" };

// renderDrive is the rail's block of settings for the whole drive, each
// beside its current value.
function renderDrive(d) {
  const index = app.vault?.index || {};
  const strategy = app.vault?.summary?.IndexStrategy || "keyword";
  const change = (panel, label) => el("button", { type: "button", class: "link", "aria-label": label, onclick: () => openPanel(panel) }, "Change");
  return el("div", { class: "drive" },
    el("span", { class: "rail-label" }, "This drive"),
    el("div", { class: "drive-row" }, el("span", {}, "Runs on"),
      el("span", { class: "value" }, (d.platforms || []).map((p) => platformNames[p] || p).join("; ") || "—"),
      change("platforms", "Change the computers this drive runs on")),
    el("div", { class: "drive-row" }, el("span", {}, "Search"),
      el("span", { class: "value" }, (strategyNames[strategy] || strategy) + (index.Keyword ? " · " + index.Articles + " articles" : " · not built")),
      change("index", "Change the search index")),
    el("div", { class: "drive-actions" },
      el("button", { type: "button", class: "ghost", onclick: () => openPanel("import") }, icon("plus"), "Add a file"),
      app.vault?.summary ? el("button", { type: "button", class: "ghost", onclick: openAtlas }, "Open atlas") : null));
}

async function openAtlas() {
  try {
    await api("POST", "/api/vault/atlas", { root: app.draft.root });
    banner("The drive's atlas is opening in a new browser tab.");
  } catch (error) { fail(error); }
}

// openPanel shows one of the drive's settings in a dialog over the page.
function openPanel(name) {
  const dialog = el("dialog", { class: "panel", "aria-label": { import: "Add a file", platforms: "Computers this drive runs on", index: "Search index" }[name] });
  dialog.addEventListener("close", () => dialog.remove());
  dialog.addEventListener("click", (e) => { if (e.target === dialog) dialog.close(); });
  dialog.append(...renderPanel(name, () => dialog.close()));
  document.body.append(dialog);
  dialog.showModal();
}

function renderPanel(name, done) {
  const d = app.draft;
  const close = el("button", { type: "button", class: "close", "aria-label": "Close", onclick: done }, icon("close"));
  if (name === "import") {
    const path = el("input", { class: "input", placeholder: "/Users/you/Documents/manual.pdf" });
    return [el("div", { class: "detail" }, close, el("h2", {}, "Add a file"),
      el("p", { class: "muted" }, "Copy a PDF, EPUB, ZIM or other file from this computer onto the drive. It is indexed with everything else."),
      el("label", { class: "field" }, "Full path of the file", path),
      el("button", { class: "btn", onclick: () => path.value.startsWith("/") ? (done(), startJob("import", { source: path.value })) : banner("Enter the full path, starting with /.", "error") }, "Copy onto the drive"))];
  }
  if (name === "platforms") {
    const chosen = new Set(d.platforms || []);
    // The programs a platform change downloads again, as the server picks them.
    const programs = d.items.map((id) => app.catalog.Items[id]).filter((it) => it && it.PerPlatform);
    const affected = el("p", { class: "note" });
    const apply = el("button", { class: "btn" }, "Apply");
    const refresh = () => {
      const same = chosen.size === (d.platforms || []).length && (d.platforms || []).every((p) => chosen.has(p));
      apply.disabled = same || !chosen.size;
      affected.textContent = same ? "Tick or untick a computer to change what the drive carries."
        : programs.length ? "This downloads again: " + programs.map((it) => it.ID).join(", ") + " (about " + gb(programs.reduce((sum, it) => sum + it.SizeGB, 0) * chosen.size / Math.max(1, (d.platforms || []).length)) + "), then refreshes the search index."
        : "No installed program depends on the computer it runs on; only the setting changes.";
    };
    apply.addEventListener("click", () => { done(); startJob("platforms", { platforms: [...chosen] }); });
    refresh();
    return [el("div", { class: "detail" }, close, el("h2", {}, "Computers this drive runs on"),
      el("p", { class: "muted" }, "Changing this downloads the programs for the computers you add, and removes those for the ones you drop."),
      el("div", { class: "platforms" }, Object.entries(platformNames).map(([id, label]) => el("label", {},
        el("input", { type: "checkbox", checked: chosen.has(id), onchange: (e) => { e.target.checked ? chosen.add(id) : chosen.delete(id); refresh(); } }), label))),
      affected, apply)];
  }
  const index = app.vault?.index || {};
  const strategy = app.vault?.summary?.IndexStrategy || "keyword";
  const select = el("select", { class: "input" }, [
    ["keyword", "Keyword search (recommended)"], ["semantic", "Keyword and meaning search"], ["full", "Full, including all embeddings"], ["none", "No search index"],
  ].map(([value, label]) => el("option", { value, selected: value === strategy }, label)));
  return [el("div", { class: "detail" }, close, el("h2", {}, "Search index"),
    el("p", { class: "muted" }, index.Keyword
      ? index.Sources + " sources, " + index.Articles + " articles indexed" + (index.LastBuilt ? ", last built " + index.LastBuilt.slice(0, 10) : "") + "."
      : "No search index yet. One is built after the next apply."),
    index.Semantic ? null : el("p", { class: "note" }, "Meaning search needs an embedding model on the drive."),
    el("label", { class: "field" }, "After each apply, build", select),
    el("div", { class: "row-actions" },
      el("button", { class: "ghost", onclick: async () => {
        try { await api("POST", "/api/vault/index-strategy", { root: d.root, strategy: select.value }); await loadVault(); done(); banner("Search index setting saved."); render(); }
        catch (error) { fail(error); }
      } }, "Save"),
      el("button", { class: "btn", onclick: () => { done(); startJob("index"); } }, "Rebuild now")))];
}

export function renderWorkbench(main) {
  const sel = selection();
  const detail = app.view.detail;
  const rail = detail ? renderDetail(detail, sel) : renderRail(sel);
  main.replaceChildren(el("div", { class: "bench" },
    renderIndex(sel),
    el("section", { class: "list", "aria-label": "Catalogue" }, renderTools(), el("div", { id: "items" }, renderList(sel))),
    el("aside", { class: "rail", "aria-label": detail ? "Details" : "Selection" }, rail)));
}

document.addEventListener("keydown", (event) => {
  if (event.key === "Escape" && app.view.detail && location.hash === "#workbench" && !document.querySelector("dialog[open]")) {
    app.view.detail = "";
    render();
  }
});
