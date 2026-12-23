// Opens the real workspace page in a headless Chromium against a stub gateway on this computer.
//   node tests/dashboard-surface-browser.mjs [--shots DIR] [--only TEXT]
//   ... --gateway URL    the page of the real gateway at URL; only TestJointDashboard starts it this way
// Needs Node 22 or newer and nothing else. CHROME_PATH names a browser; without any browser the test
// says "skipped" and ends with 0. No request leaves the computer: every other host name fails.
import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { existsSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync, writeFileSync } from 'node:fs';
import { createServer } from 'node:http';
import { homedir, tmpdir } from 'node:os';
import { join } from 'node:path';

const option = name => { const i = process.argv.indexOf(name); return i < 0 ? '' : process.argv[i + 1] || ''; };
const shots = option('--shots'), only = option('--only'), gateway = option('--gateway');
const source = file => readFileSync(new URL('../src/' + file, import.meta.url), 'utf8');
const pause = ms => new Promise(done => setTimeout(done, ms));

function findBrowser() {
  if (process.env.CHROME_PATH) return process.env.CHROME_PATH;
  const found = [], home = homedir();
  for (const root of [join(process.env.LOCALAPPDATA || join(home, 'AppData/Local'), 'ms-playwright'), join(home, '.cache/ms-playwright'), join(home, 'Library/Caches/ms-playwright')]) {
    if (!existsSync(root)) continue;
    for (const version of readdirSync(root).filter(name => /^chromium-\d+$/.test(name)).sort().reverse())
      for (const file of ['chrome-win64/chrome.exe', 'chrome-win/chrome.exe', 'chrome-linux64/chrome', 'chrome-linux/chrome', 'chrome-mac/Chromium.app/Contents/MacOS/Chromium'])
        found.push(join(root, version, file));
  }
  for (const root of [process.env.ProgramFiles, process.env['ProgramFiles(x86)']].filter(Boolean))
    found.push(join(root, 'Google/Chrome/Application/chrome.exe'), join(root, 'Microsoft/Edge/Application/msedge.exe'));
  found.push('/usr/bin/google-chrome', '/usr/bin/chromium', '/usr/bin/chromium-browser', '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome');
  return found.find(existsSync);
}

// ---- the stub gateway: answers in the shapes of src/mcp_tokens_http.go and src/control_workspace.go ----
const go = source('web_pages.go'), html = source('dashboard.html');
const constant = name => go.match(new RegExp(`const ${name} = "([^"]+)"`))[1];
const csp = constant('cspDashboard'), permissions = constant('permDashboard');
// Draws a plain desktop of a real size; the browser of the test makes the JPEG.
let JPEG;
const DESKTOP = `(()=>{const c=document.createElement('canvas'),g=c.getContext('2d'),box=(x,y,w,h,f)=>{g.fillStyle=f;g.fillRect(x,y,w,h)};c.width=1280;c.height=800;
  box(0,0,1280,800,'#2b5d8a');box(0,760,1280,40,'#16202c');box(180,90,820,560,'#f6f7f9');box(180,90,820,40,'#dfe5ec');g.font='18px sans-serif';g.fillStyle='#222';g.fillText('Invoices',200,116);
  for(let i=0;i<9;i++){box(200,150+i*50,780,1,'#d5dae0');g.fillStyle='#333';g.fillText('2026-'+String(i+1).padStart(2,'0')+'-14 scan.pdf',240,182+i*50);box(206,166+i*50,20,20,'#c2413a')}return c.toDataURL('image/jpeg',.7).split(',')[1]})()`;
const OLD = 'This device has not reported that it can hold control sessions.';

function newWorld(change = {}) {
  const ask = { mode: 'ask', caps: ['screenshot', 'mouse', 'keyboard'], reason: '' };
  const world = {
    account: 'A', enabled: true, failSwitch: false, labels: { A: 'Work account', B: 'حساب شخصی' },
    control: 'on', vision: true, stt: true, tokensOn: true, max: 15, usage: { day: '2026-12-23', sessions: 1, seconds: 300, tasks: 2 },
    devices: [{ id: 'pc', name: 'Office PC', os: 'windows', online: true, ...ask }], jobs: [], sessions: [], tasks: {}, tokens: [],
    frame: JPEG, refuse: {}, log: [], bad: [], waiting: new Set(), ...change,
  };
  world.touch = () => { for (const wake of world.waiting) wake(); world.waiting.clear(); };
  world.until = async (test, seconds) => {
    const end = Date.now() + seconds * 1000;
    while (!test() && Date.now() < end) await new Promise(done => { world.waiting.add(done); setTimeout(done, Math.max(1, end - Date.now())); });
  };
  world.open = (device, extra = {}) => {
    const now = new Date().toISOString();
    const s = { id: 'ses' + (world.sessions.length + 1), device_id: device, status: 'pending_consent', reason: '', mode: 'ask', seconds_left: 0, steps: 0, client: 'workspace', requested: now, granted: null, ended: null, ...extra };
    world.sessions.unshift(s); world.touch();
    return s;
  };
  world.approve = (s, seconds = 900) => { Object.assign(s, { status: 'active', granted: new Date().toISOString(), seconds_left: seconds, until: Date.now() + seconds * 1000 }); world.touch(); };
  world.end = (s, reason) => { Object.assign(s, { status: 'ended', reason, seconds_left: 0, ended: new Date().toISOString() }); world.touch(); };
  world.progress = (id, change) => { Object.assign(world.tasks[id], change); const job = world.jobs.find(j => j.id === id); if (job) job.status = ['queued', 'running'].includes(world.tasks[id].status) ? world.tasks[id].status : 'completed'; world.touch(); };
  world.view = s => ({ ...s, until: undefined, seconds_left: s.status === 'active' ? Math.round((s.until - Date.now()) / 1000) : 0 });
  return world;
}

