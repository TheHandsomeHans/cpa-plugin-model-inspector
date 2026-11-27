'use strict';
// Dependency-free DOM and network harness for the embedded browser script.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const path = require('node:path');
const script = fs.readFileSync(path.join(__dirname, 'resource.js'), 'utf8');
const tick = () => new Promise(resolve => setImmediate(resolve));

class Node {
  constructor(tag) { this.tag = tag; this.children = []; this.listeners = {}; this.textContent = ''; this.value = ''; this.hidden = false; this.disabled = false; }
  appendChild(child) { this.children.push(child); return child; }
  removeChild(child) { this.children.splice(this.children.indexOf(child), 1); }
  get firstChild() { return this.children[0]; }
  get options() { return this.children; }
  addEventListener(type, fn) { this.listeners[type] = fn; }
  fire(type) { assert.ok(this.listeners[type], type); return this.listeners[type](); }
  set innerHTML(_) { throw new Error('unsafe HTML insertion'); }
  set outerHTML(_) { throw new Error('unsafe HTML insertion'); }
}
function text(node) { return [node.textContent, ...node.children.map(text)].join(' '); }
function setup({auth = JSON.stringify({state: {managementKey: 'test-key-NEVER-DISPLAY'}}), reply, throwsStorage = false} = {}) {
  const ids = ['status', 'results', 'summary', 'search', 'provider', 'kind', 'state', 'match', 'view', 'refresh', 'more', 'result-count', 'reference-start', 'reference-check', 'reference-cancel', 'reference-status', 'reference-result', 'reference-provider', 'reference-model', 'catalog-status', 'catalog-refresh', 'queue-missing', 'preview', 'clear-pending', 'pending-status', 'pending', 'preview-result', 'apply', 'backup', 'apply-status', 'history', 'export-history', 'key-box', 'key-input', 'key-submit'];
  const nodes = Object.fromEntries(ids.map(id => [id, new Node('div')]));
  nodes.view.value = 'models';
  const calls = [], timers = [];
  const document = {getElementById: id => { assert.ok(nodes[id], id); return nodes[id]; }, createElement: tag => new Node(tag)};
  const localStorage = {getItem: key => { assert.equal(key, 'cli-proxy-auth'); if (throwsStorage) throw Error('private'); return auth; }, setItem: () => { throw Error('storage write'); }, removeItem: () => { throw Error('storage write'); }};
  const fetch = async (url, options) => { calls.push({url, options}); return reply(url, options); };
  vm.runInNewContext(script, {document, localStorage, fetch, Date, Set, Map, setTimeout: fn => timers.push(fn)}, {filename: 'resource.js'});
  return {nodes, calls, timers};
}
const ok = data => async () => ({ok: true, status: 200, json: async () => data});
const reply = (data, status = 200, headers = {}) => ({ok: status >= 200 && status < 300, status, headers: {get: name => headers[name.toLowerCase()] || null},
  json: async () => typeof data === 'string' ? JSON.parse(data) : data, text: async () => typeof data === 'string' ? data : JSON.stringify(data)});
