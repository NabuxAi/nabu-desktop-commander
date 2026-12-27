import { enabled, changeTab, targetTab, tabOps } from "./tabs.js";
import { identify, run } from "./page.js";
const db = chrome.storage.session;
const host = "com.nabuxai.pilot";
const reviews = new Set([
  "click",
  "fill",
  "select",
  "back",
  "forward",
  "reload",
  "new_tab",
  "close_tab",
  "duplicate_tab",
  "detach_tab",
  "move_tab",
]);
const direct = new Set([
  "controls",
  "snapshot",
  "find",
  "clear",
  "mark",
  "focus",
  "up",
  "down",
  "top",
  "bottom",
  "zoom_in",
  "zoom_out",
  "reset_zoom",
]);
async function badge(text, color = "#6045dd") {
  await chrome.action.setBadgeBackgroundColor({ color });
  await chrome.action.setBadgeText({ text });
}
async function stop(reason = "", key = null) {
  const { link } = await db.get("link");
  if (key && link?.key !== key) return;
  await db.remove(["link", "review", "decision"]);
  await db.set({ reason });
  await badge("");
}
async function connect(multi = false) {
  if (multi && !(await enabled()))
    throw Error("Allow access in All tabs first.");
  const scope = multi ? { multi: true } : await identify();
  const { link: old } = await db.get("link");
  if (old) throw Error("Disconnect the other tab first.");
  const key = crypto.randomUUID(),
    until = Date.now() + 900000;
  const link = { ...scope, key, until, ready: false };
  await db.set({ link, reason: "" });
  const port = chrome.runtime.connectNative(host);
  function reply(id, body) {
    try {
      port.postMessage({ id, ...body });
    } catch {}
  }
  async function live() {
    const { link: now } = await db.get("link");
    return now?.key === key && now.ready && now.until > Date.now();
  }
  async function execute(destination, args) {
    if (!(await live())) throw Error("Session expired");
    if (tabOps.has(args.op)) {
      const check = await identify(destination.tabId);
      if (
        check.documentId !== destination.documentId ||
        check.windowId !== destination.windowId
      )
        throw Error("Tab changed.");
      return changeTab(destination, args);
    }
    return run(destination, args);
  }
  const changes = async (delta, area) => {
    if (area !== "session") return;
    try {
      if (delta.link && delta.link.newValue?.key !== key) {
        chrome.storage.onChanged.removeListener(changes);
        port.disconnect();
        return;
      }
      const choice = delta.decision?.newValue;
      if (!choice || choice.key !== key || !(await live())) return;
      const { review } = await db.get("review");
      if (!review || choice.id !== review.id) return;
      await db.remove(["review", "decision"]);
      await badge(multi ? "ALL" : "ON");
      if (!choice.approve || Date.now() >= review.until) {
        reply(review.id, { ok: false, error: "Declined or expired" });
        return;
      }
      try {
        if (!(await live())) return;
        const data = await execute(review.destination, review.args);
        reply(review.id, { ok: true, data });
      } catch (e) {
        reply(review.id, { ok: false, error: e.message });
      }
    } catch (e) {
      await stop(e.message, key);
    }
  };
  chrome.storage.onChanged.addListener(changes);
  port.onDisconnect.addListener(async () => {
    const why = chrome.runtime.lastError?.message;
    chrome.storage.onChanged.removeListener(changes);
    try {
      await stop(
        why
          ? "Chrome bridge unavailable. Check Pilot → Permissions → Chrome bridge → Enable."
          : "Disconnected",
        key,
      );
    } catch {}
  });
  let queue = Promise.resolve();
  port.onMessage.addListener((msg) => (queue = queue.then(() => receive(msg))));
  async function receive(msg) {
    try {
      if (msg.error) {
        await stop(msg.error, key);
        return;
      }
      if (msg.ready === true) {
        const state = await db.get("link");
        if (state.link?.key === key) {
          await db.set({ link: { ...link, ready: true } });
          await badge(multi ? "ALL" : "ON");
        }
        return;
      }
      if (!(await live())) return;
      if (msg.cancel) {
        const { review } = await db.get("review");
        if (review?.id === msg.cancel) {
          await db.remove(["review", "decision"]);
          await badge(multi ? "ALL" : "ON");
        }
        return;
      }
      const { id, args } = msg;
      if (!/^[a-f0-9]{32}$/.test(id) || !args) throw Error("Invalid request");
      const { review } = await db.get("review");
      if (review) {
        reply(id, {
          ok: false,
          error: "Another action is waiting for review.",
        });
        return;
      }
      if (
        !multi &&
        (args.tabId !== undefined ||
          tabOps.has(args.op) ||
          args.op === "list_tabs")
      )
        throw Error("Connect in All tabs mode first.");
      if (multi && args.op === "list_tabs") {
        const data = await targetTab(args);
        if (await live()) reply(id, { ok: true, data });
        return;
      }
      const tab = multi ? await targetTab(args) : null;
      if (multi && tabOps.has(args.op) && !reviews.has(args.op)) {
        if (!(await live())) return;
        reply(id, { ok: true, data: await changeTab(tab, args) });
        return;
      }
      const destination = multi
        ? { ...tab, ...(await identify(tab.tabId)) }
        : scope;
      if (
        multi &&
        (destination.site !== tab.site || destination.windowId !== tab.windowId)
      )
        throw Error("Tab changed. Refresh tabs.");
      if (direct.has(args.op)) {
        const data = await execute(destination, args);
        if (await live())
          reply(id, {
            ok: true,
            data: multi ? { ...data, tabId: destination.tabId } : data,
          });
        return;
      }
      if (!reviews.has(args.op)) throw Error("Unsupported operation");
      const target = args.ref
        ? await run(destination, { op: "preview", ref: args.ref })
        : { label: destination.title || destination.site };
      if (!(await live())) return;
      await db.set({
        review: {
          id,
          args,
          target,
          destination,
          until: Date.now() + 30000,
          key,
        },
      });
      await badge("!", "#bd4b23");
    } catch (e) {
      reply(msg.id, { ok: false, error: e.message });
    }
  }
  port.postMessage({ hello: 1 });
}
chrome.runtime.onMessage.addListener((msg, sender, respond) => {
  if (
    sender.id !== chrome.runtime.id ||
    sender.url !== chrome.runtime.getURL("popup.html")
  )
    return false;
  (async () => {
    try {
      if (msg.op === "connect") await connect(msg.multi === true);
      else if (msg.op === "stop") await stop();
      else if (msg.op === "decision") {
        const { review } = await db.get("review");
        if (!review || review.id !== msg.id) throw Error("No pending action.");
        await db.set({
          decision: {
            key: review.key,
            id: review.id,
            approve: msg.approve === true,
          },
        });
      } else throw Error("Unknown operation");
      respond({ ok: true });
    } catch (e) {
      respond({ ok: false, error: e.message });
    }
  })();
  return true;
});
async function revokeIf(test) {
  try {
    const { link } = await db.get("link");
    if (link && !link.multi && test(link))
      await stop("Tab changed. Reconnect when ready.", link.key);
  } catch {}
}
chrome.tabs.onRemoved.addListener((id) => revokeIf((s) => s.tabId === id));
chrome.tabs.onActivated.addListener((t) =>
  revokeIf((s) => s.tabId !== t.tabId),
);
chrome.tabs.onUpdated.addListener((id, change) => {
  if (change.status === "loading" || change.url)
    void revokeIf((s) => s.tabId === id);
});
chrome.windows.onFocusChanged.addListener((id) => {
  if (id !== chrome.windows.WINDOW_ID_NONE)
    void revokeIf((s) => s.windowId !== id);
});
chrome.runtime.onInstalled.addListener(() => {
  void stop().catch(() => {});
});

chrome.permissions.onRemoved.addListener(async () => {
  if (!(await enabled()) && (await db.get("link")).link?.multi)
    await stop("All tabs permission removed.");
});