async function workspace(world, method, path, query, body, headers) {
  const last = path.split('/').pop(), parts = path.split('/');
  if (path === 'devices') return [200, world.devices.map(d => ({ device: { id: d.id, name: d.name, os: d.os, arch: 'amd64', last_seen: '2026-12-23T10:00:00Z', desktop_actions: ['open_url', 'search_web', 'open_app'], desktop_apps: ['Chrome'] }, online: d.online }))];
  if (path === 'jobs' && method === 'GET') return [200, world.jobs];
  if (path === 'jobs') { const job = { id: 'job' + (world.jobs.length + 1), status: 'queued', created: new Date().toISOString(), ...JSON.parse(body) }; world.jobs.unshift(job); return [201, job]; }
  if (parts[0] === 'jobs') return [200, world.jobs.find(j => j.id === parts[1])];
  if (path === 'usage') return [200, { used: 12, limit: 10000, month: '2026-12' }];
  if (path === 'billing') return [200, { used: 12, limit: 10000, month: '2026-12', pro: false, payment: 'NONE', billing_available: true }];
  if (path === 'mcp/status') return [200, { connect: { endpoint: 'https://link.nabuxai.com/mcp', protocol_versions: ['2025-06-18'], oauth_client_ids: ['nabu-commander-chatgpt'], tokens_enabled: world.tokensOn, token_limit: 10, control_available: world.control === 'on', task_available: world.vision, stt_available: world.stt, public_mode: true, version: 'test' } }];
  if (parts[0] === 'tokens') {
    if (!world.tokensOn) return [404, { error: 'not found' }];
    if (method === 'GET') return [200, { tokens: world.tokens, limit: 10, enabled: true, control_available: world.control === 'on' }];
    if (method === 'DELETE') { const t = world.tokens.find(x => x.id === parts[1]); if (!t) return [404, { error: 'token not found' }]; Object.assign(t, { status: 'revoked', revoked: new Date().toISOString() }); return [200, { revoked: true }]; }
    if (world.refuse.token) return world.refuse.token;
    const q = JSON.parse(body), id = 'test' + String(world.tokens.length + 1).padStart(8, '0');
    const t = { id, prefix: 'nbc_' + id, label: q.label, scopes: ['commander:read', ...q.scopes].sort(), created: new Date().toISOString(), expires: q.expires_in_days ? new Date(Date.now() + q.expires_in_days * 864e5).toISOString() : null, last_used: null, last_agent: '', revoked: null, status: 'active' };
    world.tokens.unshift(t);
    return [201, { ...t, token: `nbc_${id}_stub-value-of-this-test` }];
  }
  if (path === 'transcribe') return world.refuse.transcribe || [200, { text: 'open the invoices folder', language: 'en' }];
  if (parts[0] === 'control') {
    if (world.control === 'fail') return [502, { error: 'bad gateway' }];
    if (world.control === 'off') return [404, { error: 'control disabled' }];
    if (path === 'control') return [200, { enabled: true, vision: world.vision, stt: world.stt, max_minutes: world.max, plan: 'free', usage: world.usage, devices: world.devices.map(d => { const s = world.sessions.find(x => x.device_id === d.id && x.status !== 'ended'); return { ...d, displays: [], session: s ? world.view(s) : null }; }) }];
    if (path === 'control/sessions' && method === 'GET') return [200, { sessions: world.sessions.map(world.view) }];
    if (path === 'control/sessions') { if (world.refuse.session) return world.refuse.session; return [201, world.view(world.open(JSON.parse(body).device_id))]; }
    if (parts[1] === 'sessions') {
      const s = world.sessions.find(x => x.id === parts[2]);
      if (!s) return [404, { error: 'session not found', code: 'not_found' }];
      if (last === 'stop') { if (world.refuse.stop) return world.refuse.stop; if (s.status !== 'ended') world.end(s, 'stopped_by_owner'); return [200, world.view(s)]; }
      const was = s.status;
      if (was !== 'ended') await world.until(() => s.status !== was, Number(query.get('wait')) || 0);
      return [200, world.view(s)];
    }
    if (path === 'control/tasks') {
      if (world.refuse.task) return world.refuse.task;
      const q = JSON.parse(body), s = world.sessions.find(x => x.device_id === q.device_id && x.status !== 'ended') || world.open(q.device_id), id = 'task' + (Object.keys(world.tasks).length + 1);
      world.tasks[id] = { task_id: id, status: 'queued', step: 0, max_steps: q.max_steps || 25, action: '', detail: '', tier: '', frame_seq: 0, summary: '', code: '', seconds: 0 };
      world.jobs.unshift({ id, device_id: q.device_id, operation: 'control_task', status: 'queued', created: new Date().toISOString(), path: JSON.stringify({ session: s.id, goal: q.goal }) });
      return [201, { task_id: id, session_id: s.id, status: 'queued' }];
    }
    const task = world.tasks[parts[2]];
    if (!task) return [404, { error: 'task not found', code: 'not_found' }];
    if (last === 'frame') return [200, world.frame, 'image/jpeg'];
    if (last === 'cancel') { world.progress(parts[2], { status: 'stopped', code: 'stopped' }); return [200, task]; }
    const was = JSON.stringify(task), after = Number(query.get('after') ?? task.frame_seq);
    if (['queued', 'running'].includes(task.status)) await world.until(() => JSON.stringify(task) !== was || task.frame_seq > after, Number(query.get('wait')) || 0);
    return [200, task];
  }
  return [200, {}];
}

function serve() {
  const site = { world: newWorld() };
  site.server = createServer((request, response) => {
    const chunks = [];
    request.on('data', part => chunks.push(part));
    request.on('end', async () => {
      const url = new URL(request.url, 'http://stub'), body = Buffer.concat(chunks), world = site.world;
      const answer = (status, data, type) => {
        response.writeHead(status, { 'Content-Type': type || 'application/json', 'Cache-Control': 'no-store' });
        response.end(data === undefined ? undefined : type ? data : JSON.stringify(data));
      };
      try {
        if (gateway) { // a signed-in owner whose browser is at the public address
          const { host, connection, 'content-length': size, ...headers } = request.headers;
          if (headers.origin) headers.origin = 'https://link.nabuxai.com';
          const r = await fetch(gateway + request.url, { method: request.method, headers: { ...headers, cookie: '__Host-nabu-session=session-alice' }, body: body.length ? body : undefined, redirect: 'manual' });
          const { 'content-encoding': packed, 'transfer-encoding': chunked, 'content-length': length, ...kept } = Object.fromEntries(r.headers);
          response.writeHead(r.status, kept);
          return response.end(Buffer.from(await r.arrayBuffer()));
        }
        if (url.pathname === '/connect' || url.pathname === '/') {
          response.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8', 'Content-Security-Policy': csp, 'Permissions-Policy': permissions, 'X-Content-Type-Options': 'nosniff' });
          response.end(url.pathname === '/' ? html : html.replace('<html lang="en">', '<html lang="en" data-interface="cloud">'));
          return;
        }
        if (url.pathname === '/auth/nabu/status') return answer(200, { enabled: world.enabled, authenticated: Boolean(world.account), active_account: world.account, accounts: world.account ? Object.entries(world.labels).map(([id, label]) => ({ id, label })) : [] });
        if (url.pathname === '/auth/nabu/switch') { if (world.failSwitch) return answer(403, {}); world.account = JSON.parse(body).account; return answer(200, {}); }
        if (url.pathname === '/auth/nabu/logout') { world.account = ''; return answer(200, {}); }
        if (url.pathname.startsWith('/v1/workspace/')) {
          world.log.push({ method: request.method, path: url.pathname.slice(14), type: request.headers['content-type'], size: body.length, body: body.length < 5000 ? body.toString() : '' });
          const account = request.headers['x-nabu-account'];
          if (!(account in world.labels)) world.bad.push(url.pathname);
          if (!world.account) return answer(401, { error: 'sign in to NabuAuth' });
          if (account !== world.account) return answer(409, { error: 'active account changed; reload workspace' });
          return answer(...await workspace(world, request.method, url.pathname.slice(14), url.searchParams, body, request.headers));
        }
        if (url.pathname.startsWith('/v1/')) {
          world.log.push({ method: request.method, path: url.pathname.slice(4) });
          if (request.headers.authorization !== 'Bearer operator-of-this-test') return answer(401, { error: 'unauthorized' });
          if (url.pathname === '/v1/mcp/status') return answer(200, { pilot_configured: false, configured: true, auth: 'static', oauth: false, protocol: '2025-06-18', tools: [{ name: 'device_status', description: 'Lists devices.' }] });
          return answer(...await workspace(world, request.method, url.pathname.slice(4), url.searchParams, body, request.headers));
        }
        answer(404, { error: 'not found' });
      } catch (error) { world.bad.push(url.pathname + ' ' + error.message); if (!response.headersSent) answer(500, { error: 'stub' }); }
    });
  });
  return new Promise(done => site.server.listen(0, '127.0.0.1', () => { site.origin = `http://127.0.0.1:${site.server.address().port}`; done(site); }));
}