const noMatches = {catalog: {state: 'missing', refreshing: false}, models: []};
// Routes requests like the plugin: inventory, matches, and reference actions.
function server({inventory, matches = noMatches, catalog = () => reply({state: 'fresh'}), reference, extra} = {}) {
  return async (url, options) => {
    if (extra) { const r = await extra(url, options); if (r) return r; }
    if (url.endsWith('/inventory')) return typeof inventory === 'function' ? inventory() : reply(inventory);
    if (url.endsWith('/matches')) return reply(matches);
    assert.equal(url, '/v0/management/model-inspector/reference');
    const body = JSON.parse(options.body);
    if (body.action === 'refresh_catalog' || (body.action === 'status' && body.token === 'catalog-job')) return catalog(body);
    assert.ok(reference, 'unexpected reference call ' + options.body);
    return reference(body);
  };
}
const actions = calls => calls.map(c => c.url.endsWith('/reference') ? JSON.parse(c.options.body).action : c.url.split('/').pop());
async function run() {
  const evil = '<img src=x onerror=alert(1)>';
  const data = {credentials: [
    {credential_id: 'id-a', provider: evil, auth_kind: 'oauth', models: [evil, 'shared', 'shared'], models_state: 'partial'},
    {credential_id: 'id-b', provider: 'provider-b', auth_kind: 'api_key', models: ['shared', 'other'], models_state: 'known'},
    {credential_id: 'id-c', provider: 'provider-b', auth_kind: 'unknown', auth_kind_conflict: true, models: [], models_state: 'unknown'},
    {credential_id: 'id-d', provider: 'provider-b', auth_kind: 'oauth', models: [], models_state: 'known'}
  ]};
  const {nodes: n, calls} = setup({reply: server({inventory: data})});
  await tick();
  assert.deepEqual(actions(calls), ['inventory', 'refresh_catalog', 'matches']);
  assert.equal(calls[0].url, '/v0/management/model-inspector/inventory');
  assert.equal(calls[1].options.method, 'POST'); assert.equal(calls[1].options.redirect, 'error');
  assert.equal(calls[1].options.headers.Authorization, 'Bearer test-key-NEVER-DISPLAY');
  assert.equal(calls[1].options.body, '{"action":"refresh_catalog"}');
  assert.match(n['catalog-status'].textContent, /not loaded.*Reload/);
  const opts = calls[0].options;
  assert.equal(opts.method, 'GET'); assert.equal(opts.mode, 'same-origin'); assert.equal(opts.redirect, 'error');
  assert.equal(opts.cache, 'no-store'); assert.equal(opts.referrerPolicy, 'no-referrer');
  assert.equal(opts.headers.Authorization, 'Bearer test-key-NEVER-DISPLAY');
  assert.match(n.status.textContent, /unknown/);
  assert.match(text(n.summary), /4/);
  assert.match(text(n.results), /2 credential variant/);
  assert.ok(text(n.results).includes(evil));
  assert.ok(!text(n.results).includes('test-key-NEVER-DISPLAY'));
  assert.ok(!n.results.children.some(row => row.tag === 'img'));
  n.search.value = evil; n.search.fire('input');
  assert.equal(n.results.children.length, 2); // matches both model and provider
  n.search.value = 'shared'; n.search.fire('input');
  assert.equal(n.results.children.length, 1); assert.match(text(n.results), /2 credential variant/);
  n.kind.value = 'api_key'; n.kind.fire('change'); assert.match(text(n.results), /1 credential variant/);
  n.search.value = ''; n.search.fire('input'); n.kind.value = ''; n.kind.fire('change');
  n.view.value = 'credentials'; n.view.fire('change');
  assert.equal(n.results.children.length, 4);
  assert.match(text(n.results), /No models reported in this known list/);
  assert.match(text(n.results), /not known to be complete/);
  assert.match(text(n.results), /Partial model list/);
  assert.match(text(n.results), /Unknown \(conflicting host auth types\)/);
  n.provider.value = 'provider-b'; n.provider.fire('change'); assert.equal(n.results.children.length, 3);
  n.state.value = 'unknown'; n.state.fire('change'); assert.equal(n.results.children.length, 1);
  await n.refresh.fire('click'); await tick(); assert.equal(calls.length, 6);
  assert.ok(!text(n.status).includes('test-key-NEVER-DISPLAY'));

  for (const auth of [null, '{bad json', 'enc::v2::obfuscated-by-web-ui', JSON.stringify({state: {managementKey: ''}})]) {
    const x = setup({auth, reply: () => { throw Error('must not fetch'); }}); await tick();
    assert.equal(x.calls.length, 0); assert.match(x.nodes.status.textContent, /authentication is unavailable/);
    assert.equal(x.nodes['key-box'].hidden, false);
  }
  // Without a host key (web UI iframe), a typed key is used, kept in memory only and dropped on 401.
  let typedStatus = 200;
  const typed = setup({auth: null, reply: server({inventory: () => typedStatus === 200 ? reply(data) : reply({}, typedStatus)})});
  await tick();
  typed.nodes['key-input'].value = '  typed-key-NEVER-DISPLAY ';
  typed.nodes['key-submit'].fire('click'); await tick();
  assert.equal(typed.calls[0].options.headers.Authorization, 'Bearer typed-key-NEVER-DISPLAY');
  assert.equal(typed.nodes['key-input'].value, ''); assert.equal(typed.nodes['key-box'].hidden, true);
  assert.ok(typed.nodes.results.children.length > 0);
  typedStatus = 401;
  await typed.nodes.refresh.fire('click'); await tick();
  assert.match(typed.nodes.status.textContent, /authentication failed/); assert.equal(typed.nodes['key-box'].hidden, false);
  const before = typed.calls.length;
  await typed.nodes.refresh.fire('click'); await tick();
  assert.equal(typed.calls.length, before, 'rejected key must not be reused');
  for (const node of Object.values(typed.nodes)) assert.ok(!text(node).includes('typed-key'), 'typed key rendered');
  typed.nodes['key-submit'].fire('click'); await tick();
  assert.equal(typed.calls.length, before, 'empty key must not trigger a request');
  const inaccessible = setup({throwsStorage: true, reply: () => { throw Error('must not fetch'); }}); await tick();
  assert.equal(inaccessible.calls.length, 0); assert.match(inaccessible.nodes.status.textContent, /authentication is unavailable/);
  for (const status of [401, 403]) {
    const x = setup({reply: async () => ({status, ok: false})}); await tick();
    assert.match(x.nodes.status.textContent, /authentication failed/); assert.ok(!text(x.nodes.status).includes('test-key'));
  }
  for (const reply of [async () => { throw Error('test-key-NEVER-DISPLAY'); }, async () => ({ok: false, status: 502}), ok({credentials: 'bad'})]) {
    const x = setup({reply}); await tick(); assert.match(x.nodes.status.textContent, /could not be loaded/); assert.ok(!text(x.nodes.status).includes('test-key'));
  }
  let attempt = 0;
  const retry = setup({reply: server({inventory: () => ++attempt === 2 ? {ok: false, status: 401} : reply(data)})});
  await tick(); assert.ok(retry.nodes.results.children.length > 0);
  await retry.nodes.refresh.fire('click');
  assert.equal(retry.nodes.results.children.length, 0); assert.equal(retry.nodes.summary.children.length, 0);
  assert.equal(retry.nodes.provider.children.length, 1); assert.match(retry.nodes.status.textContent, /authentication failed/);
  await retry.nodes.refresh.fire('click'); assert.ok(retry.nodes.results.children.length > 0);
  const refData = {provider_id: evil, model_id: 'model', source: {Origin: 'https://models.dev/api.json', RetrievedAt: '2026-01-01', SHA256: 'hash'}, context_limit: {Present: true, Value: 0}, input_limit: {Present: false}, output_limit: {Present: true, Value: 42}, reasoning: {Present: true, Value: false}};
  const ref = setup({reply: server({inventory: data, reference: body => reply(body.action === 'start' ? {token: 'job-token'} : {state: 'complete', result: refData})})});
  await tick(); assert.deepEqual(actions(ref.calls), ['inventory', 'refresh_catalog', 'matches']); // no manual lookup on load
  ref.nodes['reference-provider'].value = evil; ref.nodes['reference-model'].value = 'model';
  await ref.nodes['reference-start'].fire('click'); await tick();
  assert.equal(ref.calls.length, 5);
  assert.equal(ref.calls[3].url, '/v0/management/model-inspector/reference');
  assert.equal(ref.calls[3].options.method, 'POST'); assert.equal(ref.calls[3].options.redirect, 'error');
  assert.equal(ref.calls[3].options.headers.Authorization, 'Bearer test-key-NEVER-DISPLAY');
  assert.equal(JSON.parse(ref.calls[3].options.body).provider_id, evil);
  assert.match(text(ref.nodes['reference-result']), /Context limit — models.dev reference: 0/);
  assert.match(text(ref.nodes['reference-result']), /Reasoning — models.dev reference: false/);
  assert.match(text(ref.nodes['reference-result']), /not present in reference/);
  assert.match(text(ref.nodes['reference-result']), /local, default, provider, manufacturer and account values: unknown/);
  assert.ok(text(ref.nodes['reference-result']).includes(evil));
  assert.ok(!text(ref.nodes['reference-result']).includes('test-key'));
  assert.equal(ref.nodes['reference-start'].disabled, false);
  let cancelled = false;
  const pending = setup({reply: server({inventory: data, reference: body => {
    if (body.action === 'cancel') cancelled = true;
    return reply(body.action === 'start' ? {token: 'job'} : {state: cancelled ? 'cancelled' : 'running'});
  }})});
  await tick(); pending.nodes['reference-provider'].value = 'alpha'; pending.nodes['reference-model'].value = 'chat-mini';
  await pending.nodes['reference-start'].fire('click'); await tick();
  assert.equal(pending.nodes['reference-start'].disabled, true); assert.equal(pending.timers.length, 0);
  assert.equal(pending.nodes['reference-check'].disabled, false);
  await pending.nodes['reference-check'].fire('click'); await tick();
  assert.match(pending.nodes['reference-status'].textContent, /still running/);
  await pending.nodes['reference-cancel'].fire('click'); await tick();
  assert.equal(cancelled, true); assert.match(pending.nodes['reference-status'].textContent, /cancelled/);
  assert.equal(pending.nodes['reference-start'].disabled, false);
  const start = process.hrtime.bigint();
  await matchingChecks(evil);
  await correctionChecks();
  const many = setup({reply: server({inventory: {credentials: [{credential_id: 'id', provider: 'p', auth_kind: 'oauth', models_state: 'known', models: Array.from({length: 505}, (_, i) => 'model-' + i)}]}})});
  await tick(); assert.equal(many.nodes.results.children.length, 100); assert.equal(many.nodes.more.hidden, false);
  const initialMs = Number(process.hrtime.bigint() - start) / 1e6;
  for (let i = 0; i < 5; i++) many.nodes.more.fire('click');
  assert.equal(many.nodes.results.children.length, 505); assert.equal(many.nodes.more.hidden, true);
  const searchStart = process.hrtime.bigint();
  many.nodes.search.value = 'model-504'; many.nodes.search.fire('input');
  const searchMs = Number(process.hrtime.bigint() - searchStart) / 1e6;
  assert.equal(many.nodes.results.children.length, 1);
  process.stdout.write(`all browser-script behavior checks passed; 505 synthetic models in simulated DOM: initial ${initialMs.toFixed(1)} ms, search ${searchMs.toFixed(1)} ms`);
}
async function matchingChecks(evil) {
  const inventory = {credentials: [
    {credential_id: 'id-1', provider: 'claude', auth_kind: 'oauth', models_state: 'known', models: ['claude-x', 'shared', 'x-thinking', 'nothing']},
    {credential_id: 'id-2', provider: 'custom', auth_kind: 'api_key', models_state: 'known', models: ['claude-x']}
  ]};
  const source = {Origin: 'https://models.dev/api.json', RetrievedAt: '2026-11-27T12:00:00Z', SHA256: 'abc'};
  const exact = {status: 'exact', match: {provider_id: 'anthropic', model_id: 'claude-x', rule: 'exact_first_party'}, candidates: []};
  const matches = {catalog: {state: 'fresh', refreshing: false, source}, models: [
    {provider: 'claude', model_id: 'claude-x', credential_count: 1, match: exact, reference: {source, provider_id: 'anthropic', model_id: 'claude-x', context_limit: {Present: true, Value: 200000}, output_limit: {Present: false}}},
    {provider: 'custom', model_id: 'claude-x', credential_count: 1, match: exact, reference: {source, provider_id: 'anthropic', model_id: 'claude-x', context_limit: {Present: true, Value: 200000}}},
    {provider: 'claude', model_id: 'shared', credential_count: 1, match: {status: 'ambiguous', candidates: [{provider_id: 'a', model_id: 'shared', rule: 'exact_first_party'}, {provider_id: evil, model_id: 'shared', rule: 'exact_first_party'}]}},
    {provider: 'claude', model_id: 'x-thinking', credential_count: 1, match: {status: 'candidate', candidates: [{provider_id: 'anthropic', model_id: 'x', rule: 'strip_suffix'}]}},
    {provider: 'claude', model_id: 'nothing', credential_count: 1, match: {status: 'not_found', candidates: []}}
  ]};
  // Catalog download with bounded status checks, then match results.
  let checks = 0;
  const m = setup({reply: server({inventory, matches, catalog: body => {
    if (body.action === 'refresh_catalog') return reply({token: 'catalog-job', state: 'running'}, 202);
    return reply({state: ++checks < 3 ? 'running' : 'complete'});
  }})});
  await tick();
  assert.deepEqual(actions(m.calls), ['inventory', 'refresh_catalog']);
  assert.match(m.nodes['catalog-status'].textContent, /Downloading/);
  assert.equal(m.nodes['catalog-refresh'].disabled, true);
  while (m.timers.length) { m.timers.shift()(); await tick(); }
  assert.deepEqual(actions(m.calls), ['inventory', 'refresh_catalog', 'status', 'status', 'status', 'matches']);
  assert.match(m.nodes['catalog-status'].textContent, /retrieved 2026-11-27T12:00:00Z \(current\)/);
  assert.equal(m.nodes['catalog-refresh'].disabled, false);
  const all = text(m.nodes.results);
  assert.match(all, /claude-x · 2 credential variant\(s\) models\.dev match/);
  assert.match(all, /Provider claude: models\.dev match anthropic \/ claude-x/);
  assert.match(all, /Provider custom: models\.dev match anthropic \/ claude-x/);
  assert.match(all, /Context limit — models\.dev reference: 200000/);
  assert.match(all, /Output limit — models\.dev reference: unknown/);
  assert.match(all, /ambiguous.*none was selected/);
  assert.match(all, /suggestion only.*not applied/);
  assert.match(all, /anthropic \/ x — ID after removing a suffix/);
  assert.match(all, /no models\.dev entry found/);
  assert.ok(all.includes(evil)); assert.ok(!m.nodes.results.children.some(row => row.tag === 'img'));
  assert.match(text(m.nodes.summary), /2 \/ 1 \/ 1 \/ 1/);
  for (const [value, count] of [['exact', 1], ['ambiguous', 1], ['candidate', 1], ['not_found', 1], ['pending', 0], ['', 4]]) {
    m.nodes.match.value = value; m.nodes.match.fire('change');
    assert.equal(m.nodes.results.children.length, count, 'filter ' + value);
  }
  // Forced reload sends force and reports a stale catalog honestly.
  matches.catalog.state = 'stale';
  m.nodes['catalog-refresh'].fire('click'); await tick();
  const last = m.calls.filter(c => c.url.endsWith('/reference')).pop();
  assert.deepEqual(JSON.parse(last.options.body), {action: 'refresh_catalog', force: true});
  while (m.timers.length) { m.timers.shift()(); await tick(); }
  assert.match(m.nodes['catalog-status'].textContent, /stale/);

  // Status checks are bounded even if the job never finishes.
  const stuck = setup({reply: server({inventory, matches, catalog: body => reply(body.action === 'refresh_catalog' ? {token: 'catalog-job'} : {state: 'running'}, body.action === 'refresh_catalog' ? 202 : 200)})});
  await tick();
  let rounds = 0;
  while (stuck.timers.length) { rounds++; stuck.timers.shift()(); await tick(); assert.ok(rounds <= 25, 'unbounded polling'); }
  assert.equal(actions(stuck.calls).filter(a => a === 'status').length, 19);
  assert.equal(actions(stuck.calls).pop(), 'matches');
  assert.match(stuck.nodes['catalog-status'].textContent, /taking long/);

  // A busy single-job slot is retried; failures still show available matches.
  let busy = 0;
  const conflict = setup({reply: server({inventory, matches, catalog: () => ++busy === 1 ? reply({error: 'busy'}, 409) : reply({state: 'fresh'})})});
  await tick(); assert.match(conflict.nodes['catalog-status'].textContent, /waiting/);
  conflict.timers.shift()(); await tick();
  assert.deepEqual(actions(conflict.calls), ['inventory', 'refresh_catalog', 'refresh_catalog', 'matches']);
  const failing = setup({reply: server({inventory, matches, catalog: () => reply({}, 502)})});
  await tick();
  assert.deepEqual(actions(failing.calls), ['inventory', 'refresh_catalog', 'matches']);
  assert.ok(text(failing.nodes.results).includes('models.dev match'));
  assert.match(failing.nodes['catalog-status'].textContent, /could not be refreshed/);
  assert.ok(!text(failing.nodes['catalog-status']).includes('test-key'));
}
function findAll(node, predicate, out = []) {
  if (predicate(node)) out.push(node);
  node.children.forEach(child => findAll(child, predicate, out));
  return out;
}
const button = (node, label) => findAll(node, x => x.tag === 'button' && x.textContent === label)[0];
async function settle() { for (let i = 0; i < 8; i++) await tick(); }

