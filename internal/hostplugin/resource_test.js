'use strict';
// Dependency-free DOM and network harness for the embedded browser script.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const path = require('node:path');
const script = fs.readFileSync(path.join(__dirname, 'resource.js'), 'utf8');
const tick = () => new Promise(resolve => setImmediate(resolve));
async function settle() { for (let i = 0; i < 12; i++) await tick(); }

class Node {
  constructor(tag) { this.tag = tag; this.children = []; this.listeners = {}; this.attributes = {}; this.textContent = ''; this.value = ''; this.hidden = false; this.disabled = false; this.checked = false; this.className = ''; }
  appendChild(child) { this.children.push(child); return child; }
  removeChild(child) { this.children.splice(this.children.indexOf(child), 1); }
  get firstChild() { return this.children[0]; }
  get options() { return this.children; }
  setAttribute(name, value) { this.attributes[name] = String(value); }
  addEventListener(type, fn) { this.listeners[type] = fn; }
  fire(type, event) { assert.ok(this.listeners[type], type); return this.listeners[type](event); }
  click() {}
  set innerHTML(_) { throw new Error('unsafe HTML insertion'); }
  set outerHTML(_) { throw new Error('unsafe HTML insertion'); }
}
function text(node) { return [node.textContent, ...node.children.map(text)].join(' '); }
function findAll(node, predicate, out = []) {
  if (predicate(node)) out.push(node);
  node.children.forEach(child => findAll(child, predicate, out));
  return out;
}
const button = (node, label) => findAll(node, x => x.tag === 'button' && x.textContent === label)[0];
const IDS = ['status', 'results', 'summary', 'search', 'provider', 'kind', 'state', 'match', 'refresh', 'more', 'result-count',
  'model-select', 'prev', 'next', 'model-info', 'strip',
  'reference-start', 'reference-check', 'reference-cancel', 'reference-status', 'reference-result', 'reference-provider', 'reference-model',
  'catalog-status', 'catalog-refresh', 'queue-missing', 'preview', 'clear-pending', 'pending-status', 'pending', 'preview-result', 'apply',
  'backup', 'apply-status', 'history', 'export-history', 'key-box', 'key-input', 'key-submit',
  'import-file', 'import-panel', 'import-summary', 'import-backup', 'import-confirm', 'import-cancel'];
function setup({auth = JSON.stringify({state: {managementKey: 'test-key-NEVER-DISPLAY'}}), reply, throwsStorage = false, downloads = null} = {}) {
  const nodes = Object.fromEntries(IDS.map(id => [id, new Node('div')]));
  nodes['import-backup'].checked = true;
  const calls = [], timers = [];
  const document = {getElementById: id => { assert.ok(nodes[id], id); return nodes[id]; }, createElement: tag => new Node(tag), body: new Node('body')};
  const localStorage = {getItem: key => { assert.equal(key, 'cli-proxy-auth'); if (throwsStorage) throw Error('private'); return auth; }, setItem: () => { throw Error('storage write'); }, removeItem: () => { throw Error('storage write'); }};
  const fetch = async (url, options) => { calls.push({url, options}); return reply(url, options); };
  const context = {document, localStorage, fetch, Date, Set, Map, Promise, Number, setTimeout: fn => timers.push(fn)};
  if (downloads) {
    context.Blob = class { constructor(parts) { downloads.push(parts.join('')); } };
    context.URL = {createObjectURL: () => 'blob:test', revokeObjectURL: () => {}};
  }
  vm.runInNewContext(script, context, {filename: 'resource.js'});
  return {nodes, calls, timers};
}
const ok = data => async () => ({ok: true, status: 200, json: async () => data});
const reply = (data, status = 200, headers = {}) => ({ok: status >= 200 && status < 300, status, headers: {get: name => headers[name.toLowerCase()] || null},
  json: async () => typeof data === 'string' ? JSON.parse(data) : data, text: async () => typeof data === 'string' ? data : JSON.stringify(data)});
const noMatches = {catalog: {state: 'missing', refreshing: false}, models: []};
// Routes requests like the plugin and the core; unknown core paths answer 404.
function server({inventory, matches = noMatches, catalog = () => reply({state: 'fresh'}), reference, extra} = {}) {
  return async (url, options) => {
    if (extra) { const r = await extra(url, options); if (r) return r; }
    if (url.endsWith('/inventory')) return typeof inventory === 'function' ? inventory() : reply(inventory);
    if (url.endsWith('/matches')) return reply(matches);
    if (url.startsWith('/v8/') || url.endsWith('/plan')) return reply({error: 'not_found'}, 404);
    assert.equal(url, '/v0/management/model-inspector/reference');
    const body = JSON.parse(options.body);
    if (body.action === 'refresh_catalog' || (body.action === 'status' && body.token === 'catalog-job')) return catalog(body);
    assert.ok(reference, 'unexpected reference call ' + options.body);
    return reference(body);
  };
}
// Plugin calls other than config/plan, in order.
const actions = calls => calls.filter(c => /model-inspector\/(inventory|matches|reference)$/.test(c.url)).map(c => c.url.endsWith('/reference') ? JSON.parse(c.options.body).action : c.url.split('/').pop());
const choose = async (n, provider, model) => { n['model-select'].value = provider + '\u0000' + model; n['model-select'].fire('change'); await settle(); };
const cardText = (n, i) => text(n.strip.children[i]);