// ---- a very small DevTools client ----
async function launch(file) {
  const profile = mkdtempSync(join(tmpdir(), 'nabu-page-'));
  const child = spawn(file, ['--headless=new', '--remote-debugging-port=0', '--user-data-dir=' + profile, '--no-first-run', '--no-default-browser-check', '--disable-background-networking', '--disable-component-update', '--disable-sync', '--disable-extensions', '--mute-audio', '--use-fake-device-for-media-stream', '--use-fake-ui-for-media-stream', '--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1', ...(process.platform === 'linux' ? ['--no-sandbox'] : []), 'about:blank'], { stdio: ['ignore', 'ignore', 'pipe'] });
  const address = await new Promise((done, fail) => {
    let text = '';
    child.stderr.on('data', part => { text += part; const m = text.match(/DevTools listening on (ws:\S+)/); if (m) done(m[1]); });
    child.on('exit', () => fail(Error('the browser ended: ' + text.slice(-400))));
    setTimeout(() => fail(Error('the browser did not start')), 60000).unref();
  });
  const socket = new WebSocket(address), calls = new Map(), listeners = new Map();
  await new Promise((done, fail) => { socket.onopen = done; socket.onerror = fail; });
  let count = 0;
  socket.onmessage = event => {
    const m = JSON.parse(event.data);
    if (m.id) { const call = calls.get(m.id); calls.delete(m.id); if (m.error) call.fail(Error(call.method + ': ' + m.error.message)); else call.done(m.result); } else listeners.get(m.sessionId)?.(m.method, m.params);
  };
  const send = (method, params = {}, sessionId) => new Promise((done, fail) => { const id = ++count; calls.set(id, { done, fail, method }); socket.send(JSON.stringify({ id, method, params, sessionId })); });
  return {
    send, listeners, contexts: new Set(),
    async close() {
      const gone = new Promise(done => child.on('exit', done));
      send('Browser.close').catch(() => {});
      await Promise.race([gone, pause(5000)]);
      if (child.exitCode === null) child.kill();
      for (let i = 0; i < 10; i++) try { rmSync(profile, { recursive: true, force: true }); break; } catch { await pause(300); }
    },
  };
}

async function openPage(browser, site, { width = 1280, height = 900, lang = 'en', theme = 'dark', before = '', path = '/connect', calm = true } = {}) {
  const { browserContextId } = await browser.send('Target.createBrowserContext');
  browser.contexts.add(browserContextId);
  const { targetId } = await browser.send('Target.createTarget', { url: 'about:blank', browserContextId });
  const { sessionId } = await browser.send('Target.attachToTarget', { targetId, flatten: true });
  const cdp = (method, params) => browser.send(method, params, sessionId);
  const page = { errors: [], console: [], requests: [], dialogs: [], width, height, cdp };
  browser.listeners.set(sessionId, (method, p) => {
    if (method === 'Runtime.exceptionThrown') page.errors.push(p.exceptionDetails.exception?.description || p.exceptionDetails.text);
    if (method === 'Runtime.consoleAPICalled') page.console.push(p.args.map(a => a.value ?? a.description).join(' '));
    if (method === 'Log.entryAdded') { page.console.push(p.entry.text); if (/Content Security Policy|Permissions policy/i.test(p.entry.text)) page.errors.push(p.entry.text); }
    if (method === 'Network.requestWillBeSent') page.requests.push(p.request.url);
    if (method === 'Page.javascriptDialogOpening') { page.dialogs.push(p.message); cdp('Page.handleJavaScriptDialog', { accept: true, promptText: 'x' }); }
  });
  // The page may write to the clipboard but never read it, so the test listens to what is written.
  before += `;if(navigator.clipboard){const write=navigator.clipboard.writeText.bind(navigator.clipboard);navigator.clipboard.writeText=text=>write(text).then(()=>{window.copied=text})}`;
  for (const domain of ['Page', 'Runtime', 'Log', 'Network']) await cdp(domain + '.enable');
  await browser.send('Browser.grantPermissions', { origin: site.origin, browserContextId, permissions: ['clipboardReadWrite', 'clipboardSanitizedWrite', 'audioCapture'] });
  page.size = async (w, h = height) => { page.width = w; await cdp('Emulation.setDeviceMetricsOverride', { width: w, height: h, deviceScaleFactor: 1, mobile: false }); };
  await page.size(width);
  if (calm) await cdp('Emulation.setEmulatedMedia', { features: [{ name: 'prefers-reduced-motion', value: 'reduce' }] });
  await cdp('Page.addScriptToEvaluateOnNewDocument', { source: `try{if(!localStorage.getItem('nabu.lang')){localStorage.setItem('nabu.lang',${JSON.stringify(lang)});${theme === 'light' ? "localStorage.setItem('nabu.theme','light')" : ''}}}catch{}\n${before}` });
  page.run = async text => {
    const r = await cdp('Runtime.evaluate', { expression: text, awaitPromise: true, returnByValue: true, userGesture: true });
    if (r.exceptionDetails) throw Error(text + ': ' + (r.exceptionDetails.exception?.description || r.exceptionDetails.text));
    return r.result.value;
  };
  page.wait = async (text, what = text) => {
    for (let i = 0; i < 160; i++) { if (await page.run(`Boolean(${text})`).catch(() => false)) return; await pause(75); }
    if (shots) await page.shot('failed').catch(() => {});
    throw Error('never happened: ' + what);
  };
  page.text = selector => page.run(`(document.querySelector(${JSON.stringify(selector)})||{}).textContent`);
  page.says = (selector, words) => page.wait(`(document.querySelector(${JSON.stringify(selector)})?.textContent||'').includes(${JSON.stringify(words)})`, `${selector} says "${words}"`);
  page.seen = selector => page.run(`(e=>Boolean(e)&&e.checkVisibility()&&e.getClientRects().length>0)(document.querySelector(${JSON.stringify(selector)}))`);
  page.shows = selector => page.wait(`(e=>Boolean(e)&&e.checkVisibility()&&e.getClientRects().length>0)(document.querySelector(${JSON.stringify(selector)}))`, selector + ' is visible');
  page.hides = selector => page.wait(`!(e=>Boolean(e)&&e.checkVisibility()&&e.getClientRects().length>0)(document.querySelector(${JSON.stringify(selector)}))`, selector + ' is hidden');
  // A real click: the middle of the element must be reachable by a mouse.
  page.click = async selector => {
    await page.shows(selector);
    const at = await page.run(`(async e=>{e.scrollIntoView({block:'center',inline:'center',behavior:'instant'});await new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)));const b=e.getBoundingClientRect(),x=b.x+b.width/2,y=b.y+b.height/2,top=document.elementFromPoint(x,y);return {x,y,ok:Boolean(top)&&(e.contains(top)||top.contains(e)),disabled:e.disabled===true,top:top?.outerHTML.slice(0,120)}})(document.querySelector(${JSON.stringify(selector)}))`);
    assert.ok(at.ok && !at.disabled, `${selector} cannot be clicked: ${JSON.stringify(at)}`);
    for (const type of ['mousePressed', 'mouseReleased']) await cdp('Input.dispatchMouseEvent', { type, x: at.x, y: at.y, button: 'left', clickCount: 1 });
  };
  page.type = async (selector, words) => { await page.click(selector); await cdp('Input.insertText', { text: words }); };
  page.key = async (key, modifiers = 0) => {
    const code = { Tab: 9, Enter: 13, Escape: 27, ' ': 32, ArrowRight: 39, ArrowLeft: 37 }[key];
    const text = { Enter: '\r', ' ': ' ' }[key];
    await cdp('Input.dispatchKeyEvent', { type: text ? 'keyDown' : 'rawKeyDown', key, code: key === ' ' ? 'Space' : key, windowsVirtualKeyCode: code, modifiers, text });
    await cdp('Input.dispatchKeyEvent', { type: 'keyUp', key, code: key === ' ' ? 'Space' : key, windowsVirtualKeyCode: code, modifiers });
  };
  page.pick = (selector, value) => page.run(`(e=>{e.value=${JSON.stringify(value)};e.dispatchEvent(new Event('change',{bubbles:true}));return e.value})(document.querySelector(${JSON.stringify(selector)}))`);
  page.shot = async (name, selector) => {
    if (!shots) return;
    if (selector) await page.run(`document.querySelector(${JSON.stringify(selector)}).scrollIntoView({block:'start',behavior:'instant'})`);
    await pause(120);
    const { data } = await cdp('Page.captureScreenshot', { format: 'png' });
    writeFileSync(join(shots, name + '.png'), Buffer.from(data, 'base64'));
  };
  // Nothing may stick out of the window, and what can be pressed must be large enough.
  page.layout = async what => {
    const r = await page.run(`(()=>{const w=innerWidth,out=[],small=[];
      for(const e of document.querySelectorAll('body *')){
        if(!e.checkVisibility()||e.closest('.nc-sr,.sr-only,.nc-skip,svg'))continue;
        const b=e.getBoundingClientRect();if(!b.width||!b.height)continue;
        let p=e.parentElement,inside=false;for(;p&&p!==document.body;p=p.parentElement)if(/auto|scroll|hidden/.test(getComputedStyle(p).overflowX)){inside=true;break}
        if(!inside&&(b.left<-1||b.right>w+1))out.push(e.tagName+'#'+e.id+'.'+e.className+' '+Math.round(b.left)+'..'+Math.round(b.right));
        if(e.matches('button,select,summary,a.nc-btn,input:not([type=checkbox],[type=radio],[type=file]),textarea')&&(b.height<43||b.width<24))small.push(e.tagName+'#'+e.id+' '+Math.round(b.width)+'x'+Math.round(b.height)+' '+e.textContent.slice(0,20))}
      return {wide:document.documentElement.scrollWidth-w,out:out.slice(0,6),small:small.slice(0,6)}})()`);
    assert.ok(r.wide <= 0 && !r.out.length, `${what}: sticks out ${JSON.stringify(r)}`);
    assert.deepEqual(r.small, [], what + ': too small to press');
  };
  page.go = async (to = path) => { await cdp('Page.navigate', { url: site.origin + to }); await page.wait(`document.readyState==='complete'&&location.href!=='about:blank'`); };
  page.close = async () => {
    const outside = page.requests.filter(url => !url.startsWith(site.origin) && !/^(blob|data|about):/.test(url));
    assert.deepEqual(page.errors, [], 'errors on the page');
    assert.deepEqual(outside, [], 'requests to other places');
    assert.deepEqual(site.world.bad, [], 'requests without the right account');
  };
  await page.go();
  return page;
}
const signedIn = async (browser, site, world, options) => { site.world = world; const page = await openPage(browser, site, options); await page.shows('#app'); await page.wait(`document.querySelector('#controlCard').dataset.state!==undefined&&!document.querySelector('#sessionState').textContent.includes('…')`, 'the control state is known'); return page; };

