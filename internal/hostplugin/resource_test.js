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
  constructor(tag) { this.tag = tag; this.children = []; this.listeners = {}; this.attributes = {}; this.textContent = ''; this.value = ''; this.hidden = false; this.disabled = false; this.checked = false; this.className = ''; this.label = ''; this.style = {props: {}, setProperty(k, v) { this.props[k] = v; }}; }
  appendChild(child) { this.children.push(child); return child; }
  removeChild(child) { this.children.splice(this.children.indexOf(child), 1); }
  get firstChild() { return this.children[0]; }
  insertBefore(child, ref) { const i = this.children.indexOf(ref); this.children.splice(i < 0 ? this.children.length : i, 0, child); return child; }
  get options() { return this.children; }
  setAttribute(name, value) { this.attributes[name] = String(value); }
  removeAttribute(name) { delete this.attributes[name]; }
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
const IDS = ['status', 'results', 'summary', 'search', 'provider-tabs', 'kind', 'state', 'match', 'refresh', 'more', 'result-count',
  'model-select', 'prev', 'next', 'model-info', 'strip', 'ecpa',
  'reference-start', 'reference-check', 'reference-cancel', 'reference-status', 'reference-result', 'reference-provider', 'reference-model',
  'catalog-status', 'catalog-refresh', 'queue-missing', 'preview', 'clear-pending', 'pending-status', 'pending', 'pending-details', 'preview-result', 'apply',
  'backup', 'apply-status', 'history', 'export-history', 'key-box', 'key-input', 'key-submit',
  'import-file', 'import-panel', 'import-summary', 'import-backup', 'import-confirm', 'import-cancel', 'zoom-out', 'zoom-in', 'theme-toggle'];
