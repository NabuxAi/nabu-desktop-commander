// The parts of the workspace page that need no browser: node --test tests/dashboard-surface.mjs
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import vm from 'node:vm';

const read = file => readFileSync(new URL('../' + file, import.meta.url), 'utf8').replace(/\r\n/g, '\n');
const page = read('src/dashboard.html'), doc = read('docs/connect-your-ai.md');
const between = (text, from, to) => { const i = text.indexOf(from), j = text.indexOf(to, i); assert.ok(i >= 0 && j > i, from); return text.slice(i, j); };
const pure = {};
vm.runInNewContext(between(page, '/*<nabu-dash-pure>*/', '/*</nabu-dash-pure>*/') + ';Object.assign(out,{ncList,ncView,ncCanStart,ncTaskOver,ncLeft,ncEnableCmd,ncVoiceTier,ncSnippet})', { out: pure });
const app = page.split('<script>')[1].split('</script>')[0];

test('every state of a device has its own view', () => {
  const pc = { id: 'pc', os: 'windows', online: true, mode: 'ask', caps: ['screenshot', 'mouse', 'keyboard'] };
  const view = (change = {}, session) => pure.ncView('on', { ...pc, ...change }, session);
  for (const server of ['loading', 'off', 'failed']) assert.equal(pure.ncView(server, pc), server);
  assert.equal(pure.ncView('on', undefined), 'empty');
  assert.equal(view(), 'ready');
  assert.equal(view({ mode: 'unattended' }), 'ready_unattended');
  assert.equal(view({ online: false }), 'offline');
  assert.equal(view({ mode: 'off', caps: null }), 'mode_off');
  assert.equal(view({ mode: 'off', reason: 'This device has not reported that it can hold control sessions.' }), 'old');
  assert.equal(view({ mode: 'something new' }), 'mode_off');
  assert.equal(view({ caps: [] }), 'blocked');
  assert.equal(view({ caps: ['screenshot'] }), 'blocked');
  for (const os of ['android', 'ios']) assert.equal(view({ os }), 'prep');
  for (const os of ['darwin', 'linux']) assert.equal(view({ os, mode: 'off' }), 'prep');
  // A session is shown whatever else the device says, so that Stop is always there.
  for (const [status, name] of [['requested', 'sent'], ['pending_consent', 'consent'], ['active', 'active']])
    for (const change of [{}, { online: false }, { mode: 'off' }, { os: 'linux' }]) assert.equal(view(change, { status }), name);
  assert.equal(view({}, { status: 'ended' }), 'ready');
  assert.deepEqual(['ready', 'ready_unattended', 'consent', 'mode_off', 'prep', 'offline', 'blocked', 'old'].filter(pure.ncCanStart), ['ready', 'ready_unattended']);
});

test('time left, ends of a goal, lists', () => {
  assert.equal(pure.ncLeft({ seconds_left: 60, got: 1000 }, 11000), 50);
  assert.equal(pure.ncLeft({ seconds_left: 5, got: 0 }, 60000), 0);
  assert.equal(pure.ncLeft(undefined, 1), 0);
  for (const s of ['done', 'needs_input', 'failed', 'stopped', 'step_limit', 'lost']) assert.equal(pure.ncTaskOver(s), true, s);
  for (const s of ['queued', 'running']) assert.equal(pure.ncTaskOver(s), false, s);
  assert.equal(pure.ncList(null).length + pure.ncList({}).length + pure.ncList('ab').length, 0);
});

test('the command for a computer: asking is what the page proposes', () => {
  assert.equal(pure.ncEnableCmd('windows', 'ask'), '.\\nabu-commander.exe control ask');
  assert.equal(pure.ncEnableCmd('windows'), '.\\nabu-commander.exe control ask');
  assert.equal(pure.ncEnableCmd('windows', 'unattended'), '.\\nabu-commander.exe control unattended');
  assert.equal(pure.ncEnableCmd('darwin', 'off'), './nabu-commander control off');
  assert.equal(pure.ncEnableCmd('windows', 'x; shutdown'), '.\\nabu-commander.exe control ask');
});

test('who turns speech into text', () => {
  assert.equal(pure.ncVoiceTier({ speech: true, recorder: true, server: true }), 'speech');
  assert.equal(pure.ncVoiceTier({ speech: true, speechFailed: true, recorder: true, server: true }), 'recorder');
  assert.equal(pure.ncVoiceTier({ speech: true, speechFailed: true, recorder: true, server: false }), 'none');
  assert.equal(pure.ncVoiceTier({ recorder: true, server: false }), 'none');
  assert.equal(pure.ncVoiceTier({ server: true }), 'none');
});