// Stands in for the speech service of a browser. window.said(...) is what a person says.
const SPEECH = `window.ears=[];window.webkitSpeechRecognition=class{start(){ears.push(this);window.ear=this}stop(){this.onend()}abort(){this.onend()}};delete window.SpeechRecognition;
window.said=text=>{ear.onresult({resultIndex:0,results:[Object.assign([{transcript:text}],{isFinal:true})]});ear.onend()};window.deaf=error=>{ear.onerror({error});ear.onend()};`;
const NO_SPEECH = 'delete window.SpeechRecognition;delete window.webkitSpeechRecognition;';

// What a person has to read now must be on the screen, below the bar on top.
const inView = (page, selector) => page.wait(`(b=>b.top>=60&&b.bottom<=innerHeight)(document.querySelector(${JSON.stringify(selector)}).getBoundingClientRect())`, selector + ' is on the screen');

const cases = [];
const test = (name, work) => cases.push({ name, work });

for (const width of [320, 390, 1280]) test(`accounts at ${width} px`, async (browser, site) => {
  const world = site.world = newWorld({ account: '' }), page = await openPage(browser, site, { width, height: 850, theme: width === 320 ? 'light' : 'dark' });
  await page.shows('#ssoBox'); await page.shows('#alternateSignIn');
  assert.equal(await page.run(`document.querySelector('#alternateSignIn').getAttribute('href')`), '/auth/nabu/login?add=1');
  assert.equal(await page.seen('#accounts'), false);
  await page.layout('signed out');
  if (width === 1280) await page.shot('signed-out');
  world.account = 'A';
  await page.go();
  await page.wait(`document.querySelectorAll('.account-item').length===2`);
  assert.match(await page.text('.account-item'), /Work account/);
  await page.says('#devices', 'Office PC');
  assert.equal(await page.run(`document.querySelector('.account-add').getAttribute('href')`), '/auth/nabu/login?add=1');
  await page.layout('signed in');
  world.failSwitch = true;
  await page.click('.account-item button');
  await page.says('#accountFeedback', 'Could not switch');
  assert.equal(await page.run(`document.querySelector('#accountPicker').value`), 'A');
  world.failSwitch = false; world.devices[0].name = 'Laptop B';
  await page.click('.account-item button');
  await page.wait(`document.querySelector('.account-item')?.textContent.includes('حساب شخصی')`);
  await page.says('#devices', 'Laptop B');
  assert.doesNotMatch(await page.text('#devices'), /Office PC/);
  await page.click('#logout');
  await page.shows('#ssoBox');
  assert.equal(await page.text('#accountList'), ''); assert.equal(await page.text('#devices'), '');
  world.enabled = false;
  await page.go();
  await page.says('#authStatus', 'unavailable');
  assert.equal(await page.seen('#alternateSignIn'), false);
  await page.close();
});

test('an empty workspace leads to the first step', async (browser, site) => {
  const page = await signedIn(browser, site, newWorld({ devices: [] }));
  await page.shows('#firstSteps'); await page.says('#sessionState', 'No computer is linked yet');
  assert.equal(await page.seen('#goalForm') || await page.seen('#sessionStart'), false);
  await page.shot('empty-workspace');
  await page.close();
});

