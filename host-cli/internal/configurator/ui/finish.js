// Review, operations and completion: the exact plan before anything is
// written, the work while it runs, and what the vault holds afterwards.
import { app, el, icon, gb, bytes, api, banner, fail, shell, plural, action, startJob, go, presetOf, render, refreshVault, collectionOf, kindIcon } from "/app.js";
import { openAtlas } from "/overview.js";

function byCollection(items) {
  const groups = new Map();
  for (const it of items) {
    const name = collectionOf(it.id);
    if (!groups.has(name)) groups.set(name, []);
    groups.get(name).push(it);
  }
  return [...groups.entries()].sort(([a], [b]) => a.localeCompare(b));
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
          st.state === "auto" && st.needed_by ? el("span", { class: "why" }, " · for " + st.needed_by.join(", ")) : null),
          el("span", { class: "num" }, gb(it.size_gb || 0)));
      })))));
}

export async function renderReview() {
  // Review shows the draft as the server has it now, not as this tab last
  // saw it: another tab may have changed it.
  app.draft = await api("GET", "/api/drafts/" + app.draft.id);
  const d = app.draft;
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
  const go_ = el("button", { class: "btn", type: "button", disabled: blocks.length > 0 || (remove.length > 0), onclick: () => startJob("sync") },
    d.new ? "Create vault" : "Synchronize vault", icon("arrow"));
  confirm.addEventListener("change", () => { go_.disabled = blocks.length > 0 || !confirm.checked; });
  const preset = presetOf(d.preset);
  return shell({
    page: "review", folio: [d.new ? "Assembly / 04" : "Vault / Review", d.new ? "New vault" : ""],
    title: d.new ? "Review the new vault" : "Review changes", subtitle: "Confirm the exact plan before anything is written.",
    body: [
      el("dl", { class: "facts review-facts" },
        el("dt", { class: "label" }, "Target"), el("dd", {}, d.root || "Not chosen yet",
          d.new && d.target.path ? el("span", { class: "meta" }, " · " + d.target.volume + " · " + d.target.fs_type + " · checked again before writing") : null),
        preset ? [el("dt", { class: "label" }, "Edition"), el("dd", {}, (preset.Label || preset.Name) + (d.changes && !d.new ? "" : ""))] : null,
        el("dt", { class: "label" }, "Writes"), el("dd", {}, d.new ? "Creates the vault, downloads its recipes, then builds its search index" : "Saves the selection, applies it, then rebuilds the search index")),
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
      retained.length || !d.new ? el("section", { class: "plan-section retained" },
        el("h2", {}, el("span", { class: "plan-kind" }, "Retained")),
        el("p", { class: "note" }, retained.length ? "Your " + plural(retained.length, "custom file") + " and any files Svalbard did not put on the drive are left alone." : "Files on the drive that Svalbard did not put there are left alone.")) : null,
      remove.length ? el("label", { class: "check confirm-remove" }, confirm, el("span", {}, "Also remove " + plural(remove.length, "item") + " (" + gb(detail.remove_gb || 0) + ") from the drive")) : null,
    ],
    status: d.new ? "Nothing written yet" : plural(d.changes, "change") + " staged · nothing written yet",
    actions: [action(d.new ? "#/d/" + d.id + "/recipes" : "#/d/" + d.id + "/recipes", "Back to recipes"), go_],
  });
}

const TITLES = { sync: ["Synchronizing", "Synchronized"], import: ["Adding a file", "File added"], index: ["Rebuilding the search index", "Search index rebuilt"], platforms: ["Changing computers", "Computers changed"] };