async function run() {
  const evil = '<img src=x onerror=alert(1)>';
  const data = {credentials: [
    {credential_id: 'id-a', provider: evil, auth_kind: 'oauth', models: [evil, 'shared', 'shared'], models_state: 'partial'},
    {credential_id: 'id-b', provider: 'provider-b', auth_kind: 'api_key', models: ['shared', 'other'], models_state: 'known'},
    {credential_id: 'id-c', provider: 'provider-b', auth_kind: 'unknown', auth_kind_conflict: true, models: [], models_state: 'unknown'},
    {credential_id: 'id-d', provider: 'provider-b', auth_kind: 'oauth', models: [], models_state: 'known'}
  ]};
  const {nodes: n, calls} = setup({reply: server({inventory: data})});
  await settle();
  assert.deepEqual(actions(calls), ['inventory', 'refresh_catalog', 'matches']);
  assert.equal(calls[0].url, '/v0/management/model-inspector/inventory');
  const opts = calls[0].options;
  assert.equal(opts.method, 'GET'); assert.equal(opts.mode, 'same-origin'); assert.equal(opts.redirect, 'error');
  assert.equal(opts.cache, 'no-store'); assert.equal(opts.referrerPolicy, 'no-referrer');
  assert.equal(opts.headers.Authorization, 'Bearer test-key-NEVER-DISPLAY');
  const refreshCall = calls.find(c => c.url.endsWith('/reference'));
  assert.equal(refreshCall.options.method, 'POST'); assert.equal(refreshCall.options.body, '{"action":"refresh_catalog"}');
  assert.ok(calls.every(c => c.options.redirect === 'error' && c.options.headers.Authorization === 'Bearer test-key-NEVER-DISPLAY'));
  assert.match(n['catalog-status'].textContent, /not loaded.*Reload/);
  assert.match(n.status.textContent, /unknown/);
  assert.match(text(n.summary), /4/);
  // Picker: one entry per provider-model pair, sorted by model then provider.
  assert.equal(n['model-select'].children.length, 4);
  assert.equal(n['result-count'].textContent, 'Model 1 of 4.');
  assert.ok(text(n['model-info']).includes(evil));
  assert.match(text(n['model-info']), /native model ID/);
  assert.equal(n.strip.children.length, 3);
  assert.match(cardText(n, 0), /Current.*alias|Current/);
  assert.match(cardText(n, 2), /Core catalog unavailable/);
  for (const node of Object.values(n)) assert.ok(!findAll(node, x => x.tag === 'img').length);
  assert.equal(n.prev.disabled, true); assert.equal(n.next.disabled, false);
  n.next.fire('click'); await settle();
  assert.equal(n['result-count'].textContent, 'Model 2 of 4.'); assert.match(text(n['model-info']), /^ *other · provider-b/);
  n.search.value = 'shared'; n.search.fire('input');
  assert.equal(n['model-select'].children.length, 2);
  n.kind.value = 'api_key'; n.kind.fire('change');
  assert.equal(n['model-select'].children.length, 1);
  n.search.value = ''; n.search.fire('input'); n.kind.value = ''; n.kind.fire('change');
  // Credentials list keeps its filters.
  assert.equal(n.results.children.length, 4);
  assert.match(text(n.results), /No models reported in this known list/);
  assert.match(text(n.results), /not known to be complete/);
  assert.match(text(n.results), /Unknown \(conflicting host auth types\)/);
  n.provider.value = 'provider-b'; n.provider.fire('change'); assert.equal(n.results.children.length, 3);
  n.state.value = 'unknown'; n.state.fire('change'); assert.equal(n.results.children.length, 1);
  assert.equal(n['model-select'].children.length, 0); assert.match(n['result-count'].textContent, /No model matches/);
  await n.refresh.fire('click'); await settle();
  for (const node of Object.values(n)) assert.ok(!text(node).includes('test-key-NEVER-DISPLAY'));

  for (const auth of [null, '{bad json', 'enc::v2::obfuscated-by-web-ui', JSON.stringify({state: {managementKey: ''}})]) {
    const x = setup({auth, reply: () => { throw Error('must not fetch'); }}); await tick();
    assert.equal(x.calls.length, 0); assert.match(x.nodes.status.textContent, /authentication is unavailable/);
    assert.equal(x.nodes['key-box'].hidden, false);
  }
  // Without a host key, a typed key is used, kept in memory only and dropped on 401.
  let typedStatus = 200;
  const typed = setup({auth: null, reply: server({inventory: () => typedStatus === 200 ? reply(data) : reply({}, typedStatus)})});
  await tick();
  typed.nodes['key-input'].value = '  typed-key-NEVER-DISPLAY ';
  typed.nodes['key-submit'].fire('click'); await settle();
  assert.equal(typed.calls[0].options.headers.Authorization, 'Bearer typed-key-NEVER-DISPLAY');
  assert.equal(typed.nodes['key-input'].value, ''); assert.equal(typed.nodes['key-box'].hidden, true);
  assert.ok(typed.nodes['model-select'].children.length > 0);
  typedStatus = 401;
  await typed.nodes.refresh.fire('click'); await settle();
  assert.match(typed.nodes.status.textContent, /authentication failed/); assert.equal(typed.nodes['key-box'].hidden, false);
  const before = typed.calls.length;
  await typed.nodes.refresh.fire('click'); await settle();
  assert.equal(typed.calls.length, before, 'rejected key must not be reused');
  for (const node of Object.values(typed.nodes)) assert.ok(!text(node).includes('typed-key'), 'typed key rendered');
  typed.nodes['key-submit'].fire('click'); await tick();
  assert.equal(typed.calls.length, before, 'empty key must not trigger a request');
  const inaccessible = setup({throwsStorage: true, reply: () => { throw Error('must not fetch'); }}); await tick();
  assert.equal(inaccessible.calls.length, 0); assert.match(inaccessible.nodes.status.textContent, /authentication is unavailable/);
  for (const status of [401, 403]) {
    const x = setup({reply: async () => ({status, ok: false})}); await settle();
    assert.match(x.nodes.status.textContent, /authentication failed/); assert.ok(!text(x.nodes.status).includes('test-key'));
  }
  for (const r of [async () => { throw Error('test-key-NEVER-DISPLAY'); }, async () => ({ok: false, status: 502}), ok({credentials: 'bad'})]) {
    const x = setup({reply: r}); await settle(); assert.match(x.nodes.status.textContent, /could not be loaded/); assert.ok(!text(x.nodes.status).includes('test-key'));
  }
  let attempt = 0;
  const retry = setup({reply: server({inventory: () => ++attempt === 2 ? {ok: false, status: 401} : reply(data)})});
  await settle(); assert.ok(retry.nodes['model-select'].children.length > 0);
  await retry.nodes.refresh.fire('click'); await settle();
  assert.equal(retry.nodes['model-select'].children.length, 0); assert.equal(retry.nodes.summary.children.length, 0);
  assert.equal(retry.nodes.strip.children.length, 0);
  assert.equal(retry.nodes.provider.children.length, 1); assert.match(retry.nodes.status.textContent, /authentication failed/);
  await retry.nodes.refresh.fire('click'); await settle(); assert.ok(retry.nodes['model-select'].children.length > 0);

  await manualReferenceChecks(data, evil);
  const start = process.hrtime.bigint();
  await matchingChecks(evil);
  await aliasChecks();
  await correctionChecks();
  await twoSectionChecks();
  await importChecks();
  const many = setup({reply: server({inventory: {credentials: [{credential_id: 'id', provider: 'p', auth_kind: 'api_key', models_state: 'known', models: Array.from({length: 505}, (_, i) => 'model-' + i)}]}})});
  await settle(); assert.equal(many.nodes['model-select'].children.length, 505);
  const initialMs = Number(process.hrtime.bigint() - start) / 1e6;
  const searchStart = process.hrtime.bigint();
  many.nodes.search.value = 'model-504'; many.nodes.search.fire('input');
  const searchMs = Number(process.hrtime.bigint() - searchStart) / 1e6;
  assert.equal(many.nodes['model-select'].children.length, 1);
  process.stdout.write(`all browser-script behavior checks passed; 505 synthetic models in simulated DOM: checks ${initialMs.toFixed(1)} ms, search ${searchMs.toFixed(1)} ms`);
}