test('settings for AI apps are those of docs/connect-your-ai.md', () => {
  const url = 'https://link.nabuxai.com/mcp', flat = text => text.replace(/\s+/g, ' ');
  for (const id of ['claude-code', 'gemini', 'codex', 'generic']) assert.ok(flat(doc).includes(flat(pure.ncSnippet(id, url).text)), id);
  const cursor = JSON.parse(pure.ncSnippet('cursor', url).text);
  assert.ok(doc.replace(/\s+/g, '').includes(JSON.stringify(cursor).replace(/\s+/g, '')), 'cursor');
  assert.equal(JSON.parse(pure.ncSnippet('vscode', url).text).servers['nabu-commander'].url, url);
  for (const id of ['chatgpt', 'claude']) assert.deepEqual({ ...pure.ncSnippet(id, url, 'nbc_secret') }, { auth: 'signin', where: '', text: '', inline: false });
  // Settings that go into a file name a variable. They never hold the token itself.
  for (const id of ['codex', 'cursor', 'vscode']) { const s = pure.ncSnippet(id, url, 'nbc_secret'); assert.equal(s.inline, false); assert.ok(!s.text.includes('nbc_secret'), id); }
  for (const id of ['claude-code', 'gemini', 'generic']) assert.ok(pure.ncSnippet(id, url, 'nbc_secret').text.includes('Bearer nbc_secret'), id);
});

test('answers of the server: another account reloads, a limit does not', async () => {
  const code = between(app, 'async function api(', 'const requestNames=');
  const run = async (status, body, state = {}) => {
    const seen = { resets: 0, reloads: 0 }, node = {};
    const context = { cloud: true, secret: '', activeAccount: 'A', epoch: 1, ssoSession: true, AbortSignal, Error, Object, Number, JSON, encodeURIComponent,
      T: (key, english, values) => english.replace(/\{(\w+)\}/g, (m, n) => values?.[n] ?? m), num: String, $: () => node,
      resetSession: () => { seen.resets++; }, location: { reload: () => { seen.reloads++; } },
      fetch: async (path, options) => { seen.path = path; seen.headers = options.headers; return new Response(body, { status, headers: { 'Retry-After': '7' } }); }, ...state };
    vm.runInNewContext(code + ';globalThis.call=api', context);
    try { seen.data = await context.call('/v1/tokens', 'POST', { a: 1 }); } catch (error) { seen.error = error; }
    return seen;
  };
  let r = await run(200, '{"ok":1}');
  assert.equal(r.data.ok, 1); assert.equal(r.path, '/v1/workspace/tokens'); assert.equal(r.headers['X-Nabu-Account'], 'A');
  r = await run(409, '{"error":"active account changed; reload workspace"}');
  assert.deepEqual([r.resets, r.reloads], [1, 1]);
  r = await run(409, '{"error":"the computer is busy","code":"busy"}');
  assert.deepEqual([r.resets, r.reloads, r.error.code, r.error.status, r.error.message], [0, 0, 'busy', 409, 'the computer is busy']);
  r = await run(429, '{"error":"too many"}');
  assert.equal(r.error.retry, 7);
  r = await run(502, '<html>bad gateway</html>');
  assert.match(r.error.message, /502/); assert.deepEqual([r.resets, r.reloads], [0, 0]);
  r = await run(401, '{"error":"sign in to NabuAuth"}');
  assert.equal(r.resets, 1);
});

test('the history names control requests and never prints raw JSON', () => {
  const code = between(app, 'const requestNames=', 'function lastSeen(');
  const context = { T: (key, english, values) => english.replace(/\{(\w+)\}/g, (m, n) => values?.[n] ?? m), num: String, JSON };
  vm.runInNewContext(code + ';globalThis.detail=requestDetail;globalThis.note=controlNote', context);
  assert.equal(context.detail({ operation: 'control_task', path: '{"session":"s","goal":"Sort my mail"}' }), 'Sort my mail');
  assert.equal(context.detail({ operation: 'control_step', path: '{"session":"s","kind":"type","text_len":12}' }), 'type · 12 characters');
  assert.equal(context.detail({ operation: 'control_session', path: '{"session":"s","minutes":15}' }), 'up to 15 minutes');
  assert.equal(context.detail({ operation: 'control_step', path: 'broken' }), '—');
  assert.equal(context.detail({ operation: 'exec', argv: ['git', 'status'] }), 'git status');
  assert.equal(context.detail({ operation: 'read' }), '.');
  assert.equal(context.note({ operation: 'open_url', path: '{"session":"s"}' }), null);
});
