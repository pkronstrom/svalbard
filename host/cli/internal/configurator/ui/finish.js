// Review, operations and completion: the exact plan before anything is
// written, the work while it runs, and what the vault holds afterwards.
import { app, el, icon, gb, bytes, api, banner, fail, shell, plural, action, startJob, go, presetOf, render, refreshVault, collectionOf, kindIcon, notice } from "/app.js";
import { openAtlas, downloadOnly, hasAtlas } from "/overview.js";
import { loadIndexPlan, indexSection } from "/search.js";

function byCollection(items) {
  const groups = new Map();
  for (const it of items) {
    const name = collectionOf(it.id);
    if (!groups.has(name)) groups.set(name, []);
    groups.get(name).push(it);
  }
  return [...groups.entries()].sort(([a], [b]) => a.localeCompare(b));
}

// isMeaningModel says an item is the embedding model meaning search needs.
function isMeaningModel(id) {
  const index = app.draft.index || {};
  return index.meaning && id === (index.model || "embeddinggemma-2");
}

function planSection(kind, title, items, note) {
  if (!items.length) return null;
  const total = items.reduce((s, it) => s + (it.size_gb || 0), 0);
  return el("section", { class: "plan-section " + kind },
    el("h2", {}, el("span", { class: "plan-kind" }, title), el("span", { class: "num" }, plural(items.length, "item") + " · " + gb(total))),
    note ? el("p", { class: "note" }, note) : null,
    byCollection(items).map(([name, list]) => el("details", { class: "plan-group", open: items.length <= 12 },
      el("summary", {}, el("span", {}, name), el("span", { class: "num" }, plural(list.length, "item") + " · " + gb(list.reduce((s, it) => s + (it.size_gb || 0), 0)))),
      el("ul", {}, list.map((it) => {
        const st = app.draft.states[it.id] || {};
        const label = (app.catalog.Items[it.id] || {}).Label || it.id;
        return el("li", {}, el("span", { class: "plan-item" }, kindIcon(it.id, it.type || (app.catalog.Items[it.id] || {}).Type), label,
          st.state === "auto" && st.needed_by ? el("span", { class: "why" }, " · for " + st.needed_by.join(", ")) : null,
          isMeaningModel(it.id) ? el("span", { class: "why" }, " · for meaning search") : null),
          el("span", { class: "num" }, gb(it.size_gb || 0)));
      })))));
}

// createVault writes the new vault and opens it; nothing is downloaded.
async function createVault() {
  try {
    app.draft = await api("POST", "/api/drafts/" + app.draft.id + "/create", { rev: app.draft.rev });
    app.vault = null;
    notice("The vault is created at " + app.draft.root + ". Nothing is downloaded yet; download it now or later.");
    go("/d/" + app.draft.id + "/overview");
  } catch (error) { fail(error); }
}

// saveSelection writes the staged selection to the vault without
// downloading or removing anything.
async function saveSelection() {
  try {
    app.draft = await api("POST", "/api/drafts/" + app.draft.id + "/save", { rev: app.draft.rev });
    notice("The selection is saved. Nothing is downloaded or removed until you synchronize the vault.");
    go("/d/" + app.draft.id + "/overview");
  } catch (error) { fail(error); }
}