async function manualReferenceChecks(data, evil) {
  const refData = {provider_id: evil, model_id: 'model', source: {Origin: 'models.dev', RetrievedAt: '2026-01-01', SHA256: 'hash'}, context_limit: {Present: true, Value: 0}, input_limit: {Present: false}, output_limit: {Present: true, Value: 42}, reasoning: {Present: true, Value: false}};
  const ref = setup({reply: server({inventory: data, reference: body => reply(body.action === 'start' ? {token: 'job-token'} : {state: 'complete', result: refData})})});
  await settle(); assert.deepEqual(actions(ref.calls), ['inventory', 'refresh_catalog', 'matches']); // no manual lookup on load
  ref.nodes['reference-provider'].value = evil; ref.nodes['reference-model'].value = 'model';
  await ref.nodes['reference-start'].fire('click'); await settle();
  assert.deepEqual(actions(ref.calls).slice(3), ['start', 'status']);
  const startCall = ref.calls.filter(c => c.url.endsWith('/reference'))[1];
  assert.equal(JSON.parse(startCall.options.body).provider_id, evil);
  const r = text(ref.nodes['reference-result']);
  assert.match(r, /Context limit — models.dev reference: 0/);
  assert.match(r, /Reasoning — models.dev reference: false/);
  assert.match(r, /not present in reference/);
  assert.ok(r.includes(evil)); assert.ok(!r.includes('test-key'));
  assert.equal(ref.nodes['reference-start'].disabled, false);
  let cancelled = false;
  const pending = setup({reply: server({inventory: data, reference: body => {
    if (body.action === 'cancel') cancelled = true;
    return reply(body.action === 'start' ? {token: 'job'} : {state: cancelled ? 'cancelled' : 'running'});
  }})});
  await settle(); pending.nodes['reference-provider'].value = 'alpha'; pending.nodes['reference-model'].value = 'chat-mini';
  await pending.nodes['reference-start'].fire('click'); await settle();
  assert.equal(pending.nodes['reference-start'].disabled, true); assert.equal(pending.timers.length, 0);
  assert.equal(pending.nodes['reference-check'].disabled, false);
  await pending.nodes['reference-check'].fire('click'); await settle();
  assert.match(pending.nodes['reference-status'].textContent, /still running/);
  await pending.nodes['reference-cancel'].fire('click'); await settle();
  assert.equal(cancelled, true); assert.match(pending.nodes['reference-status'].textContent, /cancelled/);
}

