import { enabled, grant, inventory, changeTab } from "./tabs.js";
import { identify, run } from "./page.js";
const $ = (id) => document.getElementById(id);
const copy = {
  trouble: ["Installation & permissions", "نصب و مجوزها"],
  installed: ["Extension loaded. For browser controls choose All tabs, then Allow web tabs. Test on a regular site.", "افزونه نصب شده. در یک صفحهٔ وب عادی، «همهٔ تب‌ها» و بعد «اجازهٔ دسترسی به تب‌های وب» را بزن."],
  local: ["To add local voice, open Pilot → Permissions → Chrome bridge → Enable, then connect here.", "برای اتصال صوتی در پایلوت «مجوزها» و سپس «اتصال کروم» و «فعال‌سازی» را بزن و از همین‌جا وصل شو."],
  page: ["Page tools", "ابزار صفحه"],
  allTabs: ["All tabs", "همهٔ تب‌ها"],
  enable: ["Allow web tabs", "اجازهٔ دسترسی به تب‌های وب"],
  disable: ["Remove access to all sites", "لغو دسترسی به همهٔ سایت‌ها"],
  permission: [
    "Search and manage web tabs in all regular windows. Chrome will ask for access to HTTP and HTTPS sites. Sharing with MCP remains off until you connect.",
    "تب‌های وب همهٔ پنجره‌های عادی را مدیریت کن. کروم برای سایت‌های وب مجوز می‌خواهد. اشتراک با MCP فقط با اتصال جداگانه فعال می‌شود.",
  ],
  connectAll: ["Connect all tabs", "اتصال همهٔ تب‌ها"],
  shareAll: [
    "Connect all tabs gives local Pilot and MCP clients access to titles, visible text and controls across regular websites for 15 minutes, including new tabs.",
    "با اتصال همهٔ تب‌ها، نابو و کلاینت محلی MCP تا ۱۵ دقیقه به عنوان، متن قابل‌مشاهده و کنترل‌های تب‌های وب فعلی و جدید دسترسی دارند.",
  ],
  sharing: [
    "Sharing all web tabs · Review actions here when ! appears.",
    "همهٔ تب‌های وب متصل‌اند. با دیدن ! درخواست را اینجا بررسی کن.",
  ],
  matches: ["Select results", "انتخاب نتایج"],
  run: ["Apply", "اعمال"],
  filter: ["Search title or site", "جست‌وجوی عنوان یا سایت"],
  refresh: ["Refresh", "تازه‌سازی"],
  window: ["Window", "پنجره"],
  tab: ["Tab", "تب"],
  activate_tab: ["Switch", "نمایش"],
  duplicate_tab: ["Duplicate", "تکثیر"],
  mute_tab: ["Mute", "بی‌صدا"],
  unmute_tab: ["Unmute", "با صدا"],
  pin_tab: ["Pin", "سنجاق"],
  unpin_tab: ["Unpin", "برداشتن سنجاق"],
  move_tab: ["Move to window", "انتقال به پنجره"],
  detach_tab: ["New window", "پنجرهٔ جدید"],
  tools: ["Tools", "ابزار"],
  empty: ["No matching web tabs", "تبی پیدا نشد"],
  cancel: ["Cancel", "لغو"],
  selected: ["selected", "انتخاب شده"],
  denied: ["Site access not granted", "مجوز سایت داده نشد"],
  confirm: [
    "Close selected tabs? Unsaved changes could be lost.",
    "تب‌های انتخاب‌شده بسته شوند؟ تغییرات ذخیره‌نشده ممکن است از دست بروند.",
  ],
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
let multi = false,
  manager = false,
  rows = [],
  chosen = new Set(),
  generation = 0;
let scope = null,
  link = null,
  review = null,
  items = [],
  busy = false;
function staticText() {
  if (chrome.runtime?.getManifest) {
    const expected = "lielllmijckbcdpdgmmpblchcfifddkg";
    const info = chrome.runtime.getManifest();
    $("installStatus").textContent = "v" + info.version + " · " +
      (chrome.runtime.id === expected ? "ID ✓" : "Unexpected extension ID");
  }
  document.documentElement.lang = lang ? "fa" : "en";
  document.documentElement.dir = lang ? "rtl" : "ltr";
  $("lang").textContent = lang ? "English" : "فارسی";
  for (const el of document.querySelectorAll("[data-i]"))
    el.textContent = t(el.dataset.i);
  for (const [id, label] of [
    ["filter", "filter"],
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
  if (multi && manager) totals();
  const live =
    link?.ready &&
    (link.multi || link.documentId === scope?.documentId) &&
    link.until > Date.now();
  $("site").textContent = scope?.site || "Chrome";
  $("connect").classList.toggle("live", !!link);
  $("state").classList.toggle("live", !!live);
  $("connect").disabled = busy || (!multi && !scope && !link);
  $("connect").textContent = t(
    link ? "stop" : multi ? "connectAll" : "connect",
  );
  $("state").textContent = live
    ? t("linked") +
      " · " +
      Math.ceil((link.until - Date.now()) / 60000) +
      " min"
    : t(!link ? "off" : link.ready ? "other" : "wait");
  $("scope").textContent = t(
    link?.multi
      ? "sharing"
      : live
        ? "voice"
        : multi
          ? "shareAll"
          : scope
            ? "hint"
            : "blocked",
  );
  $("commands").disabled = busy || !scope || !!review;
  $("review").hidden = !review || !link;
  $("manager").hidden = !manager;
  $("commands").hidden = manager;
  $("pageView").setAttribute("aria-pressed", String(!manager));
  $("tabView").setAttribute("aria-pressed", String(manager));
  $("welcome").hidden = multi;
  $("workspace").hidden = !multi;
  $("legend").textContent = scope?.targeted
    ? t("tab") + " " + scope.tabId + " · " + scope.site
    : t("nav");
  if (review && link) {
    $("action").textContent = [
      review.destination.site,
      ...(link.multi
        ? [
            t("window") +
              " " +
              review.destination.windowId +
              " · " +
              t("tab") +
              " " +
              review.destination.position,
          ]
        : []),
      t(review.args.op),
      review.target.label || review.target.type,
      review.args.text,
      review.args.windowId ? t("window") + " " + review.args.windowId : null,
      review.args.position ? t("tab") + " " + review.args.position : null,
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
  if (db.reason && !link) {
    status(db.reason);
    if (db.reason.includes("bridge")) $("setup").open = true;
  }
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
$("connect").onclick = () =>
  perform(() => send(link ? "stop" : "connect", { multi }));
$("lang").onclick = () =>
  perform(async () => {
    lang = 1 - lang;
    await chrome.storage.local.set({ lang: lang ? "fa" : "en" });
    staticText();
    choose();
    if (multi) render();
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
multi = await enabled();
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
function filtered() {
  const q = $("filter").value.trim().toLocaleLowerCase();
  return rows.filter((r) =>
    (r.title + " " + r.site + " " + r.tabId).toLocaleLowerCase().includes(q),
  );
}
function totals() {
  const list = filtered(),
    n = list.filter((r) => chosen.has(r.tabId)).length;
  $("count").textContent = n + " / " + list.length + " " + t("selected");
  $("all").checked = n > 0 && n === list.length;
  $("all").indeterminate = n > 0 && n < list.length;
  $("batch").disabled = !n || busy || !!review;
}
function render() {
  const body = $("rows"),
    frag = document.createDocumentFragment(),
    list = filtered();
  let group = null;
  const entry = (tag, text, cls) => {
    const e = document.createElement(tag);
    e.textContent = text;
    e.className = cls;
    return e;
  };
  for (const row of list) {
    if (group !== row.windowId) {
      group = row.windowId;
      frag.append(entry("div", t("window") + " " + group, "group"));
    }
    const line = entry("div", "", row.active ? "tab active" : "tab"),
      check = document.createElement("input");
    check.type = "checkbox";
    check.checked = chosen.has(row.tabId);
    check.setAttribute("aria-label", row.title || row.site);
    check.onchange = () => {
      check.checked ? chosen.add(row.tabId) : chosen.delete(row.tabId);
      totals();
    };
    const label = entry("button", "", "tabName");
    const title = entry("b", row.title || row.site, "");
    title.dir = "auto";
    label.append(
      title,
      entry(
        "small",
        [
          row.position,
          row.site,
          row.pinned ? t("pin_tab") : "",
          row.muted ? t("mute_tab") : row.audible ? "♫" : "",
        ]
          .filter(Boolean)
          .join(" · "),
        "",
      ),
    );
    label.title = t("activate_tab") + " · " + row.title;
    label.onclick = () =>
      perform(async () => {
        await changeTab(row, { op: "activate_tab" });
        window.close();
      });
    const tools = entry("button", t("tools"), "tools");
    tools.onclick = () =>
      perform(async () => {
        const next = await identify(row.tabId);
        if (next.windowId !== row.windowId || next.site !== row.site)
          throw Error("Tab changed.");
        scope = next;
        items = [];
        choose();
        $("query").value = "";
        manager = false;
      });
    line.append(check, label, tools);
    frag.append(line);
  }
  if (!list.length) frag.append(entry("p", t("empty"), ""));
  body.replaceChildren(frag);
  const ops = $("operation"),
    old = ops.value;
  ops.replaceChildren(
    ...[
      "mute_tab",
      "unmute_tab",
      "pin_tab",
      "unpin_tab",
      "reload",
      "duplicate_tab",
      "detach_tab",
      "close_tab",
    ].map((op) => new Option(t(op), op)),
    ...[...new Set(rows.map((r) => r.windowId))].map(
      (id) => new Option(t("move_tab") + " " + id, "move_tab:" + id),
    ),
  );
  ops.setAttribute("aria-label", t("run"));
  if ([...ops.options].some((o) => o.value === old)) ops.value = old;
  totals();
}
async function loadRows() {
  const current = ++generation;
  const list = await inventory();
  if (current !== generation || !multi) return;
  rows = list;
  const ids = new Set(list.map((r) => r.tabId));
  chosen = new Set([...chosen].filter((id) => ids.has(id)));
  render();
}
$("pageView").onclick = () => {
  manager = false;
  paint();
};
$("tabView").onclick = () =>
  perform(async () => {
    manager = true;
    multi = await enabled();
    if (multi) await loadRows();
  });
$("enable").onclick = () =>
  perform(async () => {
    if (!(await chrome.permissions.request(grant))) throw Error(t("denied"));
    if (link) await send("stop");
    multi = await enabled();
    if (multi) await loadRows();
  });
$("disable").onclick = () =>
  perform(async () => {
    if (link) await send("stop");
    await chrome.permissions.remove(grant);
    multi = await enabled();
    chosen.clear();
    rows = [];
    $("rows").replaceChildren();
    items = [];
    choose();
    scope = null;
    try {
      scope = await identify();
    } catch {}
  });
$("refresh").onclick = () => perform(loadRows);
$("filter").oninput = () => {
  chosen.clear();
  render();
};
$("all").onchange = () => {
  chosen = new Set($("all").checked ? filtered().map((r) => r.tabId) : []);
  render();
};
$("batch").onclick = () =>
  perform(async () => {
    const targets = filtered().filter((r) => chosen.has(r.tabId));
    if (!targets.length || review) return;
    const [op, dest] = $("operation").value.split(":");
    if (
      op === "close_tab" &&
      !confirm(t("confirm") + " (" + targets.length + ")")
    )
      return;
    let done = 0;
    for (const row of targets) {
      try {
        await changeTab(row, { op, windowId: dest ? Number(dest) : undefined });
        chosen.delete(row.tabId);
        done++;
      } catch {}
    }
    await loadRows();
    status(t("ok") + " · " + done + " / " + targets.length);
  });
let timer;
function changed() {
  if (!manager || !multi) return;
  clearTimeout(timer);
  timer = setTimeout(() => loadRows().catch((err) => status(err.message)), 150);
}
for (const ev of [
  chrome.tabs.onUpdated,
  chrome.tabs.onActivated,
  chrome.tabs.onCreated,
  chrome.tabs.onRemoved,
  chrome.tabs.onMoved,
  chrome.tabs.onAttached,
  chrome.tabs.onDetached,
])
  ev.addListener(changed);