test('connect an AI: every app has its steps', async (browser, site) => {
  const page = await signedIn(browser, site, newWorld()), doc = readFileSync(new URL('../docs/connect-your-ai.md', import.meta.url), 'utf8').replace(/\s+/g, ' ');
  await page.says('#aiUrl', 'https://link.nabuxai.com/mcp'); await page.says('#aiTools', 'computer_task');
  for (const [id, hint] of [['chatgpt', 'Signs in'], ['claude', 'Signs in'], ['claude-code', 'token'], ['gemini', 'token'], ['codex', 'token'], ['cursor', 'token'], ['vscode', 'token'], ['generic', 'token']]) {
    await page.click(`label:has(#aiClient-${id})`);
    await page.says('#aiAuthHint', hint);
    const text = await page.text('#aiSnippet');
    assert.equal(await page.seen('#aiSnippetBox'), !['chatgpt', 'claude'].includes(id), id);
    if (['claude-code', 'gemini', 'codex', 'generic'].includes(id)) assert.ok(doc.includes(text.replace(/\s+/g, ' ')), id + ' differs from docs/connect-your-ai.md: ' + text);
    if (['cursor', 'vscode'].includes(id)) JSON.parse(text);
    await page.layout(id);
  }
  await page.click('label:has(#aiClient-claude)');
  await page.says('#aiStepList', 'nabu-commander-chatgpt');
  await page.click('label:has(#aiClient-claude-code)');
  await page.click('#aiSnippetCopy');
  await page.says('#aiSnippetCopy', 'Copied');
  assert.equal(await page.run('window.copied'), await page.text('#aiSnippet'));
  await page.shot('connect-panel', '#mcp-panel');
  await page.close();
});

test('a token is shown once and kept nowhere', async (browser, site) => {
  const world = newWorld(), page = await signedIn(browser, site, world);
  await page.shows('#tokenEmpty');
  await page.click('label:has(#aiClient-claude-code)');
  await page.click('#tokenNew');
  assert.equal(await page.run(`document.querySelector('#tokenControl').checked`), false, 'control is never chosen beforehand');
  await page.type('#tokenLabel', 'My laptop <img src=x onerror=alert(1)>');
  await page.click('#tokenCreate');
  await page.shows('#tokenResult');
  const secret = await page.run(`document.querySelector('#tokenValue').value`);
  assert.match(secret, /^nbc_test00000001_/);
  await page.shot('token-once');
  await page.click('#tokenCopy');
  await page.says('#tokenCopy', 'Copied');
  assert.equal(await page.run('window.copied'), secret);
  await page.click('#tokenCopyCmd');
  await page.wait(`window.copied.includes('claude mcp add')&&window.copied.includes(${JSON.stringify(secret)})`, 'the command holds the token');
  await page.run('window.copied=""');
  const traces = () => page.run(`JSON.stringify([{...localStorage},{...sessionStorage},document.cookie,location.href,document.documentElement.outerHTML,document.body.innerText])`);
  assert.ok(!(await traces()).includes(secret), 'the token stands in storage, the address, an attribute or the text');
  await page.key('Escape');
  assert.equal(await page.seen('#tokenResult'), true, 'Escape must not throw the token away');
  // Read in the same click: the close event of a dialog comes later, and the token must not wait for it.
  await page.run(`document.querySelector('#tokenDone').addEventListener('click',()=>{window.left=document.querySelector('#tokenValue').value})`);
  await page.click('#tokenDone');
  await page.hides('#tokenDialog');
  assert.equal(await page.run('window.left'), '', 'the token is gone with the click');
  assert.equal(await page.run(`document.querySelector('#tokenValue').value`), '');
  assert.equal(await page.run('document.activeElement.id'), 'tokenNew', 'the focus returns to the button');
  assert.ok(!(await traces()).includes(secret) && !page.console.join().includes(secret));
  assert.deepEqual(world.tokens[0].scopes, ['commander:act', 'commander:read']);
  await page.says('#tokenList', 'My laptop <img src=x onerror=alert(1)>');
  assert.equal(await page.run(`document.querySelectorAll('#tokenList img').length`), 0);
  await page.click('.token-revoke');
  await page.shows('#tokenRevokeDialog');
  await page.click('#tokenRevokeConfirm');
  await page.says('#tokenList', 'Revoked');
  assert.equal(world.tokens[0].status, 'revoked');
  // 409 is the token limit here. The page used to take every 409 for another account and to reload.
  world.refuse.token = [409, { error: 'token limit reached' }];
  await page.run('window.same=true');
  await page.click('#tokenNew'); await page.type('#tokenLabel', 'one more'); await page.click('#tokenCreate');
  await page.says('#tokenError', '10 active tokens');
  assert.equal(await page.run('window.same'), true);
  await page.close();
});

test('tokens switched off on the server', async (browser, site) => {
  const page = await signedIn(browser, site, newWorld({ tokensOn: false }));
  await page.says('#tokenStatus', 'switched off'); assert.equal(await page.seen('#tokenNew'), false);
  await page.close();
});

test('control switched off on the server', async (browser, site) => {
  const page = await signedIn(browser, site, newWorld({ control: 'off' }));
  await page.shows('#controlServerOff');
  assert.equal(await page.seen('#controlBody'), false);
  await page.says('#aiTools', 'switched off on this server');
  await page.click('#tokenNew'); assert.equal(await page.seen('#tokenControlRow'), false);
  await page.shot('control-off-server');
  await page.close();
});

test('what a device says about control', async (browser, site) => {
  const pc = { id: 'pc', name: 'Office PC', os: 'windows', online: true, mode: 'off', caps: [], reason: '' };
  const world = newWorld({ devices: [pc] }), page = await signedIn(browser, site, world);
  const expectState = async (change, title, visible = [], hidden = ['#goalForm', '#sessionStart', '#sessionStop']) => {
    Object.assign(pc, { os: 'windows', online: true, mode: 'off', caps: [], reason: '' }, change);
    await page.click('#refresh');
    await page.says('#sessionState', title);
    for (const s of visible) await page.shows(s);
    for (const s of hidden) assert.equal(await page.seen(s), false, `${title}: ${s} is visible`);
  };
  await expectState({}, 'switched off on', ['#controlEnable']);
  await page.click('#controlEnable > summary');
  assert.equal(await page.text('#controlEnableCmd'), '.\\nabu-commander.exe control ask');
  assert.equal(await page.seen('#controlUnattendedCmd'), false, 'the unattended command stands behind its own heading');
  await page.shot('control-off-device', '#control-panel');
  await page.click('#controlEnable details summary');
  assert.equal(await page.text('#controlUnattendedCmd'), '.\\nabu-commander.exe control unattended');
  await expectState({ online: false }, 'is offline');
  await expectState({ reason: OLD }, 'does not report control sessions yet');
  await expectState({ os: 'android' }, 'Android devices is in preparation');
  await expectState({ os: 'darwin' }, 'macOS devices is in preparation');
  await expectState({ mode: 'ask', reason: 'Nobody is signed in on this computer.' }, 'cannot be controlled', ['#controlMissing']);
  await page.says('#controlMissing', 'Nobody is signed in');
  const caps = ['screenshot', 'mouse', 'keyboard'];
  await expectState({ mode: 'ask', caps }, 'is ready', ['#goalForm', '#sessionStart'], ['#controlEnable', '#sessionStop']);
  await expectState({ mode: 'unattended', caps }, 'is ready', ['#goalForm'], ['#sessionStop']);
  await page.says('#controlModeHelp', 'without a question'); await page.says('#controlMode', 'asks nobody');
  assert.ok(!world.log.some(r => r.path.startsWith('control') && r.method !== 'GET'), 'looking must change nothing');
  world.control = 'fail';
  await page.click('#refresh'); await pause(300);
  await page.says('#sessionState', 'is ready');
  await page.close();
});