export async function renderReview() {
  // Review shows the draft as the server has it now, not as this tab last
  // saw it: another tab may have changed it.
  app.draft = await api("GET", "/api/drafts/" + app.draft.id);
  const d = app.draft;
  // The plan for indexing is a help, not a gate: Review works without it.
  const indexPlan = await loadIndexPlan(d).catch(() => null);
  const detail = (d.plan && d.plan.Detail) || {};
  const download = detail.download || [];
  const remove = detail.remove || [];
  const replace = d.updates.map((id) => d.available.find((u) => u.id === id) || { id, size_gb: 0 });
  const freeNow = d.new ? (d.target.free_bytes || 0) / 2 ** 30 : (d.plan.FreeGB || 0);
  const after = freeNow - (detail.download_gb || 0) - replace.reduce((s, u) => s + (u.size_gb || 0), 0) + (detail.remove_gb || 0);
  const retained = d.items.filter((id) => id.startsWith("local:"));
  const blocks = [];
  // A missing target is the next step, not a fault: it is shown apart.
  const nextStep = d.new && !d.root ? ["Choose where the vault goes before creating it; the plan below is ready.", "#/new/" + d.id + "/target", "Choose a target"] : null;
  if (nextStep) blocks.push(nextStep);
  if (d.root && after < 0) blocks.push(["The changes need " + gb(-after) + " more than the target has free.", "#/d/" + d.id + "/recipes", "Change recipes"]);
  // A missing recipe already on the drive is kept as it is; only one that
  // would have to be downloaded blocks the write.
  const onDrive = new Set(["installed", "update", "update-available"]);
  const missing = (d.missing || []).filter((id) => !(d.states[id] && onDrive.has(d.states[id].state)));
  if (missing.length) blocks.push(["Not in this catalogue, so they cannot be downloaded: " + missing.join(", ") + ".", "#/d/" + d.id + "/recipes", "Change recipes"]);
  if (!d.new && !d.changes) blocks.push(["Nothing is staged, so there is nothing to write.", "#/d/" + d.id + "/recipes", "Change recipes"]);
  const confirm = el("input", { type: "checkbox" });
  const go_ = el("button", { class: "btn", type: "button", disabled: blocks.length > 0 || (remove.length > 0),
    onclick: () => d.new ? createVault() : startJob("sync") },
    d.new ? "Create vault" : "Synchronize vault", icon("arrow"));
  confirm.addEventListener("change", () => { go_.disabled = blocks.length > 0 || !confirm.checked; });
  // Saving writes only the list of recipes, so space and downloads do not
  // stop it; staged updates wait for a synchronize.
  const save = d.new ? null : el("button", { class: "ghost", type: "button", disabled: !d.unsaved, onclick: saveSelection }, "Save selection");
  const preset = presetOf(d.preset);
  return shell({
    page: "review", folio: [d.new ? "Assembly / 04" : "Vault / Review", d.new ? "New vault" : ""],
    title: d.new ? "Review the new vault" : "Review changes", subtitle: "Confirm the exact plan before anything is written.",
    body: [
      el("dl", { class: "facts review-facts" },
        el("dt", { class: "label" }, "Target"), el("dd", {}, d.root || "Not chosen yet",
          d.new && d.target.path ? el("span", { class: "meta" }, " · " + d.target.volume + " · " + d.target.fs_type + " · checked again before writing") : null),
        preset ? [el("dt", { class: "label" }, "Edition"), el("dd", {}, preset.Label || preset.Name)] : null,
        el("dt", { class: "label" }, "Writes"), el("dd", {}, d.new ? "Creates the vault: its folders, settings and list of recipes. Downloading them is the next step, when you choose." : "Saves the selection, downloads and removes what it lists, then rebuilds the search index")),
      el("dl", { class: "figures-row review-figures" },
        el("div", {}, el("dt", { class: "label" }, "Download"), el("dd", {}, gb((detail.download_gb || 0) + replace.reduce((s, u) => s + (u.size_gb || 0), 0)))),
        el("div", {}, el("dt", { class: "label" }, "Remove"), el("dd", {}, gb(detail.remove_gb || 0))),
        d.root ? el("div", {}, el("dt", { class: "label" }, "Free afterwards"), el("dd", { class: after < 0 ? "over" : "" }, gb(Math.max(0, after))))
          : el("div", {}, el("dt", { class: "label" }, "Space needed"), el("dd", {}, gb((detail.download_gb || 0) + (detail.build_work_gb || 0)))),
        detail.build_work_gb ? el("div", {}, el("dt", { class: "label" }, "Build space"), el("dd", {}, gb(detail.build_work_gb))) : null),
      nextStep ? el("p", { class: "next-step" }, el("span", {}, nextStep[0]), el("a", { class: "link", href: nextStep[1] }, nextStep[2])) : null,
      blocks.length > (nextStep ? 1 : 0) ? el("ul", { class: "blocks", role: "alert" }, blocks.filter((b) => b !== nextStep).map(([text, href, label]) =>
        el("li", {}, el("span", {}, text), href ? el("a", { class: "link", href }, label) : null))) : null,
      planSection("add", "Add", download, null),
      planSection("replace", "Replace", replace, "Acquired again from the current recipe; the installed copy stays until the new one is in place."),
      planSection("remove", "Remove", remove, null),
      indexSection(d, indexPlan),
      retained.length || !d.new ? el("section", { class: "plan-section retained" },
        el("h2", {}, el("span", { class: "plan-kind" }, "Retained")),
        el("p", { class: "note" }, retained.length ? "Your " + plural(retained.length, "custom file") + " and any files Svalbard did not put on the drive are left alone." : "Files on the drive that Svalbard did not put there are left alone.")) : null,
      remove.length ? el("label", { class: "check confirm-remove" }, confirm, el("span", {}, "Also remove " + plural(remove.length, "item") + " (" + gb(detail.remove_gb || 0) + ") from the drive")) : null,
    ],
    status: d.new ? "Nothing written yet" : plural(d.changes, "change") + " staged · nothing written yet",
    actions: [action("#/d/" + d.id + "/recipes", "Back to recipes"), save, go_],
  });
}

const TITLES = { sync: ["Synchronizing", "Synchronized"], import: ["Adding a file", "File added"], index: ["Rebuilding the search index", "Search index rebuilt"], platforms: ["Changing computers", "Computers changed"] };

