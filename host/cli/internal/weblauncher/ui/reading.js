/* PDF reading positions. The document frame reports its page; the drive keeps
   it, because the dashboard and document origins change with every launch. */
const pdfResume = new Map();
let pdfSave;
function loadPDFPosition(item) {
  if (item.format !== "PDF" || !item.source || pdfResume.has(item.source)) return;
  pdfResume.set(item.source, 0);
  request("/api/reading?" + new URLSearchParams({source:item.source})).then(saved => {
    const page = saved?.chapter === "page" ? saved.block : 0;
    if (page > 1) pdfResume.set(item.source, page);
    if (page > 1 && selection === item) resumePDF(page);
  }).catch(() => {});
}
// A frame that opened before the position arrived moves to it without adding a Back step.
function resumePDF(page) {
  const frame = byId("reader-frame");
  if (!frame?.src.includes("/.svalbard-reader/") || frame.dataset.resumed) return;
  const address = new URL(frame.src), file = address.searchParams.get("file") || "";
  if (file.includes("#")) return;
  address.searchParams.set("file", file + "#page=" + page);
  frame.dataset.resumed = "1";
  frame.contentWindow?.location.replace(address.href);
}
function pdfStartPage(item) {
  return item?.source ? pdfResume.get(item.source) || 0 : 0;
}
window.addEventListener("message", event => {
  const frame = byId("reader-frame"), report = event.data?.svalbardReader;
  if (!frame || event.source !== frame.contentWindow || !report || articleOpen || !selection?.source?.startsWith("books/")) return;
  const page = Math.trunc(report.page), pages = Math.trunc(report.pages);
  if (!(page >= 1 && pages >= page)) return;
  const source = selection.source;
  pdfResume.set(source, page);
  frame.dataset.resumed = "1";
  pdfUnsaved = {source, page, percent: Math.round(page / pages * 100)};
  clearTimeout(pdfSave);
  pdfSave = setTimeout(() => { if (Date.now() - pdfLastSave > 60_000) savePDFPosition(); }, 1500);
});
// Every write wears the stick: the drive gets the page at most once a
// minute while reading, and when the tab is hidden or closed.
let pdfUnsaved = null, pdfLastSave = 0;
function savePDFPosition(keepalive = false) {
  if (!pdfUnsaved) return;
  const {source, page, percent} = pdfUnsaved;
  pdfUnsaved = null;
  pdfLastSave = Date.now();
  fetch("/api/reading?" + new URLSearchParams({source}), {
    method: "POST", keepalive,
    headers: {"Content-Type": "application/json", "X-Svalbard-Request": "1"},
    body: JSON.stringify({chapter:"page", block:page, percent})
  }).catch(() => {});
}
window.addEventListener("pagehide", () => savePDFPosition(true));
document.addEventListener("visibilitychange", () => { if (document.hidden) savePDFPosition(true); });
