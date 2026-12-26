// Run with Node 22+. Exercises permissions and the worker without a real user profile.
import { strict as assert } from "node:assert";
import { readFile } from "node:fs/promises";
import { createHash } from "node:crypto";
import { run, identify } from "./extension/page.js";
const read = (path) =>
  readFile(new URL("./extension/" + path, import.meta.url));
const manifest = JSON.parse(await read("manifest.json"));
const id = createHash("sha256")
  .update(Buffer.from(manifest.key, "base64"))
  .digest("hex")
  .slice(0, 32)
  .replace(/./g, (c) => String.fromCharCode(97 + parseInt(c, 16)));
assert.equal(id, "lielllmijckbcdpdgmmpblchcfifddkg");
assert.equal(manifest.manifest_version, 3);
assert.deepEqual(manifest.permissions.sort(), [
  "activeTab",
  "nativeMessaging",
  "scripting",
  "storage",
]);
assert(!manifest.host_permissions);
assert.deepEqual(manifest.optional_host_permissions, [
  "http://*/*",
  "https://*/*",
]);
for (const [s, file] of Object.entries(manifest.icons)) {
  const b = await read(file);
  assert.equal(b.readUInt32BE(16), +s);
  assert.equal(b.readUInt32BE(20), +s);
}
const html = String(await read("popup.html"));
assert(!/ on\w+=|<script[^>]*>\s*\w/.test(html));
const event = () => {
  const callbacks = new Set();
  return {
    addListener: (f) => callbacks.add(f),
    removeListener: (f) => callbacks.delete(f),
    emit: async (...args) => Promise.all([...callbacks].map((f) => f(...args))),
  };
};
const state = {},
  responses = [],
  actions = [];
let tab = { id: 4, windowId: 5 },
  doc = "A";
const change = event();
const db = {
  get: async (keys) =>
    Object.fromEntries(
      (Array.isArray(keys) ? keys : [keys]).map((k) => [k, state[k]]),
    ),
  set: async (data) => {
    Object.assign(state, data);
    await change.emit(
      Object.fromEntries(
        Object.entries(data).map(([k, v]) => [k, { newValue: v }]),
      ),
      "session",
    );
  },
  remove: async (keys) => {
    for (const k of keys) delete state[k];
    await change.emit(Object.fromEntries(keys.map((k) => [k, {}])), "session");
  },
};
const port = {
  onMessage: event(),
  onDisconnect: event(),
  postMessage: (r) => responses.push(r),
  disconnect() {
    this.stopped = true;
  },
};
globalThis.chrome = {
  permissions: { contains: async () => false, onRemoved: event() },
  storage: { session: db, onChanged: change },
  action: {
    setBadgeBackgroundColor: async () => {},
    setBadgeText: async () => {},
  },
  windows: { onFocusChanged: event(), WINDOW_ID_NONE: -1 },
  runtime: {
    id,
    getURL: (k) => "chrome-extension://" + id + "/" + k,
    onMessage: event(),
    onInstalled: event(),
    connectNative: (name) => {
      assert.equal(name, "com.nabuxai.pilot");
      return port;
    },
  },
  tabs: {
    query: async () => [tab],
    onRemoved: event(),
    onActivated: event(),
    onUpdated: event(),
    getZoom: async () => 1,
    setZoom: async (_, n) => assert.equal(n, 1.1),
  },
  scripting: {
    executeScript: async ({ target, args: [a] }) => {
      if (a.op === "status")
        return [{ documentId: doc, result: { site: "example.test" } }];
      assert.deepEqual(target.documentIds, [doc]);
      actions.push(a.op);
      return [{ result: { label: "demo", type: "button" } }];
    },
  },
};
const current = await identify();
doc = "B";
await assert.rejects(run(current, { op: "down" }), /changed/);
doc = "A";
tab.incognito = true;
await assert.rejects(identify());
tab.incognito = false;
assert.equal((await run(current, { op: "zoom_in" })).zoom, 110);
await assert.rejects(run(current, { op: "new_tab", text: "javascript:test" }));
await import("./extension/worker.js");
const sender = { id, url: chrome.runtime.getURL("popup.html") };
assert.deepEqual(
  await chrome.runtime.onMessage.emit(
    { op: "connect" },
    { id, url: "https://example.test/" },
    () => assert.fail(),
  ),
  [false],
);
const send = (msg) =>
  new Promise((resolve) => chrome.runtime.onMessage.emit(msg, sender, resolve));
assert((await send({ op: "connect" })).ok);
assert.deepEqual(responses.pop(), { hello: 1 });
await port.onMessage.emit({ ready: true });
assert(state.link.ready);
await port.onMessage.emit({ id: "b".repeat(32), args: { op: "down" } });
assert(responses.pop().ok);
for (const approve of [false, true]) {
  const request = {
    id: (approve ? "f" : "c").repeat(32),
    args: { op: "click", ref: "a".repeat(16) },
  };
  await port.onMessage.emit(request);
  assert.equal(state.review.id, request.id);
  assert.equal(actions.at(-1), "preview");
  assert((await send({ op: "decision", id: request.id, approve })).ok);
  assert.equal(responses.pop().ok, approve);
  assert.equal(actions.at(-1), approve ? "click" : "preview");
}
await chrome.tabs.onActivated.emit({ tabId: 7 });
assert.equal(state.link, undefined);
assert(port.stopped);
console.log("Chrome package, scope, review, disconnect OK");

