// Downloads: the open vault's job, streamed from the server. A reopened tab
// replays the job's recent events and carries on live.
import { app, $, el, gb, api, banner, fail, render, startJob, loadVault } from "/app.js";

const job = { root: "", items: new Map(), log: [], state: "", error: "", kind: "", since: 0 };
// The one open event stream, for job.root. Watching another vault aborts it,
// so one vault's events never fill in another's view.
let stream = null;

function badge() {
  const node = $("#jobs-badge");
  const items = [...job.items.values()];
  const done = items.filter((it) => it.status === "done" || it.status === "skip").length;
  node.hidden = !job.state;
  node.classList.toggle("failed", job.state === "failed");
  node.textContent = job.state === "running"
    ? (done === items.length && job.log.length ? "Indexing for search" : items.length ? "Downloading " + done + "/" + items.length : "Working")
    : job.state === "done" ? "Finished" : job.state === "failed" ? "Failed" : job.state === "cancelled" ? "Stopped" : "";
}

function apply(ev) {
  job.since = Math.max(job.since, ev.seq || 0);
  if (ev.kind === "progress" && ev.id) {
    const it = job.items.get(ev.id) || { id: ev.id };
    Object.assign(it, { status: ev.status || it.status, step: ev.step || "", error: ev.error || "", downloaded: ev.downloaded || it.downloaded, total: ev.total || it.total });
    job.items.set(ev.id, it);
  } else if (ev.kind === "log" || ev.kind === "index") {
    job.log.push(ev.kind === "index" ? [ev.id, ev.status, ev.message].filter(Boolean).join(" · ") : ev.message);
    if (job.log.length > 400) job.log.shift();
  } else if (ev.kind === "job") {
    job.state = ev.state;
    job.error = ev.error || "";
  }
}

// watchJob follows root's job; fresh resets what was shown for a new job.
export async function watchJob(root, fresh) {
  if (job.root !== root || fresh) Object.assign(job, { root, items: new Map(), log: [], state: fresh ? "running" : "", error: "", since: 0 });
  if (stream && stream.root === root) return;
  if (stream) stream.controller.abort();
  const mine = { root, controller: new AbortController() };
  stream = mine;
  try {
    const response = await fetch("/api/events?root=" + encodeURIComponent(root) + "&since=" + job.since, {
      headers: { "X-Svalbard-Key": sessionStorage.getItem("svalbard-configurator-key") }, signal: mine.controller.signal });
    if (response.status === 401) return render();
    const reader = response.body.getReader();
    const decoder = new TextDecoder();
    let buffer = "";
    for (;;) {
      const { value, done } = await reader.read();
      if (done || stream !== mine) break;
      buffer += decoder.decode(value, { stream: true });
      const frames = buffer.split("\n\n");
      buffer = frames.pop();
      for (const frame of frames) {
        const data = frame.split("\n").find((line) => line.startsWith("data: "));
        if (data) apply(JSON.parse(data.slice(6)));
      }
      badge();
      if (location.hash === "#downloads") paint();
    }
  } catch (error) {
    if (error.name !== "AbortError") banner("Lost contact with the configurator. Is svalbard launch still running?", "error");
  } finally {
    if (stream === mine) stream = null;
  }
  if (stream !== null || job.root !== root) return; // another vault's stream took over
  badge();
  if (job.state && job.state !== "running") {
    if (job.state === "done") {
      app.draft = await api("GET", "/api/draft?root=" + encodeURIComponent(root)).catch(() => app.draft);
      await loadVault();
    }
    if (job.error && /removed or replaced/.test(job.error)) { app.draft = null; location.hash = "#welcome"; }
    if (location.hash === "#downloads") paint();
  }
}

function pct(it) {
  return it.status === "done" ? 100 : it.total ? Math.min(100, (it.downloaded / it.total) * 100) : 0;
}

function stateText(it) {
  if (it.status === "failed") return "failed";
  if (it.status === "done") return "done";
  if (it.status === "skip") return "skipped";
  if (it.total) return gb(it.downloaded / 2 ** 30) + " / " + gb(it.total / 2 ** 30);
  return it.step || it.status || "waiting";
}

function paint() {
  const host = $("#job-items");
  if (!host) return;
  const items = [...job.items.values()];
  host.replaceChildren(...(items.length ? items.map((it) => el("div", { class: "job-item" + (it.status === "failed" ? " failed" : "") },
    el("span", {}, it.id),
    el("div", { class: "meter", role: "progressbar", "aria-valuenow": Math.round(pct(it)), "aria-valuemin": 0, "aria-valuemax": 100, "aria-label": it.id },
      el("i", { style: "width:" + pct(it) + "%" })),
    el("span", { class: "state" }, stateText(it)),
    it.error ? el("p", { class: "err" }, it.error) : null)) : [el("p", { class: "none" }, job.state === "running" ? "Preparing…" : "Nothing was downloaded.")]));
  const log = $("#job-log");
  log.textContent = job.log.join("\n");
  log.hidden = !job.log.length;
  log.scrollTop = log.scrollHeight;
  $("#job-status").textContent = job.state === "running" ? "Running. You can close this tab; the work carries on and this page picks it up again."
    : job.state === "done" ? "Finished." : job.state === "cancelled" ? "Stopped. Start it again to carry on where it left off."
    : job.state === "failed" ? job.error : "";
  $("#job-cancel").hidden = job.state !== "running";
  const failed = items.some((it) => it.status === "failed");
  $("#job-retry").hidden = job.state === "running" || !(failed || job.state === "failed" || job.state === "cancelled") || !app.draft;
}

export function renderDownloads(main) {
  main.replaceChildren(el("section", { class: "downloads" },
    el("h1", { class: "page-title" }, "Downloads"),
    el("p", { class: "lede", id: "job-status" }),
    el("div", { id: "job-items" }),
    el("pre", { class: "log", id: "job-log", hidden: true }),
    el("div", { class: "row-actions" },
      el("button", { class: "ghost", onclick: () => { location.hash = "#workbench"; } }, "Back to contents"),
      el("button", { class: "ghost", id: "job-retry", onclick: () => startJob("apply") }, "Try again"),
      el("button", { class: "btn", id: "job-cancel", onclick: async () => {
        try { await api("POST", "/api/jobs/cancel", { root: job.root }); } catch (error) { fail(error); }
      } }, "Stop"))));
  paint();
  if (job.root && !stream && job.state === "running") watchJob(job.root, false);
}
