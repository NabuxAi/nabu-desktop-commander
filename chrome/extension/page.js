import { eligible } from "./tabs.js";
// Runs in Chrome's isolated world in one top-level document. Never evaluate page text.
export async function pageAction(a) {
  if (!/^https?:$/.test(location.protocol))
    throw Error("Choose an ordinary web page.");
  const key = "__nabuPilot08";
  const state = (globalThis[key] ||= { refs: new Map(), marks: [] });
  const short = (s, n = 100) =>
    String(s || "")
      .replace(/\s+/g, " ")
      .trim()
      .slice(0, n);
  const describe = (el) =>
    short(
      el.getAttribute("aria-label") ||
        el.labels?.[0]?.innerText ||
        el.getAttribute("placeholder") ||
        el.getAttribute("title") ||
        (el.matches("input,textarea,select") ? "" : el.innerText),
    );
  const blocked = (el) =>
    el.closest(
      '[inert],[hidden],[aria-hidden="true"],[aria-disabled="true"],[contenteditable]:not([contenteditable="false"]),[data-private]',
    ) ||
    el.matches(
      ':disabled,input[type="hidden"],input[type="file"],input[type="password"]',
    ) ||
    /password|passcode|otp|secret|token|credit.?card|card.?number|cc-|one-time|cvv|cvc|رمز|گذرواژه|کد تأیید/i.test(
      [el.name, el.id, el.autocomplete, describe(el)].join(" "),
    );
  const visible = (el) => {
    const box = el.getBoundingClientRect(),
      style = getComputedStyle(el);
    return (
      el.isConnected &&
      box.width > 1 &&
      box.height > 1 &&
      style.visibility === "visible" &&
      style.display !== "none" &&
      Number(style.opacity) > 0 &&
      box.bottom > 0 &&
      box.top < innerHeight &&
      box.right > 0 &&
      box.left < innerWidth
    );
  };
  const clear = () => {
    for (const m of state.marks) m.remove();
    state.marks = [];
  };
  const outline = (el) => {
    clear();
    const r = el.getBoundingClientRect(),
      marker = document.createElement("div");
    marker.setAttribute("aria-hidden", "true");
    Object.assign(marker.style, {
      position: "fixed",
      left: r.left - 3 + "px",
      top: r.top - 3 + "px",
      width: r.width + 6 + "px",
      height: r.height + 6 + "px",
      pointerEvents: "none",
      boxSizing: "border-box",
      borderRadius: "8px",
      border: "3px solid #8463ff",
      boxShadow: "0 0 0 2px white,0 0 18px #6234de77",
      zIndex: "2147483647",
    });
    state.marks = [marker];
    document.documentElement.append(marker);
    setTimeout(() => marker.remove(), 5000);
  };
  if (a.op === "status")
    return {
      site: location.host || location.hostname,
      origin: location.origin,
    };
  if (a.op === "clear") {
    clear();
    return { cleared: true };
  }
  if (["top", "bottom", "up", "down"].includes(a.op)) {
    clear();
    const end = document.scrollingElement?.scrollHeight || 0,
      dy = Math.round(innerHeight * 0.79);
    const y = { top: 0, bottom: end, up: scrollY - dy, down: scrollY + dy }[
      a.op
    ];
    window.scrollTo({ left: scrollX, top: y, behavior: "instant" });
    return { y: Math.round(scrollY) };
  }
  if (a.op === "find") {
    if (!a.text?.trim()) throw Error("Enter a phrase.");
    const found = window.find(a.text, false, false, true, false, false, false);
    if (!found) throw Error("No text match.");
    return { found };
  }
  if (a.op === "snapshot") {
    const walk = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
    const text = [];
    let total = 0,
      scanned = 0;
    for (
      let n = walk.nextNode();
      n && scanned++ < 4500 && total < 3500;
      n = walk.nextNode()
    ) {
      const el = n.parentElement;
      if (
        !el ||
        el.closest(
          "form,input,textarea,select,script,noscript,style,code,pre,[contenteditable],[data-private]",
        ) ||
        !visible(el) ||
        blocked(el)
      )
        continue;
      const range = document.createRange();
      range.selectNodeContents(n);
      const r = range.getBoundingClientRect();
      if (r.bottom <= 0 || r.top >= innerHeight || !r.width || !r.height)
        continue;
      const s = short(n.nodeValue, 380);
      if (!s || /password|token|otp|secret|رمز|گذرواژه/i.test(s)) continue;
      text.push(s);
      total += s.length;
    }
    return { site: location.hostname, text: text.join("\n").slice(0, 3500) };
  }
  if (a.op === "controls") {
    state.refs.clear();
    const items = [];
    let scanned = 0;
    for (const el of document.querySelectorAll(
      'a[href],button,input,textarea,select,[role="button"],[role="link"],[role="checkbox"]',
    )) {
      if (++scanned > 2400 || items.length >= 64) break;
      if (!visible(el) || blocked(el)) continue;
      if (
        el.matches("a") &&
        (!/^https?:$/.test(el.protocol) || el.hasAttribute("download"))
      )
        continue;
      const label = describe(el);
      const type = el.matches(
        'textarea,input[type="text"],input[type="search"],input:not([type])',
      )
        ? "text"
        : el.matches("select")
          ? "select"
          : el.matches("a")
            ? "link"
            : "button";
      if (!label && type === "button") continue;
      const ref = Array.from(crypto.getRandomValues(new Uint8Array(8)), (n) =>
        n.toString(16).padStart(2, "0"),
      ).join("");
      state.refs.set(ref, {
        el,
        label,
        type,
        until: Date.now() + 120000,
        href: el.href,
      });
      const item = { ref, label, type };
      if (type === "select")
        item.options = Array.from(el.options)
          .filter((o) => !o.disabled)
          .slice(0, 20)
          .map((o) => short(o.text));
      items.push(item);
    }
    return { items };
  }
  const rec = state.refs.get(a.ref);
  if (
    !rec ||
    rec.until < Date.now() ||
    !visible(rec.el) ||
    blocked(rec.el) ||
    describe(rec.el) !== rec.label ||
    rec.href !== rec.el.href
  )
    throw Error("Target changed. Refresh the list.");
  const { el, label, type } = rec;
  if (a.op === "mark") {
    outline(el);
    return { label };
  }
  if (a.op === "preview") return { label, type };
  const r = el.getBoundingClientRect(),
    top = document.elementFromPoint(
      (Math.max(0, r.left) + Math.min(innerWidth, r.right)) / 2,
      (Math.max(0, r.top) + Math.min(innerHeight, r.bottom)) / 2,
    );
  if (!top || !el.contains(top)) throw Error("Target is covered.");
  if (a.op === "focus") {
    el.focus();
    return { label };
  }
  if (a.op === "click" && (type === "button" || type === "link")) {
    state.refs.delete(a.ref);
    el.click();
    return { requested: true, label };
  }
  if (
    typeof a.text !== "string" ||
    !a.text.length ||
    a.text.length > 500 ||
    /[\u0000-\u001f]/.test(a.text)
  )
    throw Error("Check the text.");
  if (
    a.op === "fill" &&
    type === "text" &&
    !el.readOnly &&
    el.matches(
      'textarea,input[type="text"],input[type="search"],input:not([type])',
    )
  ) {
    const proto = el.matches("textarea")
      ? HTMLTextAreaElement.prototype
      : HTMLInputElement.prototype;
    Object.getOwnPropertyDescriptor(proto, "value").set.call(el, a.text);
  } else if (a.op === "select" && type === "select") {
    const choices = Array.from(el.options).filter(
      (o) => !o.disabled && short(o.text) === a.text,
    );
    if (choices.length !== 1) throw Error("Choose a unique option.");
    el.value = choices[0].value;
  } else throw Error("Action unavailable for this control.");
  state.refs.delete(a.ref);
  for (const name of ["input", "change"])
    el.dispatchEvent(new Event(name, { bubbles: true }));
  return { changed: true, label };
}