test('a session: ask, refuse, silence, approve, stop', async (browser, site) => {
  const world = newWorld(), page = await signedIn(browser, site, world);
  await page.shot('ready', '#control-panel');
  await page.click('#sessionStart');
  await page.says('#sessionState', 'Waiting for approval on'); await inView(page, '#controlCard');
  await page.says('#sessionStop', 'Withdraw');
  await page.shot('waiting-approval', '#control-panel');
  world.end(world.sessions[0], 'denied');
  await page.says('#sessionState', 'refused');
  await page.shot('refused', '#control-panel');
  await page.click('#sessionStart'); await page.says('#sessionState', 'Waiting for approval');
  world.end(world.sessions[0], 'consent_timeout');
  await page.says('#sessionState', 'nobody answered');
  await page.click('#sessionStart'); await page.says('#sessionState', 'Waiting for approval');
  world.approve(world.sessions[0], 301);
  await page.says('#sessionState', 'AI is controlling'); await page.shows('#controlBanner'); await page.shows('#sessionTimer');
  await page.says('#sessionAnnounce', '5 minutes left');
  assert.ok(await page.run(`document.querySelector('#sessionStop').getBoundingClientRect().height>=52`), 'Stop is large');
  await page.shot('active-session', '#control-panel');
  await page.run('scrollTo(0,document.body.scrollHeight)'); await pause(200);
  await page.pick('#theme', 'light');
  assert.equal(await page.run(`getComputedStyle(document.querySelector('#controlBanner')).backgroundColor`), 'rgb(255, 255, 255)', 'the banner covers what is behind it');
  await page.pick('#theme', 'dark');
  assert.ok(await page.run(`(b=>b.top>=0&&b.bottom<=innerHeight)(document.querySelector('#controlBanner button').getBoundingClientRect())`), 'Stop stays in sight');
  await page.click('#controlBanner button');
  await page.says('#sessionState', 'stopped from here');
  await page.hides('#controlBanner');
  assert.equal(world.sessions[0].reason, 'stopped_by_owner');
  await page.says('#controlHistory', 'stopped from here');
  // Another client started this one, and somebody stops it at the computer.
  const other = world.open('pc', { client: 'oauth:nabu-commander-chatgpt' }); world.approve(other);
  await page.click('#refresh');
  await page.says('#sessionClient', 'signed in with your account');
  world.refuse.stop = [502, { error: 'bad gateway' }];
  await page.click('#sessionStop');
  await page.says('#sessionProblem', 'Ctrl+Alt+Shift+Esc');
  world.end(other, 'stopped_on_device');
  await page.says('#sessionState', 'stopped at the computer');
  await page.shot('ended', '#control-panel');
  // A refusal is 409 too, and must not reload the page.
  world.refuse.session = [409, { error: 'the computer is busy', code: 'busy' }];
  await page.run('window.same=true'); await page.click('#sessionStart');
  await page.says('#sessionProblem', 'still working on something else');
  world.refuse.session = [429, { error: 'free plan: 10 sessions a day', code: 'limit_reached' }];
  await page.click('#sessionStart'); await page.says('#sessionProblem', '10 sessions a day');
  assert.equal(await page.run('window.same'), true);
  await page.close();
});

test('a goal: typed, watched, asked back, done', async (browser, site) => {
  const world = newWorld(), page = await signedIn(browser, site, world);
  await page.type('#goalText', 'Rename the scans <b>by date</b>');
  await page.key('Enter', 8); // Shift+Enter: a new line
  await page.cdp('Input.insertText', { text: 'and tell me how many' });
  await page.key('Enter');
  await page.says('#taskState', 'as soon as the request is approved');
  const sent = JSON.parse(world.log.find(r => r.path === 'control/tasks').body);
  assert.deepEqual(sent, { device_id: 'pc', goal: 'Rename the scans <b>by date</b>\nand tell me how many', max_steps: 0, start_session: true, minutes: 15 });
  world.approve(world.sessions[0]);
  await page.says('#sessionState', 'AI is controlling');
  world.progress('task1', { status: 'running', step: 1, action: 'click', detail: 'File <i>menu</i>', frame_seq: 1 });
  await page.says('#taskSteps', 'Step 1 of 25: click'); await page.shows('#taskShot');
  await page.wait(`document.querySelector('#taskShot').naturalWidth>0`, 'the picture is drawn');
  assert.match(await page.run(`document.querySelector('#taskShot').src`), /^blob:/);
  const first = await page.run(`document.querySelector('#taskShot').src`);
  world.progress('task1', { step: 2, action: 'type', detail: '', frame_seq: 2 });
  await page.says('#taskSteps', 'Step 2 of 25: type');
  await page.wait(`document.querySelector('#taskShot').src!==${JSON.stringify(first)}`, 'a new picture');
  assert.equal(await page.run(`document.querySelectorAll('#taskBox b,#taskBox i,#jobs b,#jobs i').length`), 0, 'a goal is text, never markup');
  await page.shot('goal-running', '#control-panel');
  await page.click('#taskShotOpen'); await page.shows('#shotDialog'); await page.click('#shotClose'); await page.hides('#shotDialog');
  world.progress('task1', { status: 'needs_input', summary: 'Which year do you mean?' });
  await page.says('#taskQuestion', 'Which year');
  assert.match(await page.run(`document.querySelector('#goalText').value`), /^Rename the scans/);
  await page.shot('goal-question', '#control-panel');
  await page.key('Enter');
  await page.says('#taskState', 'Starting');
  world.progress('task2', { status: 'done', summary: 'Twelve files have new names.' });
  await page.says('#taskState', 'Done.'); await page.says('#taskSummary', 'Twelve files');
  await page.type('#goalText', 'Something else'); await page.click('#goalSend');
  await page.shows('#taskCancel'); await page.click('#taskCancel');
  await page.says('#taskState', 'Stopped.'); await page.says('#sessionState', 'AI is controlling');
  await page.close();
});

test('a goal goes on after a reload; without AI on the server there is no goal box', async (browser, site) => {
  const world = newWorld(); world.approve(world.open('pc'));
  world.tasks.task1 = { task_id: 'task1', status: 'running', step: 3, max_steps: 25, action: 'scroll', detail: '', frame_seq: 0, summary: '', code: '' };
  world.jobs = [{ id: 'task1', device_id: 'pc', operation: 'control_task', status: 'running', created: new Date().toISOString(), path: JSON.stringify({ session: 'ses1', goal: 'Sort my mail' }) }];
  const page = await signedIn(browser, site, world);
  await page.says('#taskGoal', 'Sort my mail'); await page.says('#taskState', 'Step 3 of 25');
  world.progress('task1', { status: 'stopped', code: 'expired' });
  await page.says('#taskState', 'time of the session ran out');
  world.end(world.sessions[0], 'expired'); world.vision = false;
  await page.click('#refresh');
  await page.shows('#goalNone'); assert.equal(await page.seen('#goalForm'), false); await page.shows('#sessionStart');
  await page.close();
});