// opsRows lists what the job works through: the reviewed plan, or after a
// reload the draft's pending downloads, with anything the job has reported.
function opsRows(job, d) {
  const planned = job.planned && job.planned.length ? job.planned : ((d.plan && d.plan.Detail && d.plan.Detail.download) || []);
  const rows = new Map(planned.map((p) => [p.id, { id: p.id, size: (p.size_gb || 0) * 2 ** 30, replace: p.replace }]));
  for (const it of job.items.values()) if (!rows.has(it.id) && !(job.removing || []).some((r) => r.id === it.id)) rows.set(it.id, { id: it.id, size: it.total || 0 });
  return [...rows.values()].map((row) => {
    const it = job.items.get(row.id) || {};
    const total = it.total || row.size;
    const got = it.status === "done" ? total : Math.min(it.downloaded || 0, total || Infinity);
    // All bytes in but not done yet: being written out to the drive and checked.
    const state = it.status === "done" ? "done" : it.status === "failed" ? "failed"
      : it.status === "active" ? (it.step && !it.total ? "building" : it.total && it.downloaded >= it.total ? "finishing" : "active") : "waiting";
    return { ...row, total, got, state, step: it.step, error: it.error };
  });
}

const STATE_TEXT = { done: "Done", failed: "Failed", active: "Downloading", building: "Building", finishing: "Finishing", waiting: "Waiting" };

export function renderOps() {
  const d = app.draft;
  const job = app.job && app.job.root === d.root ? app.job : null;
  if (!job || !job.state) {
    return shell({ page: "ops", folio: ["Vault / Operations", ""], title: "Operations",
      subtitle: "Nothing is running on this vault. After a restart of the Assembly Room, earlier work is not shown; the vault shows what was written.",
      body: [], status: "Idle", actions: [action("#/d/" + d.id + "/overview", "Back to the vault")] });
  }
  const kind = job.kind || (job.request && job.request.kind) || "sync";
  const [running, finished] = TITLES[kind] || ["Working", "Finished"];
  const rows = kind === "sync" ? opsRows(job, d) : [];
  const doneCount = rows.filter((r) => r.state === "done").length;
  const failed = rows.filter((r) => r.state === "failed");
  const totalBytes = rows.reduce((s, r) => s + (r.total || 0), 0);
  const gotBytes = rows.reduce((s, r) => s + (r.got || 0), 0);
  const pct = job.state === "done" ? 100 : totalBytes ? (gotBytes / totalBytes) * 100 : rows.length ? (doneCount / rows.length) * 100 : 0;
  const phase = job.state !== "running" ? "" : job.phase === "Index" ? "Index" : job.items.size ? "Download" : "Prepare";
  const stopped = job.state === "cancelled";
  return shell({
    page: "ops", folio: ["Vault / Operations", job.state === "running" ? "Running" : job.state],
    title: job.state === "running" ? (kind === "sync" ? "Downloading" : running) : job.state === "done" ? finished : stopped ? "Stopped" : "Stopped with an error",
    subtitle: job.state === "running" ? "You can close this tab; the work carries on, and this page picks it up again."
      : stopped ? "Everything finished so far is kept, and a half-downloaded file carries on from where it stopped when you continue." : job.error || "",
    body: [
      el("ol", { class: "phases" }, ["Prepare", "Download", "Index"].map((p) => el("li", { class: p === phase ? "current" : "" }, p))),
      job.state === "running" ? etaLine(job) : null,
      rows.length ? el("section", { class: "overall", "aria-label": "All downloads" },
        el("p", { class: "overall-line" }, el("span", {}, doneCount + " of " + plural(rows.length, "item")), el("span", { class: "num" }, bytes(gotBytes) + " of " + bytes(totalBytes))),
        el("div", { class: "bar big", role: "progressbar", "aria-label": "All downloads", "aria-valuemin": 0, "aria-valuemax": 100, "aria-valuenow": Math.round(pct) }, el("span", { style: `width:${pct}%` }))) : null,
      rows.length ? el("ul", { class: "register downloads" }, rows.map((r) => {
        const item = app.catalog.Items[r.id] || {};
        const p = r.total ? Math.min(100, (r.got / r.total) * 100) : r.state === "done" ? 100 : 0;
        return el("li", { class: "download " + r.state },
          kindIcon(r.id, item.Type),
          el("span", { class: "download-name" }, el("span", { class: "title" }, item.Label || r.id),
            r.state === "failed" ? el("span", { class: "desc error-text" }, r.error || "failed") : r.state === "building" && r.step ? el("span", { class: "desc" }, r.step)
              : r.state === "finishing" ? el("span", { class: "desc" }, "Writing it to the vault, then checking it") : null),
          el("span", { class: "state-word" }, r.replace && r.state === "waiting" ? "Update waiting" : STATE_TEXT[r.state]),
          el("div", { class: "bar small", role: "progressbar", "aria-label": item.Label || r.id, "aria-valuemin": 0, "aria-valuemax": 100, "aria-valuenow": Math.round(p) }, el("span", { style: `width:${p}%` })),
          el("span", { class: "num" }, r.state === "done" || !r.got ? bytes(r.total) : r.total ? bytes(r.got) + " / " + bytes(r.total) : bytes(r.got)));
      })) : null,
      (job.removing || []).length ? el("p", { class: "note" }, "Also removing " + job.removing.map((r) => (app.catalog.Items[r.id] || {}).Label || r.id).join(", ") + ".") : null,
      job.log.length ? el("details", { class: "log", open: !!app.ui.logOpen, ontoggle: (e) => { app.ui.logOpen = e.target.open; } },
        el("summary", {}, "Details"), el("pre", {}, job.log.slice(-200).join("\n"))) : null,
    ],
    status: job.state === "running" ? "Writing to the vault" : failed.length ? plural(failed.length, "item") + " failed" : "Nothing running",
    actions: job.state === "running"
      ? [el("button", { class: "ghost danger", type: "button", onclick: () => api("POST", "/api/jobs/cancel", { root: d.root }).catch(fail) }, "Stop")]
      : [action("#/d/" + d.id + "/overview", "Back to the vault"),
        job.state === "done" ? action("#/d/" + d.id + "/done", "See the result", { primary: true })
          : kind === "sync" && downloadOnly(d) ? el("button", { class: "btn", type: "button", onclick: () => startJob("sync") }, "Continue downloading", icon("arrow"))
          : kind === "sync" ? action("#/d/" + d.id + "/review", "Review and resume", { primary: true })
          : el("button", { class: "btn", type: "button", onclick: () => retry(job) }, retryLabel(kind))],
  });
}

