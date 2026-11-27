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
  const ids = ['status', 'results', 'summary', 'search', 'provider', 'kind', 'state', 'view', 'refresh', 'more', 'result-count', 'reference-start', 'reference-check', 'reference-cancel', 'reference-status', 'reference-result', 'reference-provider', 'reference-model'];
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
async function run() {
  const evil = '<img src=x onerror=alert(1)>';
  const data = {credentials: [
    {credential_id: 'id-a', provider: evil, auth_kind: 'oauth', models: [evil, 'shared', 'shared'], models_state: 'partial'},
    {credential_id: 'id-b', provider: 'provider-b', auth_kind: 'api_key', models: ['shared', 'other'], models_state: 'known'},
    {credential_id: 'id-c', provider: 'provider-b', auth_kind: 'unknown', auth_kind_conflict: true, models: [], models_state: 'unknown'},
    {credential_id: 'id-d', provider: 'provider-b', auth_kind: 'oauth', models: [], models_state: 'known'}
  ]};
  const {nodes: n, calls} = setup({reply: ok(data)});
  await tick();
  assert.equal(calls.length, 1);
  assert.equal(calls[0].url, '/v0/management/model-inspector/inventory');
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
  await n.refresh.fire('click'); assert.equal(calls.length, 2);
  assert.ok(!text(n.status).includes('test-key-NEVER-DISPLAY'));

  for (const auth of [null, '{bad json', JSON.stringify({state: {managementKey: ''}})]) {
    const x = setup({auth, reply: () => { throw Error('must not fetch'); }}); await tick();
    assert.equal(x.calls.length, 0); assert.match(x.nodes.status.textContent, /authentication is unavailable/);
  }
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
  const retry = setup({reply: async () => ++attempt === 2 ? {ok: false, status: 401} : {ok: true, status: 200, json: async () => data}});
  await tick(); assert.ok(retry.nodes.results.children.length > 0);
  await retry.nodes.refresh.fire('click');
  assert.equal(retry.nodes.results.children.length, 0); assert.equal(retry.nodes.summary.children.length, 0);
  assert.equal(retry.nodes.provider.children.length, 1); assert.match(retry.nodes.status.textContent, /authentication failed/);
  await retry.nodes.refresh.fire('click'); assert.ok(retry.nodes.results.children.length > 0);
  const refData = {provider_id: evil, model_id: 'model', source: {Origin: 'https://models.dev/api.json', RetrievedAt: '2026-01-01', SHA256: 'hash'}, context_limit: {Present: true, Value: 0}, input_limit: {Present: false}, output_limit: {Present: true, Value: 42}, reasoning: {Present: true, Value: false}};
  const ref = setup({reply: async (url, options) => {
    if (url.endsWith('/inventory')) return {ok: true, status: 200, json: async () => data};
    const body = JSON.parse(options.body);
    return {ok: true, status: 200, json: async () => body.action === 'start' ? {token: 'job-token'} : {state: 'complete', result: refData}};
  }});
  await tick(); assert.equal(ref.calls.length, 1); // no reference fetch on load
  ref.nodes['reference-provider'].value = evil; ref.nodes['reference-model'].value = 'model';
  await ref.nodes['reference-start'].fire('click'); await tick();
  assert.equal(ref.calls.length, 3);
  assert.equal(ref.calls[1].url, '/v0/management/model-inspector/reference');
  assert.equal(ref.calls[1].options.method, 'POST'); assert.equal(ref.calls[1].options.redirect, 'error');
  assert.equal(ref.calls[1].options.headers.Authorization, 'Bearer test-key-NEVER-DISPLAY');
  assert.equal(JSON.parse(ref.calls[1].options.body).provider_id, evil);
  assert.match(text(ref.nodes['reference-result']), /Context limit — models.dev reference: 0/);
  assert.match(text(ref.nodes['reference-result']), /Reasoning — models.dev reference: false/);
  assert.match(text(ref.nodes['reference-result']), /not present in reference/);
  assert.match(text(ref.nodes['reference-result']), /local, default, provider, manufacturer and account values: unknown/);
  assert.ok(text(ref.nodes['reference-result']).includes(evil));
  assert.ok(!text(ref.nodes['reference-result']).includes('test-key'));
  assert.equal(ref.nodes['reference-start'].disabled, false);
  let cancelled = false;
  const pending = setup({reply: async (url, options) => {
    if (url.endsWith('/inventory')) return {ok: true, status: 200, json: async () => data};
    const body = JSON.parse(options.body);
    if (body.action === 'cancel') cancelled = true;
    return {ok: true, status: 200, json: async () => body.action === 'start' ? {token: 'job'} : {state: cancelled ? 'cancelled' : 'running'}};
  }});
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
  const many = setup({reply: ok({credentials: [{credential_id: 'id', provider: 'p', auth_kind: 'oauth', models_state: 'known', models: Array.from({length: 505}, (_, i) => 'model-' + i)}]})});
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
run().catch(err => { process.stderr.write(String(err.stack || err)); process.exitCode = 1; });