test('voice: the speech service of the browser', async (browser, site) => {
  const world = newWorld(), page = await signedIn(browser, site, world, { before: SPEECH });
  await page.shows('#voiceBtn'); await page.says('#voicePrivacy', 'maker of the browser, not to Nabu'); await page.shows('#voicePrivacy');
  assert.equal(await page.run('ears.length'), 0, 'nothing listens before a click');
  assert.equal(await page.run(`document.querySelector('#voiceAuto').checked||document.querySelector('#voiceSpeak').checked`), false);
  await page.click('#voiceBtn');
  assert.equal(await page.run('ears.length'), 1);
  assert.equal(await page.run(`document.querySelector('#voiceBtn').getAttribute('aria-pressed')`), 'true');
  await page.run(`said('open the invoices folder')`);
  await page.wait(`document.querySelector('#goalText').value==='open the invoices folder'`);
  await pause(2600);
  assert.ok(!world.log.some(r => r.path === 'control/tasks'), 'nothing is sent without a click');
  await page.click('#voiceAuto'); await page.click('#voiceBtn'); await page.run(`said('and count the files')`);
  await page.shows('#voiceCountdownBox');
  await page.shot('voice-countdown', '#control-panel');
  await page.click('#voiceCountdownCancel');
  await pause(2600);
  assert.ok(!world.log.some(r => r.path === 'control/tasks'), 'the countdown can be stopped');
  await page.click('#voiceBtn'); await page.run(`said('please')`);
  await page.wait(`document.querySelector('#taskGoal').textContent==='open the invoices folder and count the files please'`, 'the hands-free box sends it');
  assert.ok(!world.log.some(r => r.path === 'transcribe'), 'no audio reaches the server');
  world.end(world.sessions[0], 'denied'); world.progress('task1', { status: 'stopped', code: 'denied' });
  await page.says('#taskState', 'refused');
  // The service of the browser fails: the next click records, and the line says where that goes.
  await page.click('#voiceBtn'); await page.run(`deaf('network')`);
  await page.says('#voiceState', 'goes to Nabu instead'); await page.says('#voicePrivacy', 'goes to Nabu and its AI service');
  assert.ok(!world.log.some(r => r.path === 'transcribe'));
  await page.close();
});

test('voice: the recording goes to the gateway', async (browser, site) => {
  const world = newWorld(), page = await signedIn(browser, site, world, { before: NO_SPEECH });
  await page.says('#voicePrivacy', 'goes to Nabu'); await page.shows('#voicePrivacy');
  await page.click('#voiceBtn'); await page.says('#voiceState', 'Recording');
  await pause(1300);
  await page.click('#voiceBtn');
  await page.wait(`document.querySelector('#goalText').value==='open the invoices folder'`);
  const sent = world.log.find(r => r.path === 'transcribe');
  assert.match(sent.type, /^audio\/(webm|mp4|ogg)/); assert.ok(sent.size > 100 && sent.size < 2 * 1024 * 1024);
  world.stt = false;
  await page.click('#refresh');
  await page.hides('#voiceBtn');
  await page.close();
});

test('signing out leaves nothing behind', async (browser, site) => {
  const world = newWorld(); world.approve(world.open('pc'));
  const page = await signedIn(browser, site, world);
  await page.shows('#controlBanner');
  await page.click('#logout'); await page.shows('#ssoBox');
  for (const id of ['controlBanner', 'controlDevice', 'tokenList', 'taskSteps', 'devices', 'jobs', 'controlHistory']) assert.equal(await page.text('#' + id), '', id);
  assert.equal(await page.seen('#controlBanner'), false);
  await pause(1000);
  const count = world.log.length;
  await pause(5500);
  assert.equal(world.log.length, count, 'the page goes on asking after sign-out');
  assert.equal(await page.seen('#controlBanner'), false, 'an answer that was on its way changes nothing');
  assert.deepEqual(await page.run(`Object.keys(localStorage).sort()`), ['nabu.lang']);
  await page.close();
});

test('the operator console without an account', async (browser, site) => {
  site.world = newWorld({ account: 'none' });
  const page = await openPage(browser, site, { path: '/' });
  await page.shows('#token'); assert.equal(await page.seen('#ssoBox'), false);
  await page.type('#token', 'operator-of-this-test'); await page.click('#login');
  await page.shows('#app'); await page.says('#devices', 'Office PC');
  await page.shows('#mcp-url'); await page.shows('#pilot-panel');
  for (const s of ['#control-panel', '#connectAI', '#billing-panel', '#accounts']) assert.equal(await page.seen(s), false, s);
  await page.click('#mcp-refresh'); await page.says('#mcp-status', 'Read token set'); await page.says('#mcp-tools', 'device_status');
  assert.doesNotMatch(await page.run('document.body.innerText'), /not implemented/i);
  assert.ok(!site.world.log.some(r => /control|tokens/.test(r.path)));
  await page.layout('operator console');
  await page.close();
});

test('the keyboard is enough', async (browser, site) => {
  const world = newWorld(), page = await signedIn(browser, site, world, { width: 1280 });
  await page.key('Tab');
  assert.equal(await page.run(`document.activeElement.classList.contains('nc-skip')&&document.activeElement.getBoundingClientRect().width>40`), true, 'the first stop skips to the content');
  const reached = new Set();
  for (let i = 0; i < 140 && !reached.has('sessionStart'); i++) {
    await page.key('Tab');
    const at = await page.run(`(e=>({id:e.id,ring:getComputedStyle(e).outlineStyle!=='none'||getComputedStyle(e.closest('label')||e).outlineStyle!=='none'}))(document.activeElement)`);
    reached.add(at.id);
    assert.ok(at.ring, 'no focus ring on ' + JSON.stringify(at));
  }
  for (const id of ['lang', 'theme', 'logout', 'controlDevice', 'goalText', 'sessionMinutes', 'goalSend', 'sessionStart']) assert.ok(reached.has(id), id + ' cannot be reached');
  await page.key('Enter');
  await page.says('#sessionState', 'Waiting for approval');
  await page.close();
});

test('language and look are remembered, nothing else is', async (browser, site) => {
  const world = newWorld(); world.approve(world.open('pc'));
  const page = await signedIn(browser, site, world);
  await page.pick('#lang', 'fa');
  await page.says('#sessionState', 'هوش مصنوعی در حال کنترل'); await page.says('#controlBanner', 'توقف');
  assert.deepEqual(await page.run('[document.documentElement.dir,document.documentElement.lang]'), ['rtl', 'fa']);
  await page.pick('#theme', 'light');
  await page.go(); await page.shows('#app');
  assert.deepEqual(await page.run('[document.documentElement.dir,document.documentElement.dataset.theme,document.querySelector("#lang").value,document.querySelector("#theme").value]'), ['rtl', 'light', 'fa', 'light']);
  await page.pick('#theme', 'dark');
  assert.deepEqual(await page.run(`Object.keys(localStorage)`), ['nabu.lang']);
  await page.close();
});

