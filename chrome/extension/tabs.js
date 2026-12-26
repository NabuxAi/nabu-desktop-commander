// Multi-tab access is granted by the user in the popup, separately from sharing.
export const grant = { origins: ["http://*/*", "https://*/*"] };
export const enabled = () => chrome.permissions.contains(grant);
export const tabOps = new Set([
  "activate_tab",
  "next_tab",
  "previous_tab",
  "duplicate_tab",
  "pin_tab",
  "unpin_tab",
  "mute_tab",
  "unmute_tab",
  "move_tab",
  "detach_tab",
]);
export function eligible(tab) {
  if (
    !Number.isInteger(tab?.id) ||
    tab.id < 0 ||
    tab.incognito ||
    tab.pendingUrl
  )
    return false;
  try {
    const u = new URL(tab.url);
    return (
      ["http:", "https:"].includes(u.protocol) &&
      u.hostname !== "chromewebstore.google.com" &&
      !(
        u.hostname === "chrome.google.com" && u.pathname.startsWith("/webstore")
      )
    );
  } catch {
    return false;
  }
}
export async function inventory() {
  if (!(await enabled())) throw Error("Enable All tabs in Nabu first.");
  const tabs = await chrome.tabs.query({ windowType: "normal" });
  return tabs
    .filter(eligible)
    .sort((a, b) => a.windowId - b.windowId || a.index - b.index)
    .map((t) => ({
      tabId: t.id,
      windowId: t.windowId,
      position: t.index + 1,
      title: (t.title || "").slice(0, 115),
      site: new URL(t.url).host,
      active: t.active,
      pinned: !!t.pinned,
      muted: !!t.mutedInfo?.muted,
      audible: !!t.audible,
    }));
}
export async function targetTab(a) {
  const list = await inventory();
  if (a.op === "list_tabs") {
    const i = a.offset ?? 0;
    return {
      tabs: list.slice(i, i + 90),
      total: list.length,
      nextOffset: i + 90 < list.length ? i + 90 : null,
    };
  }
  if (a.tabId !== undefined) {
    const match = list.find((t) => t.tabId === a.tabId);
    if (!match) throw Error("Tab unavailable. Refresh tabs.");
    return match;
  }
  const [active] = await chrome.tabs.query({
    active: true,
    lastFocusedWindow: true,
  });
  if (!active || active.incognito) throw Error("Choose a regular window.");
  const group = list.filter((t) => t.windowId === active.windowId);
  let match;
  if (a.position && a.op === "activate_tab")
    match = group.find((t) => t.position === a.position);
  else if (a.op === "next_tab")
    match = group.find((t) => t.position > active.index + 1) || group[0];
  else if (a.op === "previous_tab")
    match =
      group.filter((t) => t.position < active.index + 1).at(-1) || group.at(-1);
  else match = group.find((t) => t.tabId === active.id);
  if (!match) throw Error("Choose a regular web tab.");
  return match;
}
export async function changeTab(target, a) {
  const id = target.tabId;
  const current = await chrome.tabs.get(id);
  if (
    !eligible(current) ||
    current.windowId !== target.windowId ||
    new URL(current.url).host !== target.site
  )
    throw Error("Tab changed. Refresh tabs.");
  let tab;
  switch (a.op) {
    case "activate_tab":
    case "next_tab":
    case "previous_tab":
      tab = await chrome.tabs.update(id, { active: true });
      await chrome.windows.update(tab.windowId, { focused: true });
      break;
    case "duplicate_tab":
      tab = await chrome.tabs.duplicate(id);
      break;
    case "mute_tab":
    case "unmute_tab":
      tab = await chrome.tabs.update(id, { muted: a.op === "mute_tab" });
      break;
    case "pin_tab":
    case "unpin_tab":
      tab = await chrome.tabs.update(id, { pinned: a.op === "pin_tab" });
      break;
    case "move_tab": {
      const windowId = a.windowId ?? current.windowId;
      const w = await chrome.windows.get(windowId);
      if (w.incognito || w.type !== "normal")
        throw Error("Choose a regular window.");
      tab = await chrome.tabs.move(id, {
        windowId,
        index: a.position ? a.position - 1 : -1,
      });
      break;
    }
    case "detach_tab":
      await chrome.windows.create({ tabId: id, focused: true });
      tab = await chrome.tabs.get(id);
      break;
    case "close_tab":
      await chrome.tabs.remove(id);
      return { closed: id };
    case "reload":
      await chrome.tabs.reload(id);
      return { reloading: id };
    default:
      throw Error("Unknown tab action");
  }
  return { tabId: tab.id, windowId: tab.windowId, position: tab.index + 1 };
}