// etaLine is the indexer's latest word on how long meaning search and
// video speech still take.
function etaLine(job) {
  const last = [...job.log].reverse().find((line) => /^(Meaning search|Video speech):/.test(line));
  return last ? el("p", { class: "note eta" }, last) : null;
}

const retryLabel = (kind) => ({ import: "Retry the import", index: "Rebuild again", platforms: "Retry the change" })[kind] || "Try again";

function retry(job) {
  const { kind, draft, rev, root, ...extra } = job.request || { kind: job.kind };
  return startJob(kind || "sync", extra);
}

// meaningLine says whether the vault can search by meaning, and where to
// turn it on when it cannot.
function meaningLine() {
  const d = app.draft;
  const strategy = (app.vault && app.vault.summary && app.vault.summary.IndexStrategy) || "keyword";
  if (strategy === "none") return null;
  if (d.index && d.index.meaning) return el("p", { class: "note" }, "Meaning search is on: it also finds related articles, not only matching words. ",
    el("a", { class: "link", href: "#/d/" + d.id + "/search" }, "See what it covers"));
  return el("p", { class: "note" }, "Meaning search is off: keyword search finds words, meaning search also finds related articles. ",
    el("a", { class: "link", href: "#/d/" + d.id + "/search" }, "Turn it on in Search"));
}

export async function renderDone() {
  const d = app.draft;
  const report = await api("GET", "/api/vaults/ready?root=" + encodeURIComponent(d.root)).catch((error) => ({ ready: false, checks: [{ name: "Ready check", ok: false, detail: error.message }] }));
  await refreshVault();
  const eject = el("button", { class: "ghost", type: "button", onclick: async () => {
    eject.disabled = true;
    try {
      const res = await api("POST", "/api/vaults/eject", { root: d.root });
      banner(res.message, res.ejected ? "" : "error");
    } catch (error) { fail(error); }
    eject.disabled = false;
  } }, "Prepare for removal");
  return shell({
    page: "done", folio: ["Vault / Complete", ""],
    title: report.ready ? "Archive ready" : "Finished, with work left",
    subtitle: report.ready ? "Every check passed. The vault holds what you chose." : "Some checks did not pass; each says what remains.",
    body: [
      el("ul", { class: "register checks" }, report.checks.map((c) => el("li", { class: "entry" },
        el("span", {}, el("span", { class: "title" }, c.name), c.detail ? el("span", { class: "sub" }, c.detail) : null),
        el("span", { class: "check-state " + (c.ok ? "ok" : "not-yet") }, c.ok ? "Yes" : "Not yet")))),
      meaningLine(),
      el("p", { class: "note" }, "These checks read the vault's plan and search index; files are not re-verified byte by byte yet."),
    ],
    status: report.ready ? "Ready" : "Work left",
    actions: [hasAtlas(d) ? el("button", { class: "ghost", type: "button", onclick: openAtlas }, "Open the atlas") : null, eject, action("#/d/" + d.id + "/overview", "Back to the vault", { primary: true })],
  });
}