export async function identify(tabId) {
  const [tab] =
    tabId !== undefined
      ? [await chrome.tabs.get(tabId)]
      : await chrome.tabs.query({
          active: true,
          lastFocusedWindow: true,
        });
  if (!tab?.id || tab.incognito || (tabId !== undefined && !eligible(tab)))
    throw Error("Choose a regular tab.");
  const [hit] = await chrome.scripting.executeScript({
    target: { tabId: tab.id },
    func: pageAction,
    args: [{ op: "status" }],
  });
  if (!hit?.result?.site || !hit.documentId)
    throw Error("Open a regular website.");
  return {
    tabId: tab.id,
    windowId: tab.windowId,
    documentId: hit.documentId,
    site: hit.result.site,
    targeted: tabId !== undefined,
  };
}

export async function run(scope, a) {
  const current = await identify(scope.targeted ? scope.tabId : undefined);
  if (
    current.tabId !== scope.tabId ||
    current.documentId !== scope.documentId ||
    current.windowId !== scope.windowId
  )
    throw Error("Tab changed. Reconnect.");
  if (a.op === "back" || a.op === "forward" || a.op === "reload") {
    if (a.op === "back") await chrome.tabs.goBack(scope.tabId);
    else if (a.op === "forward") await chrome.tabs.goForward(scope.tabId);
    else await chrome.tabs.reload(scope.tabId);
    return { requested: true };
  }
  if (a.op === "new_tab") {
    const url = new URL(a.text);
    if (url.protocol !== "https:" || url.username || url.password)
      throw Error("Use an HTTPS URL.");
    await chrome.tabs.create({ url: url.href, windowId: scope.windowId });
    return { requested: true };
  }
  if (a.op === "close_tab") {
    await chrome.tabs.remove(scope.tabId);
    return { requested: true };
  }
  if (["zoom_in", "zoom_out", "reset_zoom"].includes(a.op)) {
    const v = await chrome.tabs.getZoom(scope.tabId);
    const factor =
      a.op === "reset_zoom"
        ? 1
        : Math.min(3, Math.max(0.5, v + (a.op === "zoom_in" ? 0.1 : -0.1)));
    await chrome.tabs.setZoom(scope.tabId, factor);
    return { zoom: Math.round(factor * 100) };
  }
  const [hit] = await chrome.scripting.executeScript({
    target: { tabId: scope.tabId, documentIds: [scope.documentId] },
    func: pageAction,
    args: [a],
  });
  if (!hit?.result) throw Error("Refresh the list and retry.");
  return hit.result;
}
