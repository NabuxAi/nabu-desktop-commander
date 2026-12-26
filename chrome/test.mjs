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