const tabs = [
  {
    id: 11,
    windowId: 5,
    index: 0,
    url: "https://demo.test/one?private=test",
    title: "Page 1",
    active: true,
  },
  {
    id: 12,
    windowId: 5,
    index: 1,
    url: "https://demo.test/two",
    title: "Page 2",
  },
  {
    id: 13,
    windowId: 7,
    index: 0,
    url: "https://demo.test/three",
    title: "Page 3",
    active: true,
  },
  {
    id: 14,
    windowId: 7,
    index: 1,
    url: "https://demo.test/four",
    title: "Page 4",
  },
  {
    id: 15,
    windowId: 5,
    index: 2,
    url: "chrome://settings/",
    title: "Settings",
  },
  {
    id: 16,
    windowId: 9,
    index: 0,
    url: "https://demo.test",
    incognito: true,
    title: "Private",
  },
  {
    id: 17,
    windowId: 5,
    index: 3,
    url: "https://chromewebstore.google.com/",
    title: "Store",
  },
];
let foreground = 5;
const getTab = (id) => tabs.find((t) => t.id === id);
const docs = new Map(tabs.map((t) => [t.id, "doc" + t.id]));
const events = [];
Object.assign(chrome.tabs, {
  query: async (q) =>
    q.active ? tabs.filter((t) => t.active && t.windowId === foreground) : tabs,
  get: async (id) => getTab(id),
  update: async (id, change) => {
    const tab = getTab(id);
    if (change.active) {
      tabs
        .filter((t) => t.windowId === tab.windowId)
        .forEach((t) => (t.active = false));
      await chrome.tabs.onActivated.emit({ tabId: id });
    }
    return Object.assign(tab, change);
  },
  move: async (id, { windowId, index }) =>
    Object.assign(getTab(id), { windowId, index }),
  duplicate: async (id) => ({ ...getTab(id), id: 22 }),
  remove: async (id) => events.push([id, "remove"]),
});
chrome.windows.update = async (id) => {
  foreground = id;
  await chrome.windows.onFocusChanged.emit(id);
};
chrome.windows.get = async (id) => ({ type: "normal", incognito: id === 9 });
chrome.scripting.executeScript = async ({ target, args: [a] }) => {
  const id = target.tabId;
  if (a.op === "status")
    return [{ documentId: docs.get(id), result: { site: "demo.test" } }];
  assert.deepEqual(target.documentIds, [docs.get(id)]);
  events.push([id, a.op]);
  return [{ result: { type: "button", label: getTab(id).title } }];
};
assert(!(await send({ op: "connect", multi: true })).ok);
chrome.permissions.contains = async () => true;
port.onMessage = event();
port.onDisconnect = event();
assert((await send({ op: "connect", multi: true })).ok);
responses.pop();
await port.onMessage.emit({ ready: true });
assert(state.link.multi);
let seq = 100;
async function ask(args) {
  const id = (seq++).toString(16).padStart(32, "0");
  await port.onMessage.emit({ id, args });
  if (state.review?.id === id) return id;
  const r = responses.pop();
  assert.equal(r.id, id);
  return r;
}
async function approve(id) {
  assert((await send({ op: "decision", id, approve: true })).ok);
  return responses.pop();
}
const all = await ask({ op: "list_tabs" });
assert.equal(all.data.total, 4);
assert(!JSON.stringify(all).includes("private=test"));
assert.equal(
  (await ask({ op: "list_tabs", offset: 3 })).data.tabs[0].tabId,
  14,
);
for (const tabId of [15, 16, 17, 99])
  assert.equal((await ask({ op: "snapshot", tabId })).ok, false);
assert.equal((await ask({ op: "down", tabId: 14 })).data.tabId, 14);
assert.deepEqual(events.at(-1), [14, "down"]);
assert.equal(foreground, 5);
assert.equal((await ask({ op: "activate_tab", position: 2 })).data.tabId, 12);
assert.equal((await ask({ op: "next_tab" })).data.tabId, 11);
assert.equal((await ask({ op: "previous_tab" })).data.tabId, 12);
assert.equal((await ask({ op: "activate_tab", tabId: 13 })).data.tabId, 13);
assert.equal(foreground, 7);
assert((await ask({ op: "mute_tab", tabId: 12 })).ok);
assert(getTab(12).muted);
assert((await ask({ op: "pin_tab", tabId: 14 })).ok);
assert(getTab(14).pinned);
const click = await ask({ op: "click", tabId: 11, ref: "f".repeat(16) });
assert.equal(state.review.destination.tabId, 11);
await chrome.tabs.onActivated.emit({ tabId: 14 });
assert((await approve(click)).ok);
assert.deepEqual(events.at(-1), [11, "click"]);
const stale = await ask({
  op: "fill",
  tabId: 12,
  ref: "f".repeat(16),
  text: "Muscat",
});
docs.set(12, "new");
await chrome.tabs.onUpdated.emit(12, { status: "loading" });
assert.equal((await approve(stale)).ok, false);
assert(!events.some((v) => v[1] === "fill"));
const move = await ask({ op: "move_tab", tabId: 12, windowId: 7, position: 2 });
assert((await approve(move)).ok);
assert.equal(getTab(12).windowId, 7);
assert(
  !(await approve(await ask({ op: "move_tab", tabId: 12, windowId: 9 }))).ok,
);
assert((await approve(await ask({ op: "duplicate_tab", tabId: 14 }))).ok);
assert((await approve(await ask({ op: "close_tab", tabId: 12 }))).ok);
assert.deepEqual(events.at(-1), [12, "remove"]);
assert(state.link.ready);
chrome.permissions.contains = async () => false;
await chrome.permissions.onRemoved.emit({});
assert(!state.link);
console.log(
  "PASS multi-window, background actions, switching, destination checks, stale review, private and restricted exclusions, permission revocation",
);