function setup({auth = JSON.stringify({state: {managementKey: 'test-key-NEVER-DISPLAY'}}), reply, throwsStorage = false, throwsWrite = false, downloads = null, picker = null, viewPrefs = null, hash = '', opened = null, clipboard = null} = {}) {
  const nodes = Object.fromEntries(IDS.map(id => [id, new Node('div')]));
  nodes['import-backup'].checked = true;
  // Short timers (polling, downloads) run through timers; the 10-minute screening chain goes to longTimers.
  const calls = [], timers = [], longTimers = [];
  const root = new Node('html');
  const document = {getElementById: id => { assert.ok(nodes[id], id); return nodes[id]; }, createElement: tag => new Node(tag), body: new Node('body'), documentElement: root};
  const bodyClasses = [];
  document.body.classList = {add: c => bodyClasses.push(c)};
  // Only the view preference may be written; any other write is recorded and fails.
  const viewStore = viewPrefs === null ? {} : {'model-inspector.view': viewPrefs}, storageWrites = [], badWrites = [];
  const localStorage = {
    getItem: key => key === 'cli-proxy-auth' ? (throwsStorage ? (() => { throw Error('private'); })() : auth) : (throwsStorage ? (() => { throw Error('private'); })() : viewStore[key] === undefined ? null : viewStore[key]),
    setItem: (key, value) => { if (key !== 'model-inspector.view') { badWrites.push(key); throw Error('storage write'); } if (throwsWrite) throw Error('quota'); viewStore[key] = value; storageWrites.push(value); },
    removeItem: () => { throw Error('storage write'); }};
  const fetch = async (url, options) => { calls.push({url, options}); return reply(url, options); };
  const context = {document, localStorage, fetch, Date, Set, Map, Promise, Number, setTimeout: (fn, ms) => (ms >= 60000 ? longTimers : timers).push(fn), showSaveFilePicker: picker, location: {href: 'http://host/v0/resource/plugins/model-inspector/index' + hash, hash}, window: {open: (url, target, features) => { if (opened) opened.push({url, target, features}); }}, navigator: {clipboard: clipboard || {writeText: async () => { throw Error('denied'); }}}};
  if (downloads) {
    context.Blob = class { constructor(parts) { downloads.push(parts.join('')); } };
    context.URL = {createObjectURL: () => 'blob:test', revokeObjectURL: () => {}};
  }
  vm.runInNewContext(script, context, {filename: 'resource.js'});
  return {nodes, calls, timers, longTimers, root, viewStore, storageWrites, badWrites, bodyClasses};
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
const optionCount = select => findAll(select, x => x.tag === 'option').length;
// Change rows of the grouped pending list: plain list items; group rows carry the 'pending-group' class.
const changeRows = list => findAll(list, x => x.tag === 'li' && x.className === '');
const tab = (n, label) => findAll(n['provider-tabs'], x => x.tag === 'button' && text(x).includes(label))[0];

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
  assert.equal(optionCount(n['model-select']), 4);
  // Picker grouped by provider (optgroups), each option names model and provider.
  assert.equal(n['result-count'].textContent, '1 / 4');
  const groups = n['model-select'].children;
  assert.deepEqual(groups.map(g => g.tag), ['optgroup', 'optgroup']);
  assert.match(groups[1].label, /^provider-b — 2 model\(s\)$/);
  assert.match(groups[1].children[0].textContent, /^other {3}· {3}provider-b {3}· {3}not yet matched$/);
  assert.ok(text(n['model-info']).includes(evil));
  assert.match(text(n['model-info']), /native model ID/);
  assert.equal(n.strip.children.length, 3);
  assert.match(cardText(n, 2), /CLIProxyAPI catalog unavailable/);
  for (const node of Object.values(n)) assert.ok(!findAll(node, x => x.tag === 'img').length);
  assert.equal(n.prev.disabled, true); assert.equal(n.next.disabled, false);
  n.next.fire('click'); await settle();
  assert.equal(n['result-count'].textContent, '2 / 4'); assert.match(text(n['model-info']), /^ *shared /);
  // Provider tabs with counts; the badge color comes from the provider name.
  assert.deepEqual(findAll(n['provider-tabs'], x => x.tag === 'button').map(b => text(b).replace(/\s+/g, ' ').trim()), ['All 4', evil + ' 2', 'provider-b 2']);
  assert.ok(findAll(n['model-info'], x => x.className === 'badge prov')[0].style.props['--hue'] !== undefined);
  tab(n, 'provider-b').fire('click');
  assert.equal(optionCount(n['model-select']), 2); assert.equal(n['provider-tabs'].children[2].attributes['aria-selected'], 'true');
  tab(n, 'All').fire('click');
  n.search.value = 'shared'; n.search.fire('input');
  assert.equal(optionCount(n['model-select']), 2);
  n.kind.value = 'api_key'; n.kind.fire('change');
  assert.equal(optionCount(n['model-select']), 1);
  n.search.value = ''; n.search.fire('input'); n.kind.value = ''; n.kind.fire('change');
  // Credentials list keeps its filters.
  assert.equal(n.results.children.length, 4);
  assert.match(text(n.results), /No models reported in this known list/);
  assert.match(text(n.results), /not known to be complete/);
  assert.match(text(n.results), /Unknown \(conflicting host auth types\)/);
  tab(n, 'provider-b').fire('click'); assert.equal(n.results.children.length, 3);
  n.state.value = 'unknown'; n.state.fire('change'); assert.equal(n.results.children.length, 1);
  assert.equal(optionCount(n['model-select']), 0); assert.match(n['result-count'].textContent, /No model matches/);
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
  assert.ok(optionCount(typed.nodes['model-select']) > 0);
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
  await settle(); assert.ok(optionCount(retry.nodes['model-select']) > 0);
  await retry.nodes.refresh.fire('click'); await settle();
  assert.equal(optionCount(retry.nodes['model-select']), 0); assert.equal(retry.nodes.summary.children.length, 0);
  assert.equal(retry.nodes.strip.children.length, 0);
  assert.equal(retry.nodes['provider-tabs'].children.length, 0); assert.match(retry.nodes.status.textContent, /authentication failed/);
  await retry.nodes.refresh.fire('click'); await settle(); assert.ok(optionCount(retry.nodes['model-select']) > 0);

  await manualReferenceChecks(data, evil);
  const start = process.hrtime.bigint();
  await matchingChecks(evil);
  await aliasChecks();
  await correctionChecks();
  await twoSectionChecks();
  await familyChecks();
  await ecpaChecks();
  await importChecks();
  await viewChecks();
  await saveChecks();
  await visionChecks();
  await liveChecks();
  await pendingGroupChecks();
  await screenChecks();
  await differenceChecks();
  await pinChecks();
  const many = setup({reply: server({inventory: {credentials: [{credential_id: 'id', provider: 'p', auth_kind: 'api_key', models_state: 'known', models: Array.from({length: 505}, (_, i) => 'model-' + i)}]}})});
  await settle(); assert.equal(optionCount(many.nodes['model-select']), 505);
  const initialMs = Number(process.hrtime.bigint() - start) / 1e6;
  const searchStart = process.hrtime.bigint();
  many.nodes.search.value = 'model-504'; many.nodes.search.fire('input');
  const searchMs = Number(process.hrtime.bigint() - searchStart) / 1e6;
  assert.equal(optionCount(many.nodes['model-select']), 1);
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
  // A claude API-key pair is looked up in api-keys/claude; not editable here, but the core defaults show.
  assert.match(cardText(m.nodes, 0), /could not be read.*Context window +CLIProxyAPI default: +1,000,000/);
  assert.ok(m.calls.some(c => c.url === '/v8/management/config/api-keys/claude'));
  assert.match(cardText(m.nodes, 1), /Vendor.*Context window +200,000/);
  assert.match(cardText(m.nodes, 2), /CLIProxyAPI model definition for channel claude.*Display name +Claude X.*Context window +1,000,000.*Max output tokens +64,000/);
  assert.equal(m.calls.filter(c => c.url.endsWith('/model-definitions/claude')).length, 1);
  await choose(m.nodes, 'custom', 'claude-x');
  assert.match(text(m.nodes['model-info']), /Claude-X \(same ID up to letter case/);
  assert.match(cardText(m.nodes, 2), /Not in the CLIProxyAPI catalog for channel custom|CLIProxyAPI catalog unavailable/);
  await choose(m.nodes, 'claude', 'shared');
  assert.match(text(m.nodes['model-info']), /ambiguous.*Suggestions only, not used: a \/ shared/);
  assert.ok(text(m.nodes['model-info']).includes(evil));
  assert.match(cardText(m.nodes, 1), /No exact models\.dev match/);
  assert.equal(m.calls.filter(c => c.url.endsWith('/model-definitions/claude')).length, 1, 'core catalog cached per load');
  assert.match(text(m.nodes.summary), /2 \/ 1 \/ 1 \/ 1/);
  for (const [value, count] of [['exact', 2], ['ambiguous', 1], ['candidate', 1], ['not_found', 1], ['pending', 0], ['', 5]]) {
    m.nodes.match.value = value; m.nodes.match.fire('change');
    assert.equal(optionCount(m.nodes['model-select']), count, 'filter ' + value);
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
  // The background screening sends its own plan for the same pair; the selected model is the one with match_id.
  assert.deepEqual(planBodies.find(b => b.targets[0].match_id).targets, [{provider: 'claude', model_id: 'my-sonnet', match_id: 'claude-sonnet-x'}]);
  assert.match(text(x.nodes['model-info']), /global alias oauth\.model-alias\/claude: claude-sonnet-x → my-sonnet \(fork: original also listed\)/);
  assert.match(cardText(x.nodes, 0), /Context window not set · CLIProxyAPI default: 1000000/);
  assert.match(cardText(x.nodes, 1), /anthropic \/ claude-sonnet-x.*Context window +900,000/);
  assert.match(cardText(x.nodes, 2), /Reasoning levels +low +high/);
  // OAuth: only the context window is editable; other rows show the core default and why.
  assert.match(cardText(x.nodes, 0), /Reasoning levels +CLIProxyAPI default: +low +high OAuth channels: the core only allows the context window here/);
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
  assert.match(cardText(n, 0), /Settings in OpenAI-compatible group. Edits are queued automatically/);
  assert.match(cardText(n, 0), /Context window not set/);
  assert.equal(findAll(n.strip.children[0], x => x.tag === 'input' && x.attributes['aria-label'] === 'New Display name')[0].value, 'Old');
  assert.match(cardText(n, 0), /Basics .*Input & output types .*Reasoning .*Capabilities /);
  assert.match(cardText(n, 0), /Max output tokens — The core has no per-model output-limit field/);
  assert.match(text(n['model-info']), /Config entry: cfg\[m1\]/);
  const inputs = () => findAll(n.strip.children[0], node => node.tag === 'input');
  // display name, context, the vision switch and 5 input types (the fake proposes three fields); unproposed rows explain why
  assert.equal(inputs().length, 8);
  assert.match(cardText(n, 0), /Output types — Not configurable for this entry/);
  // Editing queues the change; the old value is struck through; revert unqueues.
  const byLabel = label => findAll(n.strip.children[0], node => node.tag === 'input' && node.attributes['aria-label'] === label)[0];
  const contextInput = () => byLabel('New Context window');
  contextInput().value = '128000'; contextInput().fire('change');
  assert.equal(changeRows(n.pending).length, 1); assert.match(n['pending-status'].textContent, /1 pending/);
  const old = findAll(n.strip, node => node.tag === 'del')[0];
  assert.equal(old.className, 'old'); assert.equal(old.textContent, 'not set');
  assert.match(cardText(n, 0), /→ 128000/);
  button(n.strip, '↺ Revert').fire('click');
  assert.equal(changeRows(n.pending).length, 0); assert.equal(findAll(n.strip, node => node.tag === 'del').length, 0);
  contextInput().value = 'abc'; contextInput().fire('change');
  assert.equal(changeRows(n.pending).length, 0); assert.match(n['apply-status'].textContent, /whole number/);
  contextInput().value = '128000'; contextInput().fire('change');
  // Setting the configured value again unqueues.
  const nameInput = byLabel('New Display name');
  nameInput.value = 'New'; nameInput.fire('change'); assert.equal(changeRows(n.pending).length, 2);
  byLabel('New Display name').value = 'Old'; byLabel('New Display name').fire('change'); assert.equal(changeRows(n.pending).length, 1);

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
  assert.match(text(n['preview-result']), /cfg\[m1\] · Context window: not set → 128000/);
  assert.match(text(n['preview-result']), /Note: Comments are lost/);

  // Apply: If-Match with the previewed ETag, the exact candidate string, then read-back.
  await n.apply.fire('click'); await settle();
  assert.equal(puts.length, 1);
  assert.equal(puts[0].headers['If-Match'], '"e1"');
  assert.equal(puts[0].body, '[{"candidate":12345678901234567890,"k":"' + SENTINEL + '"}]');
  assert.match(n['apply-status'].textContent, /Saved and read back/);
  assert.equal(changeRows(n.pending).length, 0);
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
  assert.equal(n.history.children.length, 1); assert.equal(changeRows(n.pending).length, 1);

  // Vendor value button and modality checkboxes queue with preconditions.
  n['clear-pending'].fire('click');
  findAll(n.strip.children[0], x => x.tag === 'button' && x.textContent === 'Use vendor value')[1].fire('click');
  findAll(n.strip.children[0], node => node.tag === 'input' && node.attributes['aria-label'] === 'Input types image')[0].checked = true;
  findAll(n.strip.children[0], node => node.tag === 'input' && node.attributes['aria-label'] === 'Input types image')[0].fire('change');
  readbackClean = true; core.put = () => reply({status: 'ok'}, 200, {etag: '"e2"'});
  await n.preview.fire('click'); await settle();
  assert.deepEqual(JSON.parse(planCalls[planCalls.length - 1]).changes, [
    {target: {provider: 'openai-compatible-acme', model_id: 'm1'}, field: 'max-context-length', value: 128000, expect_absent: true},
    {target: {provider: 'openai-compatible-acme', model_id: 'm1'}, field: 'input-modalities', value: ['image'], expect_absent: true}]);
  // Clearing a configured value queues its removal.
  n['clear-pending'].fire('click');
  byLabel('New Display name').value = ''; byLabel('New Display name').fire('change');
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
  assert.match(x.nodes['apply-status'].textContent, /Saved and read back.*CLIProxyAPI reloads within about a second.*save their model dialog in EasyCLIProxyAPI again/);
  assert.equal(x.nodes.history.children.length, 2);
  // Sections previewed at different revisions are not written at all.
  await x.nodes['queue-missing'].fire('click'); await settle();
  readsDiffer = true;
  await x.nodes.preview.fire('click'); await settle();
  await x.nodes.apply.fire('click'); await settle();
  assert.match(x.nodes['apply-status'].textContent, /changed while the preview was being prepared/);
  assert.equal(puts.length, 2);
}

// A provider with both an API-key group and OAuth credentials: the API-key
// group (richer) is preferred, the OAuth settings stay one click away.
async function familyChecks() {
  const inventory = {credentials: [
    {credential_id: 'k', provider: 'claude', auth_kind: 'unknown', models_state: 'known', models: ['sonnet-x']},
    {credential_id: 'o', provider: 'claude', auth_kind: 'oauth', models_state: 'known', models: ['sonnet-x']}
  ]};
  const proposals = {
    'claude-api-key': [
      {field: 'max-context-length', current: 200000, current_present: true, proposed: 1000000, status: 'differs'},
      {field: 'display-name', current_present: false, proposed: 'Sonnet X', status: 'missing'},
      {field: 'thinking.levels', current_present: false, status: 'unavailable', reason: 'budget'},
      {field: 'thinking.min', current_present: false, proposed: 1024, status: 'missing'},
      {field: 'thinking.max', current_present: false, proposed: 64000, status: 'missing'},
      {field: 'thinking.zero-allowed', current_present: false, status: 'unavailable'},
      {field: 'thinking.dynamic-allowed', current: true, current_present: true, status: 'unavailable'}
    ],
    'oauth-settings': [{field: 'max-context-length', current_present: false, proposed: 1000000, status: 'missing'}]
  };
  const bodies = [];
  const extra = async (url, options) => {
    if (url === '/v8/management/config/api-keys/claude') return reply('[{"name":"g","keys":[{"api-key":"FAMILY-SENTINEL"}],"models":[{"name":"sonnet-x"}]}]', 200, {etag: '"f1"'});
    if (url === '/v8/management/config/oauth/settings') return reply('{}', 200, {etag: '"f1"'});
    if (url === '/v8/management/config/oauth/model-alias') return reply({});
    if (url.endsWith('/plan')) {
      const body = JSON.parse(options.body); bodies.push(body);
      return reply({targets: [{provider: 'claude', model_id: 'sonnet-x', path: body.kind === 'oauth-settings' ? 'oauth.settings.claude[name=sonnet-x]' : 'api-keys.claude[0].models[name=sonnet-x]', match_status: 'exact', proposals: proposals[body.kind]}]});
    }
    return undefined;
  };
  const x = setup({reply: server({inventory, extra})});
  await settle();
  const n = x.nodes;
  // Both sections are planned for the selected model (the screening adds more plans of the same kinds).
  assert.deepEqual([...new Set(bodies.map(b => b.kind))].sort(), ['claude-api-key', 'oauth-settings']);
  assert.match(cardText(n, 0), /Settings in claude API-key group/);
  assert.match(text(n['model-info']), /Config entry: api-keys\.claude\[0\]\.models\[name=sonnet-x\]/);
  const by = label => findAll(n.strip.children[0], node => node.tag === 'input' && node.attributes['aria-label'] === label)[0];
  // Budget numbers and the dynamic switch (configured true) are editable.
  by('New Thinking budget max').value = '-5'; by('New Thinking budget max').fire('change');
  assert.match(n['apply-status'].textContent, /between 0 and 10000000/);
  by('New Thinking budget max').value = '32000'; by('New Thinking budget max').fire('change');
  assert.equal(by('Dynamic budget (-1)').checked, true);
  by('Dynamic budget (-1)').checked = false; by('Dynamic budget (-1)').fire('change');
  by('Thinking can be turned off (0)').checked = true; by('Thinking can be turned off (0)').fire('change');
  const queued = () => changeRows(n.pending).map(li => li.textContent.trim());
  assert.deepEqual(queued(), ['claude / sonnet-x: Thinking budget max → 32000', 'claude / sonnet-x: Dynamic budget (-1) → remove', 'claude / sonnet-x: Thinking can be turned off (0) → yes']);
  // "Use all vendor values" queues every missing or differing proposal; reset clears this model.
  button(n.strip, 'Use all vendor values').fire('click');
  assert.equal(queued().length, 6);
  assert.ok(queued().includes('claude / sonnet-x: Context window → 1000000'));
  button(n.strip, 'Reset form').fire('click');
  assert.equal(queued().length, 0);
  // Switch to the OAuth settings target: only the context window is editable there.
  button(n.strip, 'OAuth settings').fire('click');
  assert.match(cardText(n, 0), /Settings in OAuth settings/);
  assert.equal(findAll(n.strip.children[0], node => node.tag === 'input').length, 1);
  assert.match(text(n['model-info']), /oauth\.settings\.claude\[name=sonnet-x\]/);
  for (const node of Object.values(n)) assert.ok(!text(node).includes('FAMILY-SENTINEL'), 'secret rendered');
  await thinkingSeedChecks();
}

// The core replaces the catalog thinking profile with a configured object, so the
// first thinking edit copies the remaining catalog values; vendor budgets
// (models.dev "budget_tokens") are shown.
async function thinkingSeedChecks() {
  const inventory = {credentials: [{credential_id: 'k', provider: 'claude', auth_kind: 'api_key', models_state: 'known', models: ['opus-y']}]};
  const proposals = ['thinking.levels', 'thinking.min', 'thinking.max', 'thinking.zero-allowed', 'thinking.dynamic-allowed'].map(field => ({field, current_present: false, status: 'unavailable'}));
  const extra = async url => {
    if (url === '/v8/management/config/api-keys/claude') return reply('[{"name":"g","keys":[],"models":[{"name":"opus-y"}]}]', 200, {etag: '"t1"'});
    if (url === '/v8/management/routing/model-definitions/claude') return reply({models: [{id: 'opus-y', thinking: {min: 1024, max: 64000, zero_allowed: true}}]});
    if (url.endsWith('/plan')) return reply({targets: [{provider: 'claude', model_id: 'opus-y', path: 'p', match_status: 'exact',
      reference_values: {source: {RetrievedAt: 't'}, provider_id: 'anthropic', model_id: 'opus-y', reasoning_options: {Present: true, Value: [{Kind: 'budget_tokens', Min: {Present: true, Value: 2048}, Max: {Present: true, Value: 128000}}]}},
      proposals}]});
    return undefined;
  };
  const x = setup({reply: server({inventory, extra})});
  await settle();
  const n = x.nodes;
  assert.match(cardText(n, 1), /Thinking budget min +2,048 +Thinking budget max +128,000/);
  const max = findAll(n.strip.children[0], node => node.tag === 'input' && node.attributes['aria-label'] === 'New Thinking budget max')[0];
  max.value = '32000'; max.fire('change');
  const queued = changeRows(n.pending).map(li => li.textContent.trim()).sort();
  assert.deepEqual(queued, [
    'claude / opus-y: Thinking budget max → 32000',
    'claude / opus-y: Thinking budget min → 1024 (copied from CLIProxyAPI catalog)',
    'claude / opus-y: Thinking can be turned off (0) → yes (copied from CLIProxyAPI catalog)']);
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

// View preferences: text size and theme. The only storage write is the view key.
async function viewChecks() {
  const inventory = {credentials: [{credential_id: 'v1', provider: 'claude', auth_kind: 'api_key', models_state: 'known', models: ['m']}]};
  const x = setup({reply: server({inventory})});
  await settle();
  const n = x.nodes;
  assert.equal(x.root.style.props['--scale'], '1');
  assert.equal(x.root.attributes['data-theme'], undefined);
  assert.equal(n['theme-toggle'].textContent, 'Theme: System');
  n['zoom-in'].fire('click');
  assert.equal(x.root.style.props['--scale'], '1.1');
  assert.deepEqual(JSON.parse(x.viewStore['model-inspector.view']), {scale: 1.1, theme: 'system'});
  for (let i = 0; i < 10; i++) n['zoom-in'].fire('click');
  assert.equal(x.root.style.props['--scale'], '1.3'); assert.equal(n['zoom-in'].disabled, true);
  for (let i = 0; i < 20; i++) n['zoom-out'].fire('click');
  assert.equal(x.root.style.props['--scale'], '0.7'); assert.equal(n['zoom-out'].disabled, true);
  assert.deepEqual(JSON.parse(x.viewStore['model-inspector.view']), {scale: 0.7, theme: 'system'});
  // Theme cycles system -> light -> dark -> system.
  n['theme-toggle'].fire('click');
  assert.equal(x.root.attributes['data-theme'], 'light'); assert.equal(n['theme-toggle'].textContent, 'Theme: Light');
  n['theme-toggle'].fire('click');
  assert.equal(x.root.attributes['data-theme'], 'dark'); assert.equal(n['theme-toggle'].textContent, 'Theme: Dark');
  n['theme-toggle'].fire('click');
  assert.equal(x.root.attributes['data-theme'], undefined); assert.equal(n['theme-toggle'].textContent, 'Theme: System');
  assert.equal(x.badWrites.length, 0, 'only the view key may be written');
  // A remembered choice applies on load; invalid values fall back to the defaults.
  const seeded = setup({reply: server({inventory}), viewPrefs: JSON.stringify({scale: 1.2, theme: 'dark'})});
  await settle();
  assert.equal(seeded.root.style.props['--scale'], '1.2'); assert.equal(seeded.root.attributes['data-theme'], 'dark');
  const junk = setup({reply: server({inventory}), viewPrefs: JSON.stringify({scale: 9, theme: 'pink'})});
  await settle();
  assert.equal(junk.root.style.props['--scale'], '1'); assert.equal(junk.root.attributes['data-theme'], undefined);
  // Storage that throws on write: the page works and the change applies to this page.
  const readOnly = setup({reply: server({inventory}), throwsWrite: true});
  await settle();
  readOnly.nodes['zoom-in'].fire('click'); readOnly.nodes['theme-toggle'].fire('click');
  assert.equal(readOnly.root.style.props['--scale'], '1.1'); assert.equal(readOnly.root.attributes['data-theme'], 'light');
  assert.ok(optionCount(readOnly.nodes['model-select']) > 0);
  // Storage that throws on read: defaults apply and the page still responds.
  const noStorage = setup({throwsStorage: true, reply: () => { throw Error('must not fetch'); }});
  await tick();
  noStorage.nodes['zoom-out'].fire('click');
  assert.equal(noStorage.root.style.props['--scale'], '0.9');
  assert.match(noStorage.nodes.status.textContent, /authentication is unavailable/);
}

// Export and backup use the save dialog when offered; otherwise a download.
async function saveChecks() {
  const inventory = {credentials: []};
  const config = async (url, options) => url === '/v8/management/config.yaml' && options.method === 'GET' ? reply('api-keys: {}\n', 200, {etag: '"s"'}) : undefined;
  const written = [], pickerCalls = [];
  let mode = 'ok';
  const picker = async options => {
    pickerCalls.push(options);
    if (mode === 'abort') { const e = Error('aborted'); e.name = 'AbortError'; throw e; }
    if (mode === 'fail') throw Error('picker failed');
    return {name: 'chosen.yaml', createWritable: async () => ({write: async t => { written.push(t); }, close: async () => {}})};
  };
  const downloads = [];
  const x = setup({reply: server({inventory, extra: config}), downloads, picker});
  await settle();
  const n = x.nodes;
  await n.backup.fire('click'); await settle();
  assert.match(n['apply-status'].textContent, /^Saved as chosen\.yaml in the folder you chose\. It contains upstream API keys/);
  assert.deepEqual(written, ['api-keys: {}\n']); assert.equal(downloads.length, 0);
  assert.match(pickerCalls[0].suggestedName, /^cliproxyapi-config-.*\.yaml$/);
  assert.equal(JSON.stringify(pickerCalls[0].types[0].accept), '{"application/yaml":[".yaml"]}');
  mode = 'abort';
  await n.backup.fire('click'); await settle();
  assert.equal(n['apply-status'].textContent, 'Export cancelled.'); assert.equal(downloads.length, 0);
  mode = 'fail';
  await n.backup.fire('click'); await settle();
  assert.match(n['apply-status'].textContent, /^Downloaded cliproxyapi-config-.*\.yaml to your browser's download folder \(the browser decides the location\)\. It contains/);
  assert.equal(downloads.length, 1);
  mode = 'ok';
  await n['export-history'].fire('click'); await settle();
  assert.match(n['apply-status'].textContent, /^Saved as chosen\.yaml in the folder you chose\. It contains no secrets\.$/);
  assert.equal(JSON.stringify(pickerCalls[pickerCalls.length - 1].types[0].accept), '{"application/json":[".json"]}');
  // No picker: the download fallback is used.
  const plain = setup({reply: server({inventory, extra: config}), downloads});
  await settle();
  await plain.nodes.backup.fire('click'); await settle();
  assert.match(plain.nodes['apply-status'].textContent, /^Downloaded cliproxyapi-config-/);
  assert.equal(downloads.length, 2);
  // Import: a cancelled backup save stops the import; a saved one lets it proceed.
  const puts = [];
  const importExtra = async (url, options) => {
    if (url !== '/v8/management/config.yaml') return undefined;
    if (options.method === 'GET') return reply('a: 1\n', 200, {etag: '"i"'});
    puts.push(options); return reply({status: 'ok'}, 200);
  };
  mode = 'abort';
  const imp = setup({reply: server({inventory, extra: importExtra}), picker});
  await settle();
  imp.nodes['import-file'].files = [{name: 'in.yaml', size: 5, text: async () => 'a: 2\n'}];
  await imp.nodes['import-file'].fire('change'); await settle();
  await imp.nodes['import-confirm'].fire('click'); await settle();
  assert.match(imp.nodes['apply-status'].textContent, /backup save was cancelled, so nothing was imported/);
  assert.equal(puts.length, 0); assert.equal(imp.nodes['import-confirm'].disabled, false);
  mode = 'ok'; written.length = 0;
  await imp.nodes['import-confirm'].fire('click'); await settle();
  assert.deepEqual(written, ['a: 1\n']); assert.equal(puts.length, 1);
}

// Vision follows the input-modalities proposal of OpenAI-compatible models only.
async function visionChecks() {
  const inventory = {credentials: [{credential_id: 'vk', provider: 'openai-compatible-acme', auth_kind: 'api_key', models_state: 'known', models: ['m1']}]};
  const source = {RetrievedAt: 't'};
  const exact = {status: 'exact', match: {provider_id: 'vendor', model_id: 'm1', rule: 'exact_first_party'}, candidates: []};
  const matches = {catalog: {state: 'fresh', source}, models: [{provider: 'openai-compatible-acme', model_id: 'm1', credential_count: 1, match: exact,
    reference: {source, provider_id: 'vendor', model_id: 'm1', input_modalities: {Present: true, Value: ['text', 'image']}}}]};
  const extra = async (url, options) => {
    if (url === '/v8/management/config/api-keys/openai-compatibility' && options.method === 'GET') return reply('[{"name":"acme","models":[{"name":"m1","input-modalities":["text"]}]}]', 200, {etag: '"vv"'});
    if (url.endsWith('/plan')) {
      const body = JSON.parse(options.body);
      return reply({targets: body.targets.map(t => ({provider: t.provider, model_id: t.model_id, path: 'cfg[m1]', match_status: 'exact', proposals: [
        {field: 'input-modalities', current: ['text'], current_present: true, proposed: ['text', 'image'], status: 'differs'}]}))});
    }
    return undefined;
  };
  const x = setup({reply: server({inventory, matches, extra})});
  await settle();
  const n = x.nodes;
  const vision = () => findAll(n.strip.children[0], node => node.tag === 'input' && node.attributes['aria-label'] === 'Vision (image input)')[0];
  assert.equal(vision().checked, false);
  assert.match(cardText(n, 1), /Vision \(image input\) +✓ yes/);
  vision().checked = true; vision().fire('change');
  assert.equal(vision().checked, true);
  assert.match(text(n.pending), /Input types → text, image/);
  vision().checked = false; vision().fire('change');
  assert.equal(changeRows(n.pending).length, 0); assert.equal(vision().checked, false);
  // Other providers: read-only, with the reason.
  const claudeExtra = async (url, options) => {
    if (url === '/v8/management/config/api-keys/claude' && options.method === 'GET') return reply('[]', 200, {etag: '"c"'});
    if (url.endsWith('/plan')) return reply({targets: JSON.parse(options.body).targets.map(t => ({provider: t.provider, model_id: t.model_id, path: 'p', match_status: 'exact', proposals: []}))});
    return undefined;
  };
  const claude = setup({reply: server({inventory: {credentials: [{credential_id: 'c1', provider: 'claude', auth_kind: 'api_key', models_state: 'known', models: ['c']}]}, extra: claudeExtra})});
  await settle();
  assert.match(cardText(claude.nodes, 0), /Vision \(image input\) +— +The core stores vision only as an input type of OpenAI-compatible models\./);
  assert.equal(findAll(claude.nodes.strip.children[0], node => node.tag === 'input' && node.attributes['aria-label'] === 'Vision (image input)').length, 0);
}

// Live values: the api-call result is parsed in memory; a failure keeps models.dev values.
async function liveChecks() {
  const inventory = {credentials: [{credential_id: 'l1', provider: 'claude', auth_kind: 'api_key', models_state: 'known', models: ['live-a', 'live-b']}]};
  const apiCalls = [], liveCalls = [];
  let apiFail = false;
  const extra = async (url, options) => {
    if (url === '/v8/management/requests/api-call') {
      apiCalls.push(JSON.parse(options.body));
      return apiFail ? reply({error: 'failed'}, 500) : reply({status_code: 200, body: '{"data":[]}'});
    }
    if (url === '/v0/management/model-inspector/live') {
      const body = JSON.parse(options.body); liveCalls.push(body);
      return reply({found: true, model_id: body.model_id, values: {display_name: 'Live Name', context_length: 777000, input_modalities: ['text', 'image'], reasoning: true}});
    }
    if (url === '/v8/management/config/api-keys/claude' && options.method === 'GET') return reply('[]', 200, {etag: '"l"'});
    if (url.endsWith('/plan')) {
      const body = JSON.parse(options.body);
      return reply({targets: body.targets.map(t => ({provider: t.provider, model_id: t.model_id, path: 'p', match_status: 'exact',
        reference_values: {source: {RetrievedAt: 't'}, provider_id: 'anthropic', model_id: t.model_id, context_limit: {Present: true, Value: 200000}, name: {Present: true, Value: 'Models dev name'}},
        live_request: {auth_index: 'AI1', method: 'GET', url: 'https://api.example.test/v1/models', header: {Authorization: 'Bearer $TOKEN$'}, format: 'openai'},
        proposals: []}))});
    }
    return undefined;
  };
  const x = setup({reply: server({inventory, extra})});
  await settle();
  const n = x.nodes;
  assert.deepEqual(apiCalls[0], {auth_index: 'AI1', method: 'GET', url: 'https://api.example.test/v1/models', header: {Authorization: 'Bearer $TOKEN$'}});
  assert.deepEqual(liveCalls[0], {format: 'openai', model_id: 'live-a', body: '{"data":[]}'});
  assert.match(cardText(n, 1), /Provider \(live\)/);
  assert.match(cardText(n, 1), /Display name +Live Name +live/);
  assert.match(cardText(n, 1), /Context window +777,000 +live/);
  assert.match(cardText(n, 1), /Input types +text +image +live/);
  assert.match(cardText(n, 1), /Vision \(image input\) +✓ yes/);
  assert.match(cardText(n, 1), /✓ Reasoning/);
  for (const node of Object.values(n)) assert.ok(!text(node).includes('$TOKEN$') && !text(node).includes('{"data"'), 'provider call rendered');
  // One api-call per URL and auth index for the page load.
  await choose(n, 'claude', 'live-b');
  assert.equal(apiCalls.length, 1, 'api-call cached per URL and auth index');
  assert.equal(liveCalls[1].model_id, 'live-b');
  // A failing api-call leaves the page working with models.dev values only.
  apiFail = true;
  const failing = setup({reply: server({inventory, extra})});
  await settle();
  assert.match(cardText(failing.nodes, 1), /Context window +200,000 +models\.dev/);
  assert.ok(!cardText(failing.nodes, 1).includes('Live Name'));
  assert.equal(failing.nodes['apply-status'].textContent, '');
  assert.equal(optionCount(failing.nodes['model-select']), 2);
}

const planCount = x => x.calls.filter(c => c.url.endsWith('/plan')).length;
const screenInventory = {credentials: [
  {credential_id: 'c1', provider: 'claude', auth_kind: 'api_key', models_state: 'known', models: ['m-a', 'm-b']},
  {credential_id: 'c2', provider: 'openai-compatible-acme', auth_kind: 'api_key', models_state: 'known', models: ['m1']}]};
// m-a: equal; m-b: one missing; m1: missing and differs (unavailable is not a difference).
const screenProposals = model => model === 'm-a' ? [{field: 'max-context-length', current_present: true, current: 1000, proposed: 1000, status: 'equal'}]
  : model === 'm-b' ? [{field: 'max-context-length', current_present: false, proposed: 1000, status: 'missing'}]
  : [{field: 'max-context-length', current_present: false, proposed: 1000, status: 'missing'}, {field: 'display-name', current_present: true, current: 'a', proposed: 'b', status: 'differs'}, {field: 'output-limit', current_present: false, status: 'unavailable'}];
const screenExtra = async (url, options) => {
  if (url === '/v8/management/config/api-keys/claude' || url === '/v8/management/config/api-keys/openai-compatibility') {
    if (options.method === 'GET') return reply('[]', 200, {etag: '"s"'});
  }
  if (url.endsWith('/plan')) {
    const body = JSON.parse(options.body);
    return reply({targets: body.targets.map(t => ({provider: t.provider, model_id: t.model_id, path: 'p', match_status: 'not_found', proposals: screenProposals(t.model_id)}))});
  }
  return undefined;
};

// Grouped pending list: a header selects its model, widening the filters only as needed.
async function pendingGroupChecks() {
  const x = setup({reply: server({inventory: screenInventory, extra: screenExtra})});
  await settle();
  const n = x.nodes;
  await choose(n, 'claude', 'm-b');
  button(n.strip, 'Use all vendor values').fire('click');
  await choose(n, 'openai-compatible-acme', 'm1');
  button(n.strip, 'Use all vendor values').fire('click');
  const headers = () => findAll(n.pending, node => node.tag === 'button' && node.className === 'btn small ghost pending-model');
  assert.deepEqual(headers().map(h => h.textContent), ['m-b · claude · claude API-key group', 'm1 · openai-compatible-acme · OpenAI-compatible group']);
  assert.equal(changeRows(n.pending).length, 3);
  assert.equal(n['pending-status'].textContent, '3 pending change(s) in 2 model(s)');
  // Hide the models, then select m-b from its header.
  n.search.value = 'zzz'; n.search.fire('input'); await settle();
  assert.equal(optionCount(n['model-select']), 0);
  n.strip.scrollIntoView = () => { x.scrolled = true; };
  n['pending-details'].open = false;
  headers()[0].fire('click'); await settle();
  assert.equal(n.search.value, ''); assert.equal(n['pending-details'].open, true); assert.equal(x.scrolled, true);
  assert.equal(n['model-select'].value, 'claude\u0000m-b');
  assert.match(text(n['model-info']), /m-b/);
  // Hidden by the provider tab: the tab is cleared, the search stays.
  tab(n, 'OpenAI-compatible').fire('click'); await settle();
  headers()[0].fire('click'); await settle();
  assert.equal(n['provider-tabs'].children[0].attributes['aria-selected'], 'true');
  assert.equal(n['model-select'].value, 'claude\u0000m-b');
}

// Background screening marks pairs with differences; failures and timers stay silent.
async function screenChecks() {
  const x = setup({reply: server({inventory: screenInventory, extra: screenExtra})});
  await settle();
  const n = x.nodes;
  const options = () => findAll(n['model-select'], o => o.tag === 'option');
  const marked = options().filter(o => o.className === 'has-diff');
  assert.deepEqual(marked.map(o => o.textContent), [
    '● m-b   ·   claude   ·   not yet matched   ·   1 difference',
    '● m1   ·   acme (OpenAI-compatible)   ·   not yet matched   ·   2 differences']);
  assert.equal(options().find(o => o.value === 'claude\u0000m-a').className, '');
  assert.match(n['model-select'].children[0].label, /^claude — 2 model\(s\) · 1 with differences$/);
  assert.match(n['model-select'].children[1].label, /^acme \(OpenAI-compatible\) — 1 model\(s\) · 1 with differences$/);
  assert.equal(findAll(tab(n, 'claude'), node => node.className === 'diff-dot').length, 1);
  assert.equal(findAll(tab(n, 'OpenAI-compatible'), node => node.className === 'diff-dot').length, 1);
  // The With-differences filter keeps only the marked pairs.
  n.match.value = 'diff'; n.match.fire('change');
  assert.deepEqual(options().map(o => o.value), ['claude\u0000m-b', 'openai-compatible-acme\u0000m1']);
  n.match.value = ''; n.match.fire('change');
  assert.equal(optionCount(n['model-select']), 3);
  await choose(n, 'openai-compatible-acme', 'm1');
  assert.equal(findAll(n['model-info'], node => node.className === 'badge diff')[0].textContent, '2 differences');
  // Screening is only one background read per section; the picker keeps its selection.
  assert.equal(n['model-select'].value, 'openai-compatible-acme\u0000m1');

  // A failing plan changes no status line and leaves the picker unmarked.
  const failing = setup({reply: server({inventory: screenInventory, extra: async (url, options) => url.endsWith('/plan') ? reply({error: 'boom'}, 500) : screenExtra(url, options)})});
  await settle();
  const f = failing.nodes;
  assert.match(f.status.textContent, /Completeness and access capabilities are unknown/);
  assert.equal(f['apply-status'].textContent, '');
  assert.equal(f['pending-status'].textContent, '', 'screening must not write the pending status');
  assert.equal(findAll(f['model-select'], o => o.className === 'has-diff').length, 0);
  assert.equal(f['result-count'].textContent, '1 / 3');

  // Every pass schedules one 10-minute timer; short timers are not used for it.
  const timed = setup({reply: server({inventory: screenInventory, extra: screenExtra})});
  await settle();
  assert.equal(timed.longTimers.length, 1); assert.equal(timed.timers.length, 0);
  const before = planCount(timed);
  timed.longTimers.shift()(); await settle();
  assert.ok(planCount(timed) > before, 'timer runs a screening pass');
  assert.equal(timed.longTimers.length, 1, 'the next pass is scheduled');
  // A reload supersedes the running chain: its old timer does nothing.
  await timed.nodes.refresh.fire('click'); await settle();
  assert.equal(timed.longTimers.length, 2);
  const stalePlans = planCount(timed);
  timed.longTimers.shift()(); await settle();
  assert.equal(planCount(timed), stalePlans, 'superseded timer must not screen');
  assert.equal(timed.longTimers.length, 1, 'superseded timer must not reschedule');
  timed.longTimers.shift()(); await settle();
  assert.equal(timed.longTimers.length, 1);
}

// Pinning: an API-key group without a list shows the pin box; the catalog list is queued
// per group, applied with expect_absent, and undone with delete plus the pinned ids.
async function pinChecks() {
  const inventory = {credentials: [{credential_id: 'g1', provider: 'claude', auth_kind: 'api_key', models_state: 'known', models: ['pin-me']}]};
  const make = (overrides = {}) => {
    const state = Object.assign({pinned: false, catalog: {models: [{id: 'pin-me'}, {id: 'other-x'}, {id: ''}, {id: 'pin-me'}]}, pinGroups: [{index: 0, name: 'primary'}, {index: 1}], applies: []}, overrides);
    const extra = async (url, options) => {
      if (url === '/v8/management/plugins') return reply({plugins: []});
      if (url === '/v8/management/config/api-keys/claude') {
        if (options.method === 'PUT') { state.pinned = true; return reply({status: 'ok'}, 200, {etag: '"pin2"'}); }
        return reply('[]', 200, {etag: '"pin"'});
      }
      if (url === '/v8/management/routing/model-definitions/claude') return state.catalog === null ? reply({}, 502) : reply(state.catalog);
      if (url.endsWith('/plan')) {
        const body = JSON.parse(options.body);
        if (body.action === 'apply') {
          state.applies.push(body);
          const writing = body.changes.some(c => c.expect_absent || c.expect !== undefined);
          return reply({section_json: '[]', diff: writing ? body.changes.map(c => ({target: c.target, path: 'p', field: c.field, group: c.group, old: null, new: c.delete ? null : Array.isArray(c.value) ? c.value.length : c.value})) : [], warnings: []});
        }
        return reply({targets: body.targets.map(t => Object.assign({provider: t.provider, model_id: t.model_id, path: 'api-keys.claude[0]', match_status: 'not_found', proposals: []}, state.pinned ? {} : {pin_groups: state.pinGroups}))});
      }
      return undefined;
    };
    const x = setup({reply: server({inventory, matches: noMatches, extra})});
    return {x, state, box: () => findAll(x.nodes.strip, node => node.className === 'pin-box')[0]};
  };

  const {x, state, box} = make();
  await settle();
  const n = x.nodes;
  assert.ok(box(), 'pin box shown');
  assert.match(text(box()), /This API-key group has no model list, so CLIProxyAPI serves its default catalog/);
  const choice = findAll(box(), node => node.tag === 'select')[0];
  assert.deepEqual(choice.children.map(o => o.textContent), ['primary', 'group 1']);
  choice.value = '1';
  button(box(), 'Pin model list').fire('click'); await settle();
  assert.deepEqual(changeRows(n.pending).map(li => li.textContent.trim()), ['claude: pin model list of group 1 (2 models)']);
  assert.equal(findAll(n.pending, node => node.className === 'btn small ghost pending-model')[0].textContent, 'pin-me · claude · claude API-key group');
  await n.preview.fire('click'); await settle();
  assert.deepEqual(state.applies[state.applies.length - 1].changes, [{target: {provider: 'claude', model_id: 'pin-me'}, field: 'models', group: 1, value: ['pin-me', 'other-x'], expect_absent: true}]);
  // Apply: the read-back carries the group; the pin box goes away once the list is stored.
  await n.apply.fire('click'); await settle();
  assert.match(n['apply-status'].textContent, /Saved and read back/);
  assert.equal(box(), undefined);
  assert.match(text(n.history), /Model list: not set → 2 models · read back/);
  // Undo removes that group's list by its pinned ids.
  button(n.history, 'Queue undo').fire('click');
  await n.preview.fire('click'); await settle();
  assert.deepEqual(state.applies[state.applies.length - 1].changes, [{target: {provider: 'claude', model_id: 'pin-me'}, field: 'models', group: 1, delete: true, expect: ['pin-me', 'other-x']}]);

  // A catalog that does not list the model blocks the pin.
  const missing = make({catalog: {models: [{id: 'other-x'}]}});
  await settle();
  button(missing.box(), 'Pin model list').fire('click'); await settle();
  assert.match(missing.x.nodes['apply-status'].textContent, /unavailable or does not list this model; the list cannot be pinned/);
  assert.equal(changeRows(missing.x.nodes.pending).length, 0);
  // An unreachable catalog blocks it too, and a single group needs no selector.
  const unreachable = make({catalog: null, pinGroups: [{index: 0}]});
  await settle();
  assert.equal(findAll(unreachable.box(), node => node.tag === 'select').length, 0);
  button(unreachable.box(), 'Pin model list').fire('click'); await settle();
  assert.match(unreachable.x.nodes['apply-status'].textContent, /cannot be pinned/);
  assert.equal(changeRows(unreachable.x.nodes.pending).length, 0);
}

// OAuth channels store only the context window, so other differences (input types, reasoning levels,
// vision) are shown but not editable. Set comparisons ignore order and case.
async function differenceChecks() {
  const inventory = {credentials: [{credential_id: 'o1', provider: 'claude', auth_kind: 'oauth', models_state: 'known', models: ['oa-1', 'oa-2', 'oa-3', 'oa-4']}]};
  const context = {Present: true, Value: 1000000};
  const effort = values => ({Present: true, Value: [{Kind: 'effort', Values: {Present: true, Value: values}}]});
  const vendor = {
    'oa-1': {context_limit: context, input_modalities: {Present: true, Value: ['text', 'image']}, reasoning_options: effort(['low', 'medium', 'high'])},
    'oa-2': {context_limit: context, input_modalities: {Present: true, Value: ['Text', 'image']}, reasoning_options: effort(['low', 'high'])},
    'oa-3': {context_limit: context},
    'oa-4': {context_limit: context, input_modalities: {Present: true, Value: ['text', 'image']}, reasoning_options: effort(['low', 'medium', 'high'])}};
  const proposals = {
    'oa-1': [{field: 'max-context-length', current_present: true, current: 1000000, proposed: 1000000, status: 'equal'}],
    'oa-2': [{field: 'max-context-length', current_present: true, current: 1000000, proposed: 1000000, status: 'equal'}],
    'oa-3': [{field: 'max-context-length', current_present: true, current: 900000, proposed: 1000000, status: 'differs'}],
    'oa-4': [{field: 'max-context-length', current_present: true, current: 900000, proposed: 1000000, status: 'differs'}]};
  const core = {channel: 'claude', models: [
    {id: 'oa-1', context_length: 1000000, supportedInputModalities: ['TEXT'], thinking: {levels: ['low', 'high']}},
    {id: 'oa-2', context_length: 1000000, supportedInputModalities: ['IMAGE', 'text'], thinking: {levels: ['HIGH', 'low']}},
    {id: 'oa-4', context_length: 1000000, supportedInputModalities: ['TEXT'], thinking: {levels: ['low', 'high']}}]};
  const extra = async (url, options) => {
    if (url === '/v8/management/config/oauth/settings' && options.method === 'GET') return reply('{}', 200, {etag: '"s"'});
    if (url === '/v8/management/routing/model-definitions/claude') return reply(core);
    if (url.endsWith('/plan')) {
      const body = JSON.parse(options.body);
      return reply({targets: body.targets.map(t => ({provider: t.provider, model_id: t.model_id, path: 'p', match_status: 'not_found', proposals: proposals[t.model_id], reference_values: vendor[t.model_id]}))});
    }
    return undefined;
  };
  const x = setup({reply: server({inventory, extra})});
  await settle();
  const n = x.nodes;
  const option = model => findAll(n['model-select'], o => o.tag === 'option' && o.value === 'claude\u0000' + model)[0];
  // Other differences alone: a hollow marker and no amber. Editable ones keep the filled marker.
  assert.equal(option('oa-1').textContent, '◦ oa-1   ·   claude   ·   not yet matched   ·   3 other differences');
  assert.equal(option('oa-1').className, 'has-other');
  assert.equal(option('oa-2').textContent, 'oa-2   ·   claude   ·   not yet matched');
  assert.equal(option('oa-2').className, '');
  assert.equal(option('oa-3').textContent, '● oa-3   ·   claude   ·   not yet matched   ·   1 difference');
  assert.equal(option('oa-3').className, 'has-diff');
  assert.equal(option('oa-4').textContent, '● oa-4   ·   claude   ·   not yet matched   ·   1 editable · 3 other differences');
  assert.match(n['model-select'].children[0].label, /^claude — 4 model\(s\) · 3 with differences$/);
  n.match.value = 'diff'; n.match.fire('change');
  assert.deepEqual(findAll(n['model-select'], o => o.tag === 'option').map(o => o.value), ['claude\u0000oa-1', 'claude\u0000oa-3', 'claude\u0000oa-4']);
  n.match.value = ''; n.match.fire('change');

  // Rows marked in all three cards; the Current card explains that they cannot be edited here.
  const marked = card => findAll(card, x => x.className === 'row row-diff').map(r => r.children[0].textContent);
  const otherRows = ['Input types', 'Vision (image input)', 'Reasoning levels'];
  await choose(n, 'claude', 'oa-1');
  assert.deepEqual(marked(n.strip.children[0]), otherRows);
  assert.deepEqual(marked(n.strip.children[1]), otherRows);
  assert.deepEqual(marked(n.strip.children[2]), otherRows);
  assert.deepEqual(findAll(n.strip.children[0], x => x.className === 'hint diff-note').map(x => x.textContent), otherRows.map(() => 'Differs from vendor (not editable here)'));
  assert.equal(findAll(n['model-info'], x => x.className === 'badge diff')[0].textContent, '3 other differences');

  // Equal values, with order and case differing, produce no mark.
  await choose(n, 'claude', 'oa-2');
  assert.deepEqual(marked(n.strip.children[0]), []);
  assert.deepEqual(findAll(n.strip, x => x.className === 'hint diff-note'), []);
  assert.equal(findAll(n['model-info'], x => x.className === 'badge diff').length, 0);

  // An editable difference: the context row is marked and needs no "not editable" note.
  await choose(n, 'claude', 'oa-4');
  assert.deepEqual(marked(n.strip.children[0]), ['Context window', ...otherRows]);
  assert.deepEqual(findAll(n.strip.children[0], x => x.className === 'hint diff-note').map(x => x.textContent), ['Differs from vendor', ...otherRows.map(() => 'Differs from vendor (not editable here)')]);
  assert.equal(findAll(n['model-info'], x => x.className === 'badge diff')[0].textContent, '1 editable · 3 other differences');
}

run().catch(err => { process.stderr.write(String(err.stack || err)); process.exitCode = 1; });

// Values for EasyCLIProxyAPI client dialogs: vendor first, CLIProxyAPI catalog as
// fallback, copyable, and a new window that shows only values from the fragment.
async function ecpaChecks() {
  const inventory = {credentials: [{credential_id: 'o', provider: 'claude', auth_kind: 'oauth', models_state: 'known', models: ['sonnet-q']}]};
  const ref = {source: {RetrievedAt: 't'}, provider_id: 'anthropic', model_id: 'sonnet-q', context_limit: {Present: true, Value: 900000},
    input_modalities: {Present: true, Value: ['text', 'image', 'pdf']}, structured_output: {Present: true, Value: true},
    reasoning_options: {Present: true, Value: [{Kind: 'effort', Values: {Present: true, Value: ['none', 'low', 'high']}}]}};
  const extra = async url => {
    if (url === '/v8/management/config/oauth/settings') return reply('{}', 200, {etag: '"e"'});
    if (url === '/v8/management/config/oauth/model-alias') return reply({});
    if (url === '/v8/management/routing/model-definitions/claude') return reply({models: [{id: 'sonnet-q', context_length: 200000, max_completion_tokens: 64000}]});
    if (url.endsWith('/plan')) return reply({targets: [{provider: 'claude', model_id: 'sonnet-q', path: 'p', match_status: 'exact', reference_values: ref,
      proposals: [{field: 'max-context-length', current_present: false, proposed: 900000, status: 'missing'}]}]});
    return undefined;
  };
  const opened = [], copied = [];
  const x = setup({reply: server({inventory, extra}), opened, clipboard: {writeText: async t => { copied.push(t); }}});
  await settle();
  const panel = text(x.nodes.ecpa).replace(/\s+/g, ' ');
  assert.match(panel, /For EasyCLIProxyAPI client dialogs · sonnet-q · claude/);
  assert.match(panel, /Context window \(tokens\) 900,000 models\.dev/);
  assert.match(panel, /Max output tokens 64,000 CLIProxyAPI catalog/);
  assert.match(panel, /Reasoning levels disabled low high models\.dev/);
  assert.match(panel, /Image \(Vision\) yes models\.dev PDF yes models\.dev Video no models\.dev/);
  assert.match(panel, /Structured output \(JSON Schema\) yes models\.dev Native web search not stated/);
  await button(x.nodes.ecpa, 'Copy values').fire('click');
  assert.match(copied[0], /^sonnet-q \(claude\)\nContext window \(tokens\): 900000 \[models\.dev\]/);
  button(x.nodes.ecpa, 'Open in new window').fire('click');
  assert.equal(opened.length, 1); assert.equal(opened[0].target, '_blank'); assert.equal(opened[0].features, 'noopener');
  assert.ok(opened[0].url.startsWith('http://host/v0/resource/plugins/model-inspector/index#ecpa='));
  // The new window renders the fragment without any request.
  const hash = opened[0].url.slice(opened[0].url.indexOf('#'));
  const w = setup({hash, reply: () => { throw Error('must not fetch'); }});
  await settle();
  assert.equal(w.calls.length, 0); assert.deepEqual(w.bodyClasses, ['ecpa-only']);
  assert.match(text(w.nodes.ecpa).replace(/\s+/g, ' '), /sonnet-q · claude .*Context window \(tokens\) 900,000 models\.dev/);
  // A crafted or oversized fragment is ignored and the normal page loads.
  for (const bad of ['#ecpa=%7Bbad', '#ecpa=' + encodeURIComponent(JSON.stringify({model: 'm', provider: 'p', lines: [['x', {evil: 1}, 's']]})), '#ecpa=' + 'a'.repeat(9000)]) {
    const y = setup({hash: bad, reply: server({inventory: {credentials: []}})});
    await settle();
    assert.deepEqual(y.bodyClasses, []); assert.ok(y.calls.length > 0);
  }
}
