import { identify, run } from "./page.js";
const $ = (id) => document.getElementById(id);
const copy = {
  nav: ["This tab", "تب فعلی"],
  back: ["← Back", "عقب"],
  forward: ["Next →", "جلو"],
  reload: ["Reload", "بارگذاری"],
  up: ["↑ Up", "↑ بالا"],
  down: ["↓ Down", "↓ پایین"],
  top: ["Top", "ابتدا"],
  find: ["Find", "جست‌وجو"],
  query: ["Find text on this page", "جست‌وجو در صفحه"],
  mark: ["Highlight", "نشانه‌گذاری"],
  controls: ["Show page controls", "نمایش کنترل‌های صفحه"],
  clear: ["Clear mark", "حذف نشان"],
  linked: ["Connected", "وصل شد"],
  off: ["Local tools", "ابزارهای محلی"],
  wait: ["Connecting…", "در حال اتصال"],
  connect: ["Connect Pilot", "اتصال به نابو"],
  stop: ["Disconnect", "قطع اتصال"],
  hint: [
    "Share this tab’s visible text and controls with local Pilot and MCP clients for up to 15 minutes. Review clicks and edits here.",
    "با اتصال، متن و کنترل‌های قابل مشاهدهٔ تب تا ۱۵ دقیقه در دسترس نابو و کلاینت‌های محلی MCP قرار می‌گیرند. کلیک و ویرایش را اینجا تأیید کن.",
  ],
  voice: [
    "Try “Chrome, scroll down” in Pilot. Open this icon when ! appears to review a request.",
    "در نابو بگو «کروم برو پایین». برای بررسی درخواست، با دیدن علامت ! روی آیکون بزن.",
  ],
  blocked: [
    "Open a regular website to use Pilot.",
    "یک سایت معمولی را باز کن.",
  ],
  review: ["Review one action", "بررسی یک اقدام"],
  allow: ["Allow once", "فقط همین بار"],
  deny: ["Decline", "رد درخواست"],
  click: ["Click", "کلیک"],
  fill: ["Fill", "درج متن"],
  select: ["Select", "انتخاب"],
  new_tab: ["Open tab", "باز کردن تب"],
  close_tab: ["Close tab", "بستن تب"],
  input: ["Text to insert", "متن برای درج"],
  none: [
    "No eligible controls in view.",
    "کنترلی در بخش قابل مشاهده پیدا نشد.",
  ],
  ok: ["Done", "انجام شد"],
  other: ["Connected elsewhere", "متصل به تب دیگر"],
  expired: ["Expired", "منقضی شد"],
};
let lang = (await chrome.storage.local.get("lang")).lang === "fa" ? 1 : 0;
const t = (k) => copy[k]?.[lang] || k;
let scope = null,
  link = null,
  review = null,
  items = [],
  busy = false;
function staticText() {
  document.documentElement.lang = lang ? "fa" : "en";
  document.documentElement.dir = lang ? "rtl" : "ltr";
  $("lang").textContent = lang ? "English" : "فارسی";
  for (const el of document.querySelectorAll("[data-i]"))
    el.textContent = t(el.dataset.i);
  for (const [id, label] of [
    ["query", "query"],
    ["value", "input"],
    ["targets", "controls"],
    ["options", "select"],
  ]) {
    $(id).setAttribute("aria-label", t(label));
    $(id).placeholder = t(label);
  }
}
function status(s = "") {
  $("log").textContent = s;
}
function target() {
  return items[$("targets").selectedIndex];
}
function choose() {
  const item = target();
  $("choices").hidden = !item;
  if (!item) return;
  $("value").value = "";
  $("value").hidden = item.type !== "text";
  $("options").hidden = item.type !== "select";
  $("options").replaceChildren(
    ...(item.options || []).map((s) => new Option(s, s)),
  );
  $("apply").textContent = t(
    item.type === "text" ? "fill" : item.type === "select" ? "select" : "click",
  );
}
function paint() {
  const live =
    link?.ready &&
    link.documentId === scope?.documentId &&
    link.until > Date.now();
  $("site").textContent = scope?.site || "Chrome";
  $("connect").classList.toggle("live", !!link);
  $("state").classList.toggle("live", !!live);
  $("connect").disabled = busy || (!scope && !link);
  $("connect").textContent = t(link ? "stop" : "connect");
  $("state").textContent = live
    ? t("linked") +
      " · " +
      Math.ceil((link.until - Date.now()) / 60000) +
      " min"
    : t(!link ? "off" : link.ready ? "other" : "wait");
  $("scope").textContent = t(live ? "voice" : scope ? "hint" : "blocked");
  $("commands").disabled = busy || !scope || !!review;
  $("review").hidden = !review || !live;
  if (review && live) {
    $("action").textContent = [
      scope.site,
      t(review.args.op),
      review.target.label || review.target.type,
      review.args.text,
    ]
      .filter(Boolean)
      .join("\n");
    $("approve").disabled = busy || Date.now() >= review.until;
    $("reject").disabled = busy;
  }
}
async function refresh() {
  const db = await chrome.storage.session.get(["link", "review", "reason"]);
  link = db.link;
  review = db.review;
  if (db.reason && !link) status(db.reason);
  paint();
}
async function perform(fn) {
  if (busy) return;
  busy = true;
  paint();
  status();
  try {
    await fn();
  } catch (e) {
    status(e.message);
  } finally {
    busy = false;
    await refresh();
  }
}
async function send(op, extra = {}) {
  const result = await chrome.runtime.sendMessage({ op, ...extra });
  if (!result?.ok) throw Error(result?.error || t("expired"));
}
function action(a) {
  return perform(async () => {
    const data = await run(scope, a);
    if (a.op === "controls") {
      items = data.items;
      $("targets").replaceChildren(
        ...items.map(
          (it, i) => new Option(i + 1 + " · " + (it.label || it.type), it.ref),
        ),
      );
      choose();
      if (!items.length) status(t("none"));
      return;
    }
    if (["click", "fill", "select"].includes(a.op)) {
      items = [];
      choose();
    }
    status(data.zoom ? data.zoom + "%" : t("ok"));
  });
}
$("connect").onclick = () => perform(() => send(link ? "stop" : "connect"));
$("lang").onclick = () =>
  perform(async () => {
    lang = 1 - lang;
    await chrome.storage.local.set({ lang: lang ? "fa" : "en" });
    staticText();
    choose();
  });
for (const id of ["approve", "reject"])
  $(id).onclick = () =>
    perform(() =>
      send("decision", { id: review.id, approve: id === "approve" }),
    );
for (const b of document.querySelectorAll("[data-op]"))
  b.onclick = () => action({ op: b.dataset.op });
$("search").onsubmit = (e) => {
  e.preventDefault();
  void action({ op: "find", text: $("query").value });
};
$("list").onclick = () => action({ op: "controls" });
$("targets").onchange = choose;
$("mark").onclick = () => action({ op: "mark", ref: target().ref });
$("apply").onclick = () => {
  const { ref, type } = target();
  if (type === "text")
    return action({ op: "fill", ref, text: $("value").value });
  if (type === "select")
    return action({ op: "select", ref, text: $("options").value });
  return action({ op: "click", ref });
};
staticText();
try {
  scope = await identify();
} catch {
  status(t("blocked"));
}
chrome.storage.onChanged.addListener((_, area) => {
  if (area === "session") void refresh();
});
await refresh();
setInterval(paint, 1000);