// A fake core config API plus fake plan route; the real plan logic is tested in Go.
async function correctionChecks() {
  const SENTINEL = 'CORE-SENTINEL-KEY';
  const inventory = {credentials: [
    {credential_id: 'k1', provider: 'openai-compatible-acme', auth_kind: 'api_key', models_state: 'known', models: ['m1']},
    {credential_id: 'o1', provider: 'codex', auth_kind: 'oauth', models_state: 'known', models: ['gpt-x']}
  ]};
  const source = {Origin: 'https://models.dev/api.json', RetrievedAt: 't', SHA256: 'h'};
  const exact = {status: 'exact', match: {provider_id: 'vendor', model_id: 'm', rule: 'exact_first_party'}, candidates: []};
  const matches = {catalog: {state: 'fresh', source}, models: [
    {provider: 'openai-compatible-acme', model_id: 'm1', credential_count: 1, match: exact, reference: {source, context_limit: {Present: true, Value: 128000}}},
    {provider: 'codex', model_id: 'gpt-x', credential_count: 1, match: exact, reference: {source, context_limit: {Present: true, Value: 400000}}}
  ]};
  // Raw section text with a secret and an integer beyond JavaScript precision.
  const core = {etag: '"e1"', section: '[{"name":"acme","huge":12345678901234567890,"keys":[{"api-key":"' + SENTINEL + '"}],"models":[{"name":"m1","display-name":"Old"}]}]',
    put: () => reply({status: 'ok'}, 200, {etag: '"e2"'}), plugins: {plugins: []}, metaSync: null, pluginsStatus: 200};
  const planCalls = [], puts = [];
  const proposals = [
    {field: 'max-context-length', current: null, current_present: false, proposed: 128000, status: 'missing'},
    {field: 'display-name', current: 'Old', current_present: true, proposed: 'Model One', status: 'differs'},
    {field: 'input-modalities', current_present: false, status: 'unavailable', reason: 'models.dev lists no modalities'}
  ];
  let readbackClean = true;
  const extra = async (url, options) => {
    if (url === '/v8/management/plugins') return core.pluginsStatus === 200 ? reply(core.plugins) : reply({}, core.pluginsStatus);
    if (url.startsWith('/v8/management/config/plugins/configs/')) return core.metaSync ? reply(core.metaSync) : reply({error: 'not_found'}, 404);
    if (url === '/v8/management/config/api-keys/openai-compatibility' && options.method === 'GET') return reply(core.section, 200, {etag: core.etag});
    if (url === '/v8/management/config/api-keys/openai-compatibility' && options.method === 'PUT') { puts.push(options); return core.put(options); }
    if (url === '/v8/management/config/oauth/settings' && options.method === 'GET') return reply({error: 'not_found'}, 404);
    if (url === '/v8/management/config/config-version') return reply('8', 200, {etag: core.etag});
    if (url === '/v0/management/model-inspector/plan') {
      planCalls.push(options.body);
      const body = JSON.parse(options.body);
      if (body.action === 'propose') return reply({targets: body.targets.map(t => ({provider: t.provider, model_id: t.model_id, path: 'cfg[' + t.model_id + ']', match_status: 'exact', output_limit: 8192, proposals}))});
      const diff = readbackClean && planCalls.filter(b => JSON.parse(b).action === 'apply').length > 1 && !body.changes.some(c => c.expect !== undefined || c.expect_absent) ? [] :
        body.changes.map(c => ({target: c.target, path: 'cfg[' + c.target.model_id + ']', field: c.field, old: null, new: c.delete ? null : c.value}));
      return reply({section_json: '[{"candidate":12345678901234567890,"k":"' + SENTINEL + '"}]', diff, warnings: ['Comments are lost.']});
    }
    return undefined;
  };
  const x = setup({reply: server({inventory, matches, extra})});
  await settle();
  const n = x.nodes;
  // Review one model: missing preselected, differing opt-in, output limit read-only.
  const row = findAll(n.results, node => node.tag === 'details' && node.children[0].textContent.startsWith('m1 '))[0];
  await button(row, 'Review config values').fire('click'); await settle();
  const propose = JSON.parse(planCalls[0]);
  assert.equal(propose.action, 'propose'); assert.equal(propose.kind, 'openai-compatibility');
  assert.ok(planCalls[0].includes('12345678901234567890'), 'section must be passed as raw text');
  const boxes = findAll(n.results, node => node.tag === 'input');
  assert.equal(boxes.length, 2); assert.equal(boxes[0].checked, true); assert.equal(boxes[1].checked, false);
  assert.match(text(n.results), /Context length: not set → 128000 \(missing\)/);
  assert.match(text(n.results), /Display name: "Old" → "Model One" \(configured value differs; tick to overwrite\)/);
  assert.match(text(n.results), /Input modalities: no proposal — models.dev lists no modalities/);
  assert.match(text(n.results), /Output limit: 8192 per models.dev; read-only/);
  button(n.results, 'Queue selected').fire('click');
  assert.equal(n.pending.children.length, 1); assert.match(n['pending-status'].textContent, /1 pending/);

  // Meta Sync in overwrite mode blocks the preview; a failing plugin list blocks too.
  core.plugins = {plugins: [{id: 'model-meta-sync', enabled: true, registered: true}]};
  core.metaSync = {enabled: true, mode: 'always'};
  await n.preview.fire('click'); await settle();
  assert.match(n['apply-status'].textContent, /Model Meta Sync \(model-meta-sync\) is enabled and overwrites/);
  assert.equal(planCalls.length, 1); assert.equal(n.apply.disabled, true);
  core.pluginsStatus = 500;
  await n.preview.fire('click'); await settle();
  assert.match(n['apply-status'].textContent, /cannot be ruled out/);
  core.pluginsStatus = 200; core.metaSync = {enabled: true, mode: 'missing'};

  // Preview computes the candidate but writes nothing.
  await n.preview.fire('click'); await settle();
  const apply = JSON.parse(planCalls[1]);
  assert.equal(apply.action, 'apply');
  assert.deepEqual(apply.changes, [{target: {provider: 'openai-compatible-acme', model_id: 'm1'}, field: 'max-context-length', value: 128000, expect_absent: true}]);
  assert.equal(puts.length, 0); assert.equal(n.apply.disabled, false);
  assert.match(text(n['preview-result']), /cfg\[m1\] · Context length: not set → 128000/);
  assert.match(text(n['preview-result']), /Note: Comments are lost/);

  // Apply: If-Match with the previewed ETag, the exact candidate string, then read-back.
  await n.apply.fire('click'); await settle();
  assert.equal(puts.length, 1);
  assert.equal(puts[0].headers['If-Match'], '"e1"');
  assert.equal(puts[0].body, '[{"candidate":12345678901234567890,"k":"' + SENTINEL + '"}]');
  assert.equal(JSON.parse(planCalls[2]).changes[0].expect_absent, undefined); // read-back check without preconditions
  assert.match(n['apply-status'].textContent, /Saved and read back/);
  assert.equal(n.pending.children.length, 0);
  assert.equal(n.history.children.length, 1); assert.match(text(n.history), /read back/);

  // Undo is queued with a precondition and goes through preview again; a stale ETag stops it.
  button(n.history, 'Queue undo').fire('click');
  core.put = () => reply({error: 'precondition_failed'}, 412);
  readbackClean = false;
  await n.preview.fire('click'); await settle();
  const undo = JSON.parse(planCalls[planCalls.length - 1]).changes[0];
  assert.deepEqual(undo, {target: {provider: 'openai-compatible-acme', model_id: 'm1'}, field: 'max-context-length', expect: 128000, delete: true});
  await n.apply.fire('click'); await settle();
  assert.match(n['apply-status'].textContent, /changed after the preview.*not written/);
  assert.equal(n.history.children.length, 1); assert.equal(n.pending.children.length, 1);

  // Bulk queue covers both section kinds; OAuth settings may not exist yet.
  n['clear-pending'].fire('click');
  readbackClean = true;
  await n['queue-missing'].fire('click'); await settle();
  assert.match(n['apply-status'].textContent, /2 missing value\(s\) queued/);
  const kinds = planCalls.slice(-2).map(b => JSON.parse(b).kind).sort();
  assert.deepEqual(kinds, ['oauth-settings', 'openai-compatibility']);
  assert.equal(JSON.parse(planCalls[planCalls.length - 1]).section !== undefined, true);

  for (const node of Object.values(n)) assert.ok(!text(node).includes(SENTINEL), 'secret rendered');
  await twoSectionChecks(inventory, matches);
}