async function matchingChecks(evil) {
  const inventory = {credentials: [
    {credential_id: 'id-1', provider: 'claude', auth_kind: 'api_key', models_state: 'known', models: ['claude-x', 'shared', 'x-thinking', 'nothing']},
    {credential_id: 'id-2', provider: 'custom', auth_kind: 'api_key', models_state: 'known', models: ['claude-x']}
  ]};
  const source = {Origin: 'models.dev', RetrievedAt: '2026-11-27T12:00:00Z', SHA256: 'abc'};
  const exact = {status: 'exact', match: {provider_id: 'anthropic', model_id: 'claude-x', rule: 'exact_first_party'}, candidates: []};
  const matches = {catalog: {state: 'fresh', refreshing: false, source}, models: [
    {provider: 'claude', model_id: 'claude-x', credential_count: 1, match: exact, reference: {source, provider_id: 'anthropic', model_id: 'claude-x', context_limit: {Present: true, Value: 200000}, output_limit: {Present: false}}},
    {provider: 'custom', model_id: 'claude-x', credential_count: 1, match: {status: 'exact', match: {provider_id: 'anthropic', model_id: 'Claude-X', rule: 'exact_case_insensitive'}, candidates: []}, reference: {source, provider_id: 'anthropic', model_id: 'Claude-X', context_limit: {Present: true, Value: 200000}}},
    {provider: 'claude', model_id: 'shared', credential_count: 1, match: {status: 'ambiguous', candidates: [{provider_id: 'a', model_id: 'shared', rule: 'exact_first_party'}, {provider_id: evil, model_id: 'shared', rule: 'exact_first_party'}]}},
    {provider: 'claude', model_id: 'x-thinking', credential_count: 1, match: {status: 'candidate', candidates: [{provider_id: 'anthropic', model_id: 'x', rule: 'strip_suffix'}]}},
    {provider: 'claude', model_id: 'nothing', credential_count: 1, match: {status: 'not_found', candidates: []}}
  ]};
  const core = {channel: 'claude', models: [{id: 'claude-x', context_length: 1000000, max_completion_tokens: 64000, display_name: 'Claude X'}]};
  let checks = 0;
  const extra = async url => url === '/v8/management/routing/model-definitions/claude' ? reply(core) : undefined;
  const m = setup({reply: server({inventory, matches, extra, catalog: body => {
    if (body.action === 'refresh_catalog') return reply({token: 'catalog-job', state: 'running'}, 202);
    return reply({state: ++checks < 3 ? 'running' : 'complete'});
  }})});
  await settle();
  assert.deepEqual(actions(m.calls), ['inventory', 'refresh_catalog']);
  assert.match(m.nodes['catalog-status'].textContent, /Downloading/);
  assert.equal(m.nodes['catalog-refresh'].disabled, true);
  while (m.timers.length) { m.timers.shift()(); await settle(); }
  assert.deepEqual(actions(m.calls), ['inventory', 'refresh_catalog', 'status', 'status', 'status', 'matches']);
  assert.match(m.nodes['catalog-status'].textContent, /retrieved 2026-11-27T12:00:00Z \(current\)/);
  assert.equal(m.nodes['catalog-refresh'].disabled, false);
  // First pair: claude-x at claude; three cards side by side.
  assert.match(text(m.nodes['model-info']), /models\.dev: anthropic \/ claude-x \(exact ID at the only first-party/);
  assert.match(cardText(m.nodes, 0), /Not editable/);
  assert.match(cardText(m.nodes, 1), /Vendor.*Context length 200000/);
  assert.match(cardText(m.nodes, 2), /Core model definition for channel claude.*Context length 1000000.*Output limit 64000.*Display name Claude X/);
  assert.equal(m.calls.filter(c => c.url.endsWith('/model-definitions/claude')).length, 1);
  await choose(m.nodes, 'custom', 'claude-x');
  assert.match(text(m.nodes['model-info']), /Claude-X \(same ID up to letter case/);
  assert.match(cardText(m.nodes, 2), /Not in the core catalog for channel custom|Core catalog unavailable/);
  await choose(m.nodes, 'claude', 'shared');
  assert.match(text(m.nodes['model-info']), /ambiguous.*Suggestions only, not used: a \/ shared/);
  assert.ok(text(m.nodes['model-info']).includes(evil));
  assert.match(cardText(m.nodes, 1), /No exact models\.dev match/);
  assert.equal(m.calls.filter(c => c.url.endsWith('/model-definitions/claude')).length, 1, 'core catalog cached per load');
  assert.match(text(m.nodes.summary), /2 \/ 1 \/ 1 \/ 1/);
  for (const [value, count] of [['exact', 2], ['ambiguous', 1], ['candidate', 1], ['not_found', 1], ['pending', 0], ['', 5]]) {
    m.nodes.match.value = value; m.nodes.match.fire('change');
    assert.equal(m.nodes['model-select'].children.length, count, 'filter ' + value);
  }
  // Forced reload sends force and reports a stale catalog honestly.
  matches.catalog.state = 'stale';
  m.nodes['catalog-refresh'].fire('click'); await settle();
  const last = m.calls.filter(c => c.url.endsWith('/reference')).pop();
  assert.deepEqual(JSON.parse(last.options.body), {action: 'refresh_catalog', force: true});
  while (m.timers.length) { m.timers.shift()(); await settle(); }
  assert.match(m.nodes['catalog-status'].textContent, /stale/);
  // Status checks are bounded even if the job never finishes.
  const stuck = setup({reply: server({inventory, matches, catalog: body => reply(body.action === 'refresh_catalog' ? {token: 'catalog-job'} : {state: 'running'}, body.action === 'refresh_catalog' ? 202 : 200)})});
  await settle();
  let rounds = 0;
  while (stuck.timers.length) { rounds++; stuck.timers.shift()(); await settle(); assert.ok(rounds <= 25, 'unbounded polling'); }
  assert.equal(actions(stuck.calls).filter(a => a === 'status').length, 19);
  assert.equal(actions(stuck.calls).pop(), 'matches');
  assert.match(stuck.nodes['catalog-status'].textContent, /taking long/);
  // A busy single-job slot is retried; failures still show available matches.
  let busy = 0;
  const conflict = setup({reply: server({inventory, matches, catalog: () => ++busy === 1 ? reply({error: 'busy'}, 409) : reply({state: 'fresh'})})});
  await settle(); assert.match(conflict.nodes['catalog-status'].textContent, /waiting/);
  conflict.timers.shift()(); await settle();
  assert.deepEqual(actions(conflict.calls), ['inventory', 'refresh_catalog', 'refresh_catalog', 'matches']);
  const failing = setup({reply: server({inventory, matches, catalog: () => reply({}, 502)})});
  await settle();
  assert.deepEqual(actions(failing.calls), ['inventory', 'refresh_catalog', 'matches']);
  assert.match(text(failing.nodes['model-info']), /models\.dev match/);
  assert.match(failing.nodes['catalog-status'].textContent, /could not be refreshed/);
}

// A global OAuth alias is reconstructed from oauth.model-alias; vendor and
// core values are looked up by the upstream name.
async function aliasChecks() {
  const inventory = {credentials: [{credential_id: 'o1', provider: 'claude', auth_kind: 'oauth', models_state: 'known', models: ['my-sonnet']}]};
  const planBodies = [];
  const extra = async (url, options) => {
    if (url === '/v8/management/config/oauth/model-alias') return reply({Claude: [{name: 'claude-sonnet-x', alias: 'my-sonnet', fork: true}, {name: 'other', alias: 'else'}]});
    if (url === '/v8/management/config/oauth/settings') return reply('{}', 200, {etag: '"e"'});
    if (url === '/v8/management/routing/model-definitions/claude') return reply({models: [{id: 'claude-sonnet-x', context_length: 1000000, thinking: {levels: ['low', 'high']}}]});
    if (url.endsWith('/plan')) {
      planBodies.push(JSON.parse(options.body));
      return reply({targets: [{provider: 'claude', model_id: 'my-sonnet', path: 'oauth.settings.claude[name=my-sonnet]', match_id: 'claude-sonnet-x', match_status: 'exact',
        reference: {provider_id: 'anthropic', model_id: 'claude-sonnet-x', rule: 'exact_first_party'},
        reference_values: {source: {RetrievedAt: 't'}, provider_id: 'anthropic', model_id: 'claude-sonnet-x', context_limit: {Present: true, Value: 900000}},
        proposals: [{field: 'max-context-length', current: null, current_present: false, proposed: 900000, status: 'missing'}]}]});
    }
    return undefined;
  };
  const x = setup({reply: server({inventory, extra})});
  await settle();
  assert.deepEqual(planBodies[0].targets, [{provider: 'claude', model_id: 'my-sonnet', match_id: 'claude-sonnet-x'}]);
  assert.match(text(x.nodes['model-info']), /global alias oauth\.model-alias\/claude: claude-sonnet-x → my-sonnet \(fork: original also listed\)/);
  assert.match(cardText(x.nodes, 0), /Context length not set \(core default: 1000000\)/);
  assert.match(cardText(x.nodes, 1), /anthropic \/ claude-sonnet-x.*Context length 900000/);
  assert.match(cardText(x.nodes, 2), /Thinking levels low, high/);
  // Only the context length is editable for OAuth.
  assert.equal(findAll(x.nodes.strip.children[0], node => node.tag === 'input').length, 1);
}

// A fake core config API plus fake plan route; the real plan logic is tested in Go.
async function correctionChecks() {
  const SENTINEL = 'CORE-SENTINEL-KEY';
  const inventory = {credentials: [
    {credential_id: 'k1', provider: 'openai-compatible-acme', auth_kind: 'api_key', models_state: 'known', models: ['m1']},
    {credential_id: 'o1', provider: 'codex', auth_kind: 'oauth', models_state: 'known', models: ['gpt-x']}
  ]};
  const source = {Origin: 'models.dev', RetrievedAt: 't', SHA256: 'h'};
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
      if (body.action === 'propose') return reply({targets: body.targets.map(t => ({provider: t.provider, model_id: t.model_id, path: 'cfg[' + t.model_id + ']', match_status: 'exact', proposals}))});
      const diff = readbackClean && planCalls.filter(b => JSON.parse(b).action === 'apply').length > 1 && !body.changes.some(c => c.expect !== undefined || c.expect_absent) ? [] :
        body.changes.map(c => ({target: c.target, path: 'cfg[' + c.target.model_id + ']', field: c.field, old: null, new: c.delete ? null : c.value}));
      return reply({section_json: '[{"candidate":12345678901234567890,"k":"' + SENTINEL + '"}]', diff, warnings: ['Comments are lost.']});
    }
    return undefined;
  };
  const x = setup({reply: server({inventory, matches, extra})});
  await settle();
  const n = x.nodes;
  await choose(n, 'openai-compatible-acme', 'm1');
  const propose = JSON.parse(planCalls[planCalls.length - 1]);
  assert.equal(propose.action, 'propose'); assert.equal(propose.kind, 'openai-compatibility');
  assert.ok(planCalls[planCalls.length - 1].includes('12345678901234567890'), 'section must be passed as raw text');
  assert.match(cardText(n, 0), /Config value; edits are queued automatically/);
  assert.match(cardText(n, 0), /Context length not set/);
  assert.match(cardText(n, 0), /Display name Old/);
  assert.match(cardText(n, 0), /Output limit — The core config has no output-limit field/);
  assert.match(text(n['model-info']), /Config entry: cfg\[m1\]/);
  const inputs = () => findAll(n.strip.children[0], node => node.tag === 'input');
  // context, display name and 5 input modalities (the fake proposes three fields)
  assert.equal(inputs().length, 7);
  // Editing queues the change; the old value is struck through; revert unqueues.
  const contextInput = () => inputs()[0];
  contextInput().value = '128000'; contextInput().fire('change');
  assert.equal(n.pending.children.length, 1); assert.match(n['pending-status'].textContent, /1 pending/);
  const old = findAll(n.strip, node => node.tag === 'del')[0];
  assert.equal(old.className, 'old'); assert.equal(old.textContent, 'not set');
  assert.match(cardText(n, 0), /→ 128000/);
  button(n.strip, '↺ Revert').fire('click');
  assert.equal(n.pending.children.length, 0); assert.equal(findAll(n.strip, node => node.tag === 'del').length, 0);
  contextInput().value = 'abc'; contextInput().fire('change');
  assert.equal(n.pending.children.length, 0); assert.match(n['apply-status'].textContent, /whole number/);
  contextInput().value = '128000'; contextInput().fire('change');
  // Setting the configured value again unqueues.
  const nameInput = inputs()[1];
  nameInput.value = 'New'; nameInput.fire('change'); assert.equal(n.pending.children.length, 2);
  inputs()[1].value = 'Old'; inputs()[1].fire('change'); assert.equal(n.pending.children.length, 1);

  // Meta Sync in overwrite mode blocks the preview; a failing plugin list blocks too.
  const plansBefore = planCalls.length;
  core.plugins = {plugins: [{id: 'model-meta-sync', enabled: true, registered: true}]};
  core.metaSync = {enabled: true, mode: 'always'};
  await n.preview.fire('click'); await settle();
  assert.match(n['apply-status'].textContent, /Model Meta Sync \(model-meta-sync\) is enabled and overwrites/);
  assert.equal(planCalls.length, plansBefore); assert.equal(n.apply.disabled, true);
  core.pluginsStatus = 500;
  await n.preview.fire('click'); await settle();
  assert.match(n['apply-status'].textContent, /cannot be ruled out/);
  core.pluginsStatus = 200; core.metaSync = {enabled: true, mode: 'missing'};

  // Preview computes the candidate but writes nothing.
  await n.preview.fire('click'); await settle();
  const apply = JSON.parse(planCalls[planCalls.length - 1]);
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

  // Vendor value button and modality checkboxes queue with preconditions.
  n['clear-pending'].fire('click');
  button(n.strip, 'Use vendor value').fire('click');
  findAll(n.strip.children[0], node => node.tag === 'input' && node.attributes['aria-label'] === 'Input modalities image')[0].checked = true;
  findAll(n.strip.children[0], node => node.tag === 'input' && node.attributes['aria-label'] === 'Input modalities image')[0].fire('change');
  readbackClean = true; core.put = () => reply({status: 'ok'}, 200, {etag: '"e2"'});
  await n.preview.fire('click'); await settle();
  assert.deepEqual(JSON.parse(planCalls[planCalls.length - 1]).changes, [
    {target: {provider: 'openai-compatible-acme', model_id: 'm1'}, field: 'max-context-length', value: 128000, expect_absent: true},
    {target: {provider: 'openai-compatible-acme', model_id: 'm1'}, field: 'input-modalities', value: ['image'], expect_absent: true}]);
  // Clearing a configured value queues its removal.
  n['clear-pending'].fire('click');
  inputs()[1].value = ''; inputs()[1].fire('change');
  assert.match(text(n.pending), /Display name → remove/);

  // Bulk queue covers both section kinds; OAuth settings may not exist yet.
  n['clear-pending'].fire('click');
  await n['queue-missing'].fire('click'); await settle();
  assert.match(n['apply-status'].textContent, /2 missing value\(s\) queued/);
  const kinds = planCalls.slice(-2).map(b => JSON.parse(b).kind).sort();
  assert.deepEqual(kinds, ['oauth-settings', 'openai-compatibility']);
  for (const node of Object.values(n)) assert.ok(!text(node).includes(SENTINEL), 'secret rendered');
}