export function renderOps() {
  const d = app.draft;
  const job = app.job && app.job.root === d.root ? app.job : null;
  if (!job || !job.state) {
    return shell({ page: "ops", folio: ["Vault / Operations", ""], title: "Operations",
      subtitle: "Nothing is running on this vault. After a restart of the Assembly Room, earlier work is not shown; the vault shows what was written.",
      body: [], status: "Idle", actions: [action("#/d/" + d.id + "/overview", "Back to the vault")] });
  }
  const items = [...job.items.values()];
  const failed = items.filter((it) => it.status === "failed");
  // Apply counts the items it works through; until it says, there is no
  // total to show.
  const total = job.itemsTotal || 0;
  const done = Math.min(job.itemsDone || 0, total);
  const got = items.reduce((s, it) => s + (it.downloaded || 0), 0);
  const active = items.filter((it) => it.status && !["done", "skip", "failed", "queued", "waiting"].includes(it.status));
  const kind = job.kind || (job.request && job.request.kind) || "sync";
  // A sync that started from a new vault's draft created the vault.
  const creating = kind === "sync" && job.request && String(job.request.draft || "").startsWith("n-");
  const [running, finished] = creating ? ["Creating the vault", "Vault created"] : TITLES[kind] || ["Working", "Finished"];
  const pct = job.state === "done" ? 100 : total ? (done / total) * 100 : 0;
  const phase = job.state !== "running" ? "" : job.phase === "Index" ? "Index" : items.length ? "Download" : "Prepare";
  return shell({
    page: "ops", folio: ["Vault / Operations", job.state === "running" ? "Running" : job.state],
    title: job.state === "running" ? running : job.state === "done" ? finished : job.state === "cancelled" ? "Stopped" : "Stopped with an error",
    subtitle: job.state === "running" ? "You can close this tab; the work carries on, and this page picks it up again." : job.error || "",
    body: [
      el("ol", { class: "phases" }, ["Prepare", "Download", "Index"].map((p) => el("li", { class: p === phase ? "current" : "" }, p))),
      total || got ? el("div", { class: "overall" },
        el("p", { class: "num" }, (total ? done + " of " + plural(total, "item") : "Working out what to download") + (got ? " · " + bytes(got) + " downloaded" : "")),
        el("div", { class: "bar", role: "progressbar", "aria-valuemin": 0, "aria-valuemax": 100, "aria-valuenow": Math.round(pct) }, el("span", { style: `width:${pct}%` }))) : null,
      active.length ? el("ul", { class: "register now" }, active.slice(0, 6).map((it) => el("li", { class: "entry" },
        el("span", { class: "title" }, it.id), el("span", { class: "meta" }, it.step || it.status),
        el("span", { class: "num" }, it.total ? bytes(it.downloaded || 0) + " of " + bytes(it.total) : "")))) : null,
      failed.length ? el("section", { class: "plan-section remove" }, el("h2", {}, el("span", { class: "plan-kind" }, "Failed"), el("span", { class: "num" }, plural(failed.length, "item"))),
        el("ul", { class: "register" }, failed.map((it) => el("li", { class: "entry" }, el("span", { class: "title" }, it.id), el("span", { class: "meta" }, it.error || "failed"))))) : null,
      job.log.length ? el("details", { class: "log", open: !!app.ui.logOpen, ontoggle: (e) => { app.ui.logOpen = e.target.open; } },
        el("summary", {}, "Details"), el("pre", {}, job.log.slice(-200).join("\n"))) : null,
    ],
    status: job.state === "running" ? "Writing to the vault" : "Nothing running",
    actions: job.state === "running"
      ? [el("button", { class: "ghost danger", type: "button", onclick: () => api("POST", "/api/jobs/cancel", { root: d.root }).catch(fail) }, "Stop")]
      : [action("#/d/" + d.id + "/overview", "Back to the vault"),
        job.state === "done" ? action("#/d/" + d.id + "/done", "See the result", { primary: true })
          : kind === "sync" ? action("#/d/" + d.id + "/review", "Review and resume", { primary: true })
          : el("button", { class: "btn", type: "button", onclick: () => retry(job) }, retryLabel(kind))],
  });
}

const retryLabel = (kind) => ({ import: "Retry the import", index: "Rebuild again", platforms: "Retry the change" })[kind] || "Try again";

function retry(job) {
  const { kind, draft, rev, root, ...extra } = job.request || { kind: job.kind };
  return startJob(kind || "sync", extra);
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
        el("span", { class: "state " + (c.ok ? "add" : "remove") }, c.ok ? "Passed" : "Not yet")))),
      el("p", { class: "note" }, "These checks read the vault's plan and search index; files are not re-verified byte by byte yet."),
    ],
    status: report.ready ? "Ready" : "Work left",
    actions: [el("button", { class: "ghost", type: "button", onclick: openAtlas }, "Open the atlas"), eject, action("#/d/" + d.id + "/overview", "Back to the vault", { primary: true })],
  });
}