// The ETag covers the whole file: the second section must be written with the
// ETag returned by the first write, and differing preview ETags abort.
async function twoSectionChecks(inventory, matches) {
  let rev = 1, readsDiffer = false;
  const puts = [];
  const etag = () => '"r' + rev + '"';
  const extra = async (url, options) => {
    if (url === '/v8/management/plugins') return reply({plugins: []});
    if (url === '/v8/management/config/config-version') return reply('8', 200, {etag: readsDiffer ? '"other"' : etag()});
    if (url === '/v8/management/config/oauth/settings' && options.method === 'GET') return reply({error: 'not_found'}, 404);
    if (url.startsWith('/v8/management/config/') && options.method === 'GET') return reply('[]', 200, {etag: etag()});
    if (url.startsWith('/v8/management/config/') && options.method === 'PUT') {
      puts.push(options.headers['If-Match']);
      if (options.headers['If-Match'] !== etag()) return reply({error: 'precondition_failed'}, 412);
      rev++;
      return reply({status: 'ok'}, 200, {etag: etag()});
    }
    if (url === '/v0/management/model-inspector/plan') {
      const body = JSON.parse(options.body);
      if (body.action === 'propose') return reply({targets: body.targets.map(t => ({provider: t.provider, model_id: t.model_id, path: 'p', match_status: 'exact', proposals: [{field: 'max-context-length', current_present: false, proposed: 5, status: 'missing'}]}))});
      const check = !body.changes.some(c => c.expect_absent);
      return reply({section_json: '[]', diff: check ? [] : body.changes.map(c => ({target: c.target, path: 'p', field: c.field, old: null, new: c.value})), warnings: []});
    }
    return undefined;
  };
  const x = setup({reply: server({inventory, matches, extra})});
  await settle();
  await x.nodes['queue-missing'].fire('click'); await settle();
  await x.nodes.preview.fire('click'); await settle();
  await x.nodes.apply.fire('click'); await settle();
  assert.deepEqual(puts, ['"r1"', '"r2"']);
  assert.match(x.nodes['apply-status'].textContent, /Saved and read back/);
  assert.equal(x.nodes.history.children.length, 2);
  // Sections previewed at different revisions are not written at all.
  await x.nodes['queue-missing'].fire('click'); await settle();
  readsDiffer = true;
  await x.nodes.preview.fire('click'); await settle();
  await x.nodes.apply.fire('click'); await settle();
  assert.match(x.nodes['apply-status'].textContent, /changed while the preview was being prepared/);
  assert.equal(puts.length, 2);
}
run().catch(err => { process.stderr.write(String(err.stack || err)); process.exitCode = 1; });