// The ETag covers the whole file: the second section must be written with the
// ETag returned by the first write, and differing preview ETags abort.
async function twoSectionChecks() {
  const inventory = {credentials: [
    {credential_id: 'k1', provider: 'openai-compatible-acme', auth_kind: 'api_key', models_state: 'known', models: ['m1']},
    {credential_id: 'o1', provider: 'codex', auth_kind: 'oauth', models_state: 'known', models: ['gpt-x']}
  ]};
  const exact = {status: 'exact', match: {provider_id: 'vendor', model_id: 'm', rule: 'exact_first_party'}, candidates: []};
  const matches = {catalog: {state: 'fresh', source: {RetrievedAt: 't'}}, models: [
    {provider: 'openai-compatible-acme', model_id: 'm1', match: exact}, {provider: 'codex', model_id: 'gpt-x', match: exact}]};
  let rev = 1, readsDiffer = false;
  const puts = [];
  const etag = () => '"r' + rev + '"';
  const extra = async (url, options) => {
    if (url === '/v8/management/plugins') return reply({plugins: []});
    if (url === '/v8/management/config/config-version') return reply('8', 200, {etag: readsDiffer ? '"other"' : etag()});
    if (url === '/v8/management/config/oauth/settings' && options.method === 'GET') return reply({error: 'not_found'}, 404);
    if (url.startsWith('/v8/management/config/') && !url.includes('model-alias') && options.method === 'GET') return reply('[]', 200, {etag: etag()});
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

// Whole-file import: summary first, backup download, PUT config.yaml with If-Match.
async function importChecks() {
  const SENTINEL = 'IMPORT-SENTINEL-KEY';
  const current = 'api-keys:\n  claude:\n    - api-key: ' + SENTINEL + '\nrouting:\n  strategy: x\nplugins: {}\n';
  const incoming = 'api-keys:\n  claude:\n    - api-key: ' + SENTINEL + '\nrouting:\n  strategy: y\nnew-section: 1\n';
  let putStatus = 200, putBody = {status: 'ok'};
  const puts = [];
  const extra = async (url, options) => {
    if (url !== '/v8/management/config.yaml') return undefined;
    if (options.method === 'GET') return reply(current, 200, {etag: '"y1"'});
    puts.push(options);
    return reply(putBody, putStatus);
  };
  const inventory = {credentials: []};
  const file = (content, name = 'cfg.yaml', size = content.length) => ({name, size, text: async () => content});
  const pick = async (x, f) => { x.nodes['import-file'].files = [f]; x.nodes['import-file'].value = 'C:\\fakepath\\' + f.name; await x.nodes['import-file'].fire('change'); await settle(); };

  const downloads = [];
  const x = setup({reply: server({inventory, extra}), downloads});
  await settle();
  const n = x.nodes;
  await pick(x, file(incoming));
  assert.equal(n['import-panel'].hidden, false); assert.equal(n['import-file'].value, '');
  assert.match(text(n['import-summary']), /sections only in the file: new-section/);
  assert.match(text(n['import-summary']), /would be removed: plugins/);
  assert.equal(n['import-confirm'].disabled, false);
  assert.equal(puts.length, 0, 'nothing written before confirmation');
  // Backup download first, then PUT with If-Match and the exact file text.
  const loadsBefore = x.calls.filter(c => c.url.endsWith('/inventory')).length;
  await n['import-confirm'].fire('click'); await settle();
  assert.deepEqual(downloads, [current]);
  assert.equal(puts.length, 1);
  assert.equal(puts[0].headers['If-Match'], '"y1"'); assert.equal(puts[0].headers['Content-Type'], 'application/yaml');
  assert.equal(puts[0].body, incoming);
  assert.match(n['apply-status'].textContent, /Config replaced/);
  assert.equal(n['import-panel'].hidden, true);
  assert.equal(x.calls.filter(c => c.url.endsWith('/inventory')).length, loadsBefore + 1, 'page reloads after import');
  // Stale ETag and core validation errors are reported; nothing else happens.
  putStatus = 412;
  await pick(x, file(incoming)); await n['import-confirm'].fire('click'); await settle();
  assert.match(n['apply-status'].textContent, /changed after the file was checked/);
  putStatus = 422; putBody = {error: 'invalid_config', message: 'yaml: line 3: bad'};
  await pick(x, file(incoming)); await n['import-confirm'].fire('click'); await settle();
  assert.match(n['apply-status'].textContent, /rejected the file \(HTTP 422\): yaml: line 3: bad/);
  assert.equal(n['import-confirm'].disabled, false);
  // Files that are empty, too large or not YAML-like are refused before any write.
  const writes = puts.length;
  await pick(x, file('', 'empty.yaml', 0));
  assert.match(text(n['import-summary']), /between 1 byte and 8 MB/); assert.equal(n['import-confirm'].disabled, true);
  await pick(x, file('x', 'big.yaml', 9 << 20));
  assert.match(text(n['import-summary']), /between 1 byte and 8 MB/);
  await pick(x, file('just text', 'notes.txt'));
  assert.match(text(n['import-summary']), /does not look like a config/); assert.equal(n['import-confirm'].disabled, true);
  n['import-cancel'].fire('click'); assert.equal(n['import-panel'].hidden, true);
  assert.equal(puts.length, writes);
  for (const node of Object.values(n)) assert.ok(!text(node).includes(SENTINEL), 'config secret rendered');
  // Without download support the import stops unless the backup is unticked.
  const plain = setup({reply: server({inventory, extra})});
  await settle(); putStatus = 200; putBody = {status: 'ok'};
  await pick(plain, file(incoming));
  await plain.nodes['import-confirm'].fire('click'); await settle();
  assert.match(plain.nodes['apply-status'].textContent, /backup download is not available.*nothing was imported/);
  assert.equal(puts.length, writes);
  plain.nodes['import-backup'].checked = false;
  await plain.nodes['import-confirm'].fire('click'); await settle();
  assert.equal(puts.length, writes + 1);
}

run().catch(err => { process.stderr.write(String(err.stack || err)); process.exitCode = 1; });