for (const lang of ['en', 'fa']) for (const theme of ['dark', 'light']) test(`layout in ${lang}, ${theme}`, async (browser, site) => {
  const long = 'A computer with quite a long name that somebody gave it - آزمایشگاه ۲';
  const world = newWorld();
  world.devices.push({ id: 'long', name: long, os: 'windows', online: true, mode: 'off', caps: [], reason: '' }, { id: 'phone', name: 'گوشی من', os: 'android', online: false, mode: 'off', caps: [], reason: OLD });
  world.tokens = [{ id: 'a1', prefix: 'nbc_a1b2c3d4e5f6', label: 'Claude Code on the laptop in the workshop', scopes: ['commander:act', 'commander:control', 'commander:read'], created: '2026-12-01T10:00:00Z', expires: '2027-03-01T10:00:00Z', last_used: '2026-12-22T10:00:00Z', last_agent: 'claude-code/2.1.0', revoked: null, status: 'active' }];
  world.jobs = [{ id: 'j1', device_id: 'long', operation: 'open_url', status: 'completed', created: '2026-12-23T09:00:00Z', path: 'https://example.com/' + 'a-long-part-'.repeat(12) }];
  world.end(world.open('long', { granted: '2026-12-23T09:00:00Z' }), 'expired');
  const page = await signedIn(browser, site, world, { lang, theme, before: SPEECH });
  const missing = await page.run(`[...document.querySelectorAll('[data-i18n]')].filter(e=>${lang === 'fa'}&&NC_FA[e.dataset.i18n]!==e.textContent).map(e=>e.dataset.i18n)`);
  assert.deepEqual(missing, []);
  for (const width of [320, 390, 1280]) {
    await page.size(width);
    await page.click('#logout').catch(e => { throw Error(`sign-out at ${width}: ${e.message}`); });
    await page.shows('#ssoBox'); world.account = 'A'; await page.go(); await page.shows('#goalForm');
    await page.layout(`${width} ready`);
    await page.shot(`${lang}-${theme}-${width}-top`);
    await page.shot(`${lang}-${theme}-${width}-ready`, '#control-panel');
    await page.pick('#controlDevice', 'long'); await page.click('#controlEnable > summary'); await page.click('#controlEnable details summary');
    await page.layout(`${width} mode off`);
    await page.shot(`${lang}-${theme}-${width}-off`, '#control-panel');
    await page.pick('#controlDevice', 'pc');
    await page.type('#goalText', lang === 'fa' ? 'اسکن‌های پوشهٔ فاکتورها را بر اساس تاریخ نام‌گذاری کن' : 'Rename the scans in the invoices folder by date');
    await page.click('#goalSend'); await page.shows('#taskCancel'); await inView(page, '#controlCard');
    world.approve(world.sessions[0], 754);
    const task = Object.keys(world.tasks).pop();
    world.progress(task, { status: 'running', step: 4, action: 'click', detail: 'Rename', frame_seq: 1 });
    await page.shows('#taskShot'); await page.shows('#sessionTimer');
    await page.layout(`${width} active`);
    await page.shot(`${lang}-${theme}-${width}-active`, '#control-panel');
    for (const id of ['claude', 'cursor', 'claude-code']) { await page.click(`label:has(#aiClient-${id})`); await page.layout(`${width} ${id}`); }
    await page.shot(`${lang}-${theme}-${width}-connect`, '#mcp-panel');
    await page.click('#tokenNew'); await page.layout(`${width} token form`); await page.shot(`${lang}-${theme}-${width}-token-form`);
    await page.type('#tokenLabel', 'x'); await page.click('#tokenCreate'); await page.shows('#tokenResult'); await page.layout(`${width} token`);
    await page.shot(`${lang}-${theme}-${width}-token`);
    await page.click('#tokenDone');
    await page.run(`document.querySelectorAll('#browserPanel details').forEach(d=>d.open=true)`);
    await page.layout(`${width} browser tests open`);
    await page.shot(`${lang}-${theme}-${width}-history`, '#history-panel');
    await page.shot(`${lang}-${theme}-${width}-bottom`, '#billing-panel');
    world.progress(task, { status: 'done', summary: 'ok' }); world.end(world.sessions[0], 'stopped_by_owner');
    await page.hides('#controlBanner');
  }
  await page.close();
});

// Not a stub: the gateway, the agent and this page as they are. Only the screen, the approval box, the
// bar and the model belong to the test, see TestJointDashboard.
if (gateway) {
  cases.length = 0;
  test('the page with the real gateway and a real agent', async (browser, site) => {
    const page = await openPage(browser, site), state = 'document.querySelector("#sessionState").textContent';
    await page.shows('#app'); await page.says('#sessionState', 'is ready.');
    await page.click('#sessionStart'); await page.says('#sessionState', 'Waiting for approval'); await inView(page, '#controlCard'); await page.shot('real-waiting');
    await page.says('#sessionState', 'AI is controlling'); await page.shows('#controlBanner'); await page.shot('real-active');
    await page.click('#sessionStop'); await page.wait(`!${state}.includes('controlling')&&!document.querySelector('#controlBanner').checkVisibility()`, 'the end of the session');
    await page.shows('#goalForm'); await page.type('#goalText', 'Press the green button and write سلام'); await page.click('#goalSend');
    await page.shows('#taskCancel'); await page.shows('#taskShot'); await page.shot('real-goal');
    await page.says('#taskSummary', 'The green button is pressed'); assert.doesNotMatch(await page.text('#taskSteps'), /green button/, 'a step repeats the goal'); await page.shot('real-done');
    await page.click('#tokenNew'); await page.type('#tokenLabel', 'Claude Code'); await page.click('#tokenCreate'); await page.shows('#tokenResult');
    const secret = await page.run(`[...document.querySelectorAll('#tokenResult input,#tokenResult code')].map(e=>e.value||e.textContent).find(t=>/^nbc_/.test(t))`);
    const call = (name, args) => fetch(gateway + '/mcp', { method: 'POST', headers: { 'content-type': 'application/json', accept: 'application/json, text/event-stream', authorization: 'Bearer ' + secret }, body: JSON.stringify({ jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name, arguments: args } }) }).then(r => r.text());
    assert.match(await call('device_status', {}), /Desk/, 'the new token works');
    await page.click('#tokenDone');
    assert.doesNotMatch(await page.run('document.documentElement.outerHTML'), new RegExp(secret), 'the token left the page');
    await page.close();
  });
}

const file = findBrowser();
if (!file) { console.log('skipped: no Chromium found. Set CHROME_PATH to a browser to run this test.'); process.exit(0); }
if (typeof WebSocket === 'undefined') { console.log('skipped: this test needs Node 22 or newer.'); process.exit(0); }
if (shots) mkdirSync(shots, { recursive: true });
const site = await serve(), browser = await launch(file);
JPEG = Buffer.from(await (await openPage(browser, site, { path: '/404' })).run(DESKTOP), 'base64');
let failed = 0;
try {
  for (const { name, work } of cases.filter(c => c.name.includes(only))) {
    const began = Date.now();
    try { await work(browser, site); console.log(`ok    ${name} (${((Date.now() - began) / 1000).toFixed(1)} s)`); } catch (error) { failed++; console.log(`FAIL  ${name}\n      ${String(error.stack || error).split('\n').slice(0, 6).join('\n      ')}`); }
    for (const browserContextId of browser.contexts) await browser.send('Target.disposeBrowserContext', { browserContextId }).catch(() => {});
    browser.contexts.clear();
  }
} finally { await browser.close(); site.server.closeAllConnections(); site.server.close(); }
console.log(`${failed} failed`);
process.exitCode = failed ? 1 : 0;
