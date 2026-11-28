(() => {
  'use strict';
  const $ = id => document.getElementById(id);
  const status = $('status'), results = $('results'), summary = $('summary');
  const search = $('search'), kind = $('kind'), state = $('state'), match = $('match');
  const providerTabs = $('provider-tabs');
  const refresh = $('refresh'), more = $('more');
  const catalogStatus = $('catalog-status'), catalogRefresh = $('catalog-refresh');
  const modelSelect = $('model-select'), prevButton = $('prev'), nextButton = $('next');
  const resultCount = $('result-count'), modelInfo = $('model-info'), strip = $('strip');
  let credentials = [], limit = 100, loaded = false;
  // Match results keyed by provider + NUL + model ID; null until /matches loaded.
  let matches = null, catalog = null;
  // Filtered provider-model pairs shown in the picker, the selected key and the provider tab.
  let pairs = [], selected = '', providerFilter = '';
  const MATCH_LABELS = {exact: 'models.dev match', ambiguous: 'ambiguous', candidate: 'suggestion only', not_found: 'no models.dev entry', pending: 'not yet matched'};
  const RULE_LABELS = {exact_first_party: 'exact ID at the only first-party provider listing it', provider_hint: 'exact ID; first-party provider chosen by the CPA provider', exact_case_insensitive: 'same ID up to letter case at the only first-party provider listing it', strip_prefix: 'ID after removing the prefix', strip_suffix: 'ID after removing a suffix', non_first_party: 'exact ID at a third-party host only'};

  function element(tag, text, className) {
    const node = document.createElement(tag);
    if (text !== undefined) node.textContent = text;
    if (className) node.className = className;
    return node;
  }
  function clear(node) { while (node.firstChild) node.removeChild(node.firstChild); }
  function button(label, className, onClick) {
    const b = element('button', label, className || 'btn small'); b.type = 'button';
    if (onClick) b.addEventListener('click', onClick);
    return b;
  }
  function labelKind(value) { return value === 'oauth' ? 'OAuth' : value === 'api_key' ? 'API key' : 'Unknown'; }
  function labelState(value) {
    return value === 'known' ? 'Known model list' : value === 'partial' ? 'Partial model list (some identifiers omitted)' : 'Unknown model list';
  }
  // A stable color per provider; set through the CSSOM, which the CSP allows.
  function hue(text) { let h = 0; for (let i = 0; i < text.length; i++) h = (h * 31 + text.charCodeAt(i)) % 360; return h; }
  function tint(node, text) { if (node.style && typeof node.style.setProperty === 'function') node.style.setProperty('--hue', String(hue(text))); return node; }
  function providerLabel(p) { return p.indexOf('openai-compatible-') === 0 ? p.slice('openai-compatible-'.length) + ' (OpenAI-compatible)' : p; }
  function normalise(data) {
    if (!data || !Array.isArray(data.credentials)) throw new Error('invalid inventory');
    return data.credentials.map(c => {
      if (!c || typeof c !== 'object' || typeof c.credential_id !== 'string' || !Array.isArray(c.models)) throw new Error('invalid credential');
      return {
        id: c.credential_id,
        provider: typeof c.provider === 'string' && c.provider ? c.provider : 'unknown',
        kind: c.auth_kind === 'oauth' || c.auth_kind === 'api_key' ? c.auth_kind : 'unknown',
        kindConflict: c.auth_kind_conflict === true,
        state: c.models_state === 'known' || c.models_state === 'partial' ? c.models_state : 'unknown',
        models: [...new Set(c.models.filter(m => typeof m === 'string'))]
      };
    });
  }
  // The host stores the key for same-origin pages; a key typed here lives only
  // in this variable, never in storage.
  let enteredKey = '';
  function managementKey() {
    try {
      const auth = JSON.parse(localStorage.getItem('cli-proxy-auth') || 'null');
      const key = auth && auth.state && auth.state.managementKey;
      if (typeof key === 'string' && key.trim()) return key;
    } catch (_) { /* Storage may be unavailable, malformed or obfuscated. */ }
    return enteredKey || undefined;
  }
  async function managementFetch(path, init) {
    let key = managementKey();
    if (typeof key !== 'string' || !key.trim()) throw new Error('authentication unavailable');
    const headers = Object.assign({'Authorization': 'Bearer ' + key, 'Accept': 'application/json'}, init.headers || {});
    const response = await fetch(path, Object.assign({}, init, {mode: 'same-origin', credentials: 'same-origin', redirect: 'error', cache: 'no-store', referrerPolicy: 'no-referrer', headers}));
    key = undefined;
    return response;
  }
  function header(response, name) { return response.headers && typeof response.headers.get === 'function' ? response.headers.get(name) : null; }
  function matchKey(providerID, model) { return providerID + '\u0000' + model; }
  function matchStatus(providerID, model) {
    const entry = matches && matches.get(matchKey(providerID, model));
    return entry ? entry.match.status : 'pending';
  }
  function renderSummary() {
    clear(summary);
    if (!loaded) return;
    const stats = [
      ['Distinct named providers', new Set(credentials.map(c => c.provider).filter(p => p !== 'unknown')).size],
      ['Credentials', credentials.length],
      ['OAuth / API key / unknown', ['oauth', 'api_key', 'unknown'].map(k => credentials.filter(c => c.kind === k).length).join(' / ')],
      ['Distinct reported models', new Set(credentials.flatMap(c => c.models)).size],
      ['Incomplete or unknown model lists', credentials.filter(c => c.state !== 'known').length]
    ];
    if (matches) {
      const counts = {exact: 0, ambiguous: 0, candidate: 0, not_found: 0};
      matches.forEach(e => { if (counts[e.match.status] !== undefined) counts[e.match.status]++; });
      stats.push(['models.dev matched / ambiguous / suggestion / none (provider-model pairs)', [counts.exact, counts.ambiguous, counts.candidate, counts.not_found].join(' / ')]);
    }
    stats.forEach(([name, value]) => {
      const box = element('div', undefined, 'stat');
      box.appendChild(element('strong', String(value))); box.appendChild(element('span', name)); summary.appendChild(box);
    });
  }
  function credentialText(c) { return c.provider + ' · ' + labelKind(c.kind) + (c.kindConflict ? ' (conflicting host auth types)' : '') + ' · ID ' + c.id + ' · ' + labelState(c.state); }
  function contains(text, query) { return text.toLocaleLowerCase().includes(query); }
  function renderCredentials() {
    clear(results);
    if (!loaded) { more.hidden = true; return; }
    const query = search.value.trim().toLocaleLowerCase();
    const rows = credentials.filter(c => (!providerFilter || c.provider === providerFilter) && (!kind.value || c.kind === kind.value) && (!state.value || c.state === state.value))
      .filter(c => !query || contains(credentialText(c), query) || c.models.some(m => contains(m, query)))
      .sort((a, b) => a.provider.localeCompare(b.provider) || a.id.localeCompare(b.id));
    rows.slice(0, limit).forEach(c => {
      const detail = element('details', undefined, 'item');
      detail.appendChild(element('summary', credentialText(c)));
      const list = element('ul');
      c.models.slice().sort().forEach(m => list.appendChild(element('li', m)));
      if (c.models.length) detail.appendChild(list);
      else detail.appendChild(element('p', c.state === 'known' ? 'No models reported in this known list.' : 'No models reported; the list is not known to be complete.'));
      results.appendChild(detail);
    });
    more.hidden = rows.length <= limit;
  }
  // One entry per provider-model pair: config kind, core channel and vendor
  // match all depend on the provider. Sorted by provider so groups stay together.
  // Every provider-model pair whose credentials pass keep(credential).
  function pairMap(keep) {
    const map = new Map();
    credentials.forEach(c => {
      if (!keep(c)) return;
      c.models.forEach(m => {
        const key = matchKey(c.provider, m);
        if (!map.has(key)) map.set(key, {key, provider: c.provider, model: m, creds: []});
        map.get(key).creds.push(c);
      });
    });
    return map;
  }
  function allPairs() {
    const map = pairMap(c => !state.value || c.state === state.value);
    const query = search.value.trim().toLocaleLowerCase();
    return [...map.values()]
      .filter(p => !kind.value || p.creds.some(c => c.kind === kind.value))
      .filter(p => !query || contains(p.model, query) || contains(p.provider, query))
      .filter(p => !match.value || (match.value === 'diff' ? diffs.has(p.key) : matchStatus(p.provider, p.model) === match.value))
      .sort((a, b) => a.provider.localeCompare(b.provider) || a.model.localeCompare(b.model));
  }
  function renderTabs(candidates) {
    clear(providerTabs);
    if (!loaded) return;
    const counts = new Map();
    candidates.forEach(p => counts.set(p.provider, (counts.get(p.provider) || 0) + 1));
    const diffProviders = new Set([...diffs.keys()].map(k => k.split('\u0000')[0]));
    if (providerFilter && !credentials.some(c => c.provider === providerFilter)) providerFilter = '';
    const add = (value, label, count) => {
      const tab = tint(element('button', undefined, 'tab'), value || 'all'); tab.type = 'button';
      tab.setAttribute('role', 'tab'); tab.setAttribute('aria-selected', String(providerFilter === value));
      if (value) tab.appendChild(element('span', undefined, 'dot'));
      tab.appendChild(element('span', label));
      if (value && diffProviders.has(value)) tab.appendChild(element('span', undefined, 'diff-dot'));
      tab.appendChild(element('span', String(count), 'count'));
      tab.addEventListener('click', () => { providerFilter = value; limit = 100; render(false); });
      providerTabs.appendChild(tab);
    };
    add('', 'All', candidates.length);
    [...new Set(credentials.map(c => c.provider))].sort().forEach(p => add(p, providerLabel(p), counts.get(p) || 0));
  }
  function renderPicker(force) {
    const candidates = loaded ? allPairs() : [];
    renderTabs(candidates);
    pairs = candidates.filter(p => !providerFilter || p.provider === providerFilter);
    clear(modelSelect);
    let group = null, groupProvider = null;
    pairs.forEach(p => {
      if (p.provider !== groupProvider) {
        groupProvider = p.provider;
        group = element('optgroup');
        const count = pairs.filter(x => x.provider === p.provider).length;
        const withDiff = pairs.filter(x => x.provider === p.provider && diffs.has(x.key)).length;
        group.label = providerLabel(p.provider) + ' — ' + count + ' model(s)' + (withDiff ? ' · ' + withDiff + ' with differences' : '');
        modelSelect.appendChild(group);
      }
      const diff = diffs.get(p.key);
      const option = element('option', (diff ? (diff.count ? '● ' : '◦ ') : '') + p.model + '   ·   ' + providerLabel(p.provider) + '   ·   ' + MATCH_LABELS[matchStatus(p.provider, p.model)] + (diff ? '   ·   ' + diffSummary(diff) : ''));
      if (diff) option.className = diff.count ? 'has-diff' : 'has-other';
      option.value = p.key; group.appendChild(option);
    });
    const previous = selected;
    selected = pairs.some(p => p.key === previous) ? previous : pairs.length ? pairs[0].key : '';
    modelSelect.value = selected;
    const index = pairs.findIndex(p => p.key === selected);
    resultCount.textContent = !loaded ? '' : pairs.length ? (index + 1) + ' / ' + pairs.length : 'No model matches the filters.';
    prevButton.disabled = index <= 0; nextButton.disabled = index < 0 || index >= pairs.length - 1;
    if (force || selected !== previous) showModel();
  }
  function render(force) { renderPicker(force); renderCredentials(); }
  function renderCatalogStatus(extra) {
    let text = 'models.dev catalog: not loaded.';
    if (catalog && catalog.source) {
      text = 'models.dev catalog retrieved ' + catalog.source.RetrievedAt + (catalog.state === 'fresh' ? ' (current).' : ' (stale: older than 24 hours or the last refresh failed).');
    }
    catalogStatus.textContent = extra ? text + ' ' + extra : text;
  }
  async function load() {
    refresh.disabled = true;
    status.textContent = 'Loading inventory…';
    credentials = []; loaded = false; matches = null; aliasCache = null; coreCache.clear(); liveCache.clear(); selected = '';
    screenRun++; diffs = new Map();
    renderSummary(); render(true);
    try {
      if (typeof managementKey() !== 'string' || !managementKey().trim()) {
        status.textContent = 'Management authentication is unavailable. Enter the management key at the top of the page.';
        keyBox.hidden = false;
        return;
      }
      const response = await managementFetch('/v0/management/model-inspector/inventory', {method: 'GET'});
      if (response.status === 401 || response.status === 403) {
        status.textContent = 'Management authentication failed. Enter the management key again, or sign in again in the host.';
        enteredKey = ''; keyBox.hidden = false;
        return;
      }
      keyBox.hidden = true;
      if (!response.ok) throw new Error('inventory unavailable');
      credentials = normalise(await response.json()); loaded = true; limit = 100;
      renderSummary(); render(true);
      status.textContent = 'Inventory refreshed at ' + new Date().toLocaleTimeString() + '. Completeness and access capabilities are unknown.';
    } catch (_) {
      status.textContent = 'Inventory could not be loaded. Check the host connection and try again.';
    } finally {
      refresh.disabled = false;
    }
    if (loaded) syncCatalog(false);
  }
  async function loadMatches(generation, note) {
    try {
      const response = await managementFetch('/v0/management/model-inspector/matches', {method: 'GET'});
      if (!response.ok) throw new Error('matches unavailable');
      const data = await response.json();
      if (generation !== catalogGeneration) return;
      if (!data || !Array.isArray(data.models) || !data.catalog) throw new Error('invalid matches');
      const next = new Map();
      data.models.forEach(e => {
        if (e && typeof e.provider === 'string' && typeof e.model_id === 'string' && e.match && typeof e.match.status === 'string') next.set(matchKey(e.provider, e.model_id), e);
      });
      matches = next; catalog = data.catalog;
      renderCatalogStatus([note, catalog.state === 'missing' ? 'Use Reload models.dev catalog to try again.' : ''].filter(Boolean).join(' '));
      renderSummary(); render(true);
      screenDiffs();
    } catch (_) {
      if (generation === catalogGeneration) renderCatalogStatus('Match results could not be loaded.');
    } finally {
      if (generation === catalogGeneration) catalogRefresh.disabled = false;
    }
  }
  // Ensures a current catalog, then loads match results. Status checks are
  // bounded (at most 20, one per second) and stop when superseded.
  let catalogGeneration = 0;
  function syncCatalog(force) {
    const generation = ++catalogGeneration;
    let token = '', attempts = 0;
    catalogRefresh.disabled = true;
    renderCatalogStatus('Checking catalog…');
    const later = () => setTimeout(step, 1000);
    async function step() {
      if (generation !== catalogGeneration) return;
      if (attempts++ >= 20) return loadMatches(generation, 'The catalog download is taking long; showing the last available state.');
      try {
        if (!token) {
          const response = await managementFetch('/v0/management/model-inspector/reference', {method: 'POST', headers: {'Content-Type': 'application/json'}, body: JSON.stringify(force ? {action: 'refresh_catalog', force: true} : {action: 'refresh_catalog'})});
          if (generation !== catalogGeneration) return;
          if (response.status === 409) { renderCatalogStatus('Another reference request is running; waiting…'); return later(); }
          if (!response.ok) throw new Error('refresh unavailable');
          const data = await response.json();
          if (data && data.state === 'fresh') return loadMatches(generation);
          if (!data || typeof data.token !== 'string' || !data.token) throw new Error('invalid job');
          token = data.token;
          renderCatalogStatus('Downloading catalog…');
          return later();
        }
        const response = await managementFetch('/v0/management/model-inspector/reference', {method: 'POST', headers: {'Content-Type': 'application/json'}, body: JSON.stringify({action: 'status', token})});
        if (generation !== catalogGeneration) return;
        if (!response.ok) throw new Error('status unavailable');
        const data = await response.json();
        if (data && data.state === 'running') return later();
        return loadMatches(generation);
      } catch (_) {
        if (generation !== catalogGeneration) return;
        return loadMatches(generation, 'The catalog could not be refreshed.');
      }
    }
    step();
  }

  // ---- Config sections: read with ETag, plan in the plugin, write with If-Match ----
  // API-key families share the group/models layout; only the path differs.
  const FAMILIES = ['claude', 'codex', 'gemini', 'xai', 'meta'];
  const SECTION_PATHS = {'openai-compatibility': 'api-keys/openai-compatibility', 'oauth-settings': 'oauth/settings'};
  FAMILIES.forEach(f => { SECTION_PATHS[f + '-api-key'] = 'api-keys/' + f; });
  const KIND_LABELS = {'openai-compatibility': 'OpenAI-compatible group', 'oauth-settings': 'OAuth settings'};
  FAMILIES.forEach(f => { KIND_LABELS[f + '-api-key'] = f + ' API-key group'; });
  const FIELD_LABELS = {'max-context-length': 'Context window', 'display-name': 'Display name', 'input-modalities': 'Input types', 'output-modalities': 'Output types', 'thinking.levels': 'Reasoning levels', 'thinking.min': 'Thinking budget min', 'thinking.max': 'Thinking budget max', 'thinking.zero-allowed': 'Thinking can be turned off (0)', 'thinking.dynamic-allowed': 'Dynamic budget (-1)', 'models': 'Model list'};
  // Same allowlists as internal/configpatch: only values with a core meaning.
  const MODALITIES = ['text', 'image', 'audio', 'video', 'pdf'];
  const LEVELS = ['none', 'auto', 'minimal', 'low', 'medium', 'high', 'xhigh', 'max'];
  const BOOL_FIELDS = ['thinking.zero-allowed', 'thinking.dynamic-allowed'];
  const INT_FIELDS = {'max-context-length': [1, 100000000], 'thinking.min': [0, 10000000], 'thinking.max': [0, 10000000]};
  const ecpaBox = $('ecpa');
  const pendingList = $('pending'), pendingStatus = $('pending-status'), previewResult = $('preview-result');
  const pendingDetails = $('pending-details');
  const applyButton = $('apply'), applyStatus = $('apply-status'), historyList = $('history');
  const pending = new Map(), history = [];
  let previewed = null;
  // Config sections that can hold settings for this pair, most specific first.
  function kindsFor(pair) {
    if (pair.provider.indexOf('openai-compatible-') === 0) return ['openai-compatibility'];
    const out = [], family = pair.provider.toLowerCase();
    if (FAMILIES.includes(family) && pair.creds.some(c => c.kind !== 'oauth')) out.push(family + '-api-key');
    if (pair.creds.some(c => c.kind === 'oauth')) out.push('oauth-settings');
    return out;
  }
  function show(value) { return value === null || value === undefined ? 'not set' : Array.isArray(value) ? value.join(', ') || '[]' : typeof value === 'boolean' ? (value ? 'yes' : 'no') : String(value); }
  function fieldLabel(field) { return FIELD_LABELS[field] || field; }
  // A pinned model list is reported by its size.
  function showField(field, value) { return field === 'models' && typeof value === 'number' ? value + ' models' : show(value); }
  // The group index keeps two pinned API-key groups of one model apart.
  function changeKey(kind, target, field, group) { return [kind, target.provider, target.model_id, field, group === undefined ? '' : group].join('\u0000'); }
  // Sections are kept as raw text: parsing them could round large integers
  // in unrelated fields, which would then be written back.
  async function readSection(kind) {
    const response = await managementFetch('/v8/management/config/' + SECTION_PATHS[kind], {method: 'GET'});
    if (response.status === 404) {
      const probe = await managementFetch('/v8/management/config/config-version', {method: 'GET'});
      if (!probe.ok || !header(probe, 'ETag')) throw new Error('config unavailable');
      return {text: kind === 'oauth-settings' ? '{}' : '[]', etag: header(probe, 'ETag')};
    }
    if (!response.ok || !header(response, 'ETag')) throw new Error('config unavailable');
    return {text: await response.text(), etag: header(response, 'ETag')};
  }
  async function plan(kind, sectionText, action, items) {
    const body = '{"action":' + JSON.stringify(action) + ',"kind":' + JSON.stringify(kind) + ',"section":' + sectionText + ',' + JSON.stringify(action === 'propose' ? 'targets' : 'changes') + ':' + JSON.stringify(items) + '}';
    const response = await managementFetch('/v0/management/model-inspector/plan', {method: 'POST', headers: {'Content-Type': 'application/json'}, body});
    let data = null;
    try { data = await response.json(); } catch (_) { data = null; }
    if (!response.ok) { const err = new Error(data && typeof data.message === 'string' ? data.message : 'plan failed'); err.status = response.status; throw err; }
    return data;
  }
  // Model Meta Sync writes the same fields directly into the file. Writing is
  // blocked while it is enabled and configured to overwrite; fail closed.
  async function metaSyncBlock() {
    const response = await managementFetch('/v8/management/plugins', {method: 'GET'});
    if (!response.ok) return 'The plugin list could not be read, so an active Model Meta Sync cannot be ruled out. Writing is blocked.';
    const data = await response.json();
    const entries = (data && Array.isArray(data.plugins) ? data.plugins : []).filter(p => p && typeof p.id === 'string' && p.id.indexOf('model-meta-sync') === 0 && (p.enabled === true || p.effective_enabled === true || p.registered === true));
    for (const entry of entries) {
      const res = await managementFetch('/v8/management/config/plugins/configs/' + encodeURIComponent(entry.id), {method: 'GET'});
      const cfg = res.status === 404 ? {} : res.ok ? await res.json() : null;
      if (!cfg || typeof cfg !== 'object') return 'Model Meta Sync is enabled but its settings could not be read. Writing is blocked.';
      const runs = cfg.sync_on_start !== false || Number(cfg.interval_minutes) > 0;
      const mode = typeof cfg.mode === 'string' ? cfg.mode.toLowerCase() : 'missing';
      const overwrites = mode === 'always' || mode === 'overwrite' || mode === 'refresh' || (Array.isArray(cfg.overwrite_fields) && cfg.overwrite_fields.length > 0);
      if (runs && overwrites) return 'Model Meta Sync (' + entry.id + ') is enabled and overwrites model fields, so it would revert these changes. Set its sync_on_start to false and interval_minutes to 0, or its mode to missing without overwrite_fields, then preview again.';
    }
    return '';
  }
  function invalidatePreview() { previewed = null; applyButton.disabled = true; clear(previewResult); }
  // Changes are grouped by model; the header selects that model in the picker.
  function renderPending() {
    clear(pendingList);
    const groups = new Map();
    pending.forEach((item, key) => {
      const target = item.change.target, groupKey = [item.kind, target.provider, target.model_id].join('\u0000');
      if (!groups.has(groupKey)) groups.set(groupKey, {kind: item.kind, target, items: []});
      groups.get(groupKey).items.push({key, item});
    });
    groups.forEach(group => {
      const li = element('li', undefined, 'pending-group');
      li.appendChild(button(group.target.model_id + ' · ' + group.target.provider + ' · ' + KIND_LABELS[group.kind], 'btn small ghost pending-model', () => selectFromPending(group.target.provider, group.target.model_id)));
      const items = element('ul', undefined, 'list');
      group.items.forEach(({key, item}) => {
        const row = element('li', item.label + ' ');
        row.appendChild(button('Remove', 'btn small ghost', () => { pending.delete(key); invalidatePreview(); renderPending(); renderStrip(); }));
        items.appendChild(row);
      });
      li.appendChild(items);
      pendingList.appendChild(li);
    });
    pendingStatus.textContent = pending.size ? pending.size + ' pending change(s) in ' + groups.size + ' model(s)' : 'No pending changes.';
    pendingStatus.className = pending.size ? 'pill on' : 'pill';
  }
  // Selects a pending model in the picker. Filters are widened only as far as needed to show it.
  function selectFromPending(provider, model) {
    const key = matchKey(provider, model);
    if (!pairs.some(p => p.key === key)) providerFilter = '';
    if (!allPairs().some(p => p.key === key)) { search.value = ''; kind.value = ''; match.value = ''; state.value = ''; }
    selected = key;
    render(true);
    pendingDetails.open = true;
    if (typeof strip.scrollIntoView === 'function') strip.scrollIntoView({block: 'start'});
  }
  function queue(kind, change, label) {
    pending.set(changeKey(kind, change.target, change.field, change.group), {kind, change, label});
    invalidatePreview(); renderPending();
  }
  function unqueue(kind, target, field) {
    if (pending.delete(changeKey(kind, target, field))) { invalidatePreview(); renderPending(); }
  }
  function changeLabel(target, field, change) {
    return target.provider + ' / ' + target.model_id + ': ' + fieldLabel(field) + ' → ' + (change.delete ? 'remove' : show(change.value));
  }
  function proposalChange(target, p) {
    const change = {target, field: p.field, value: p.proposed};
    if (p.current_present) change.expect = p.current; else change.expect_absent = true;
    return change;
  }
  // Compares like configpatch.Equal: numbers by value, lists as case-insensitive sets.
  function sameValue(field, a, b) {
    if (a === null || a === undefined || b === null || b === undefined) return false;
    if (Array.isArray(a) || Array.isArray(b)) {
      const norm = v => Array.isArray(v) ? [...new Set(v.map(x => String(x).trim().toLowerCase()))].sort().join('\u0000') : null;
      return norm(a) !== null && norm(a) === norm(b);
    }
    if (INT_FIELDS[field]) return Number(a) === Number(b);
    return a === b;
  }
  // Rows with a vendor value to compare; capabilities and the thinking flags have none.
  const COMPARED_FIELDS = ['display-name', 'max-context-length', 'output-limit', 'input-modalities', 'vision', 'output-modalities', 'thinking.levels', 'thinking.min', 'thinking.max'];
  const isMissing = v => v === undefined || v === null || v === '';
  // True only when both values are known and differ. Lists are case-insensitive sets.
  function compareRow(spec, currentValue, vendorValue) {
    if (!COMPARED_FIELDS.includes(spec.field) || isMissing(currentValue) || isMissing(vendorValue)) return false;
    const setOf = list => [...new Set(list.map(x => String(x).trim().toLowerCase()))].sort().join('\u0000');
    if (Array.isArray(currentValue) || Array.isArray(vendorValue)) {
      return !Array.isArray(currentValue) || !Array.isArray(vendorValue) || setOf(currentValue) !== setOf(vendorValue);
    }
    if (typeof currentValue === 'number' && typeof vendorValue === 'number') return currentValue !== vendorValue;
    if (typeof currentValue === 'boolean' || typeof vendorValue === 'boolean') return currentValue !== vendorValue;
    return String(currentValue).trim().toLowerCase() !== String(vendorValue).trim().toLowerCase();
  }
  const hasImage = list => Array.isArray(list) && list.some(x => String(x).toLowerCase() === 'image');
  // The value that applies: the plan's configured value, else the CLIProxyAPI catalog default.
  function effectiveCurrent(spec, proposals, core) {
    const p = proposals[spec.proposal || spec.field];
    if (p && p.current_present) return spec.field === 'vision' ? hasImage(p.current) : p.current;
    return core ? spec.core(core) : undefined;
  }
  // Compared rows that differ and are not already counted as editable differences.
  function otherDifferences(reference, proposals, core) {
    return ROWS.filter(spec => COMPARED_FIELDS.includes(spec.field)).filter(spec => {
      const p = proposals[spec.proposal || spec.field];
      if (p && (p.status === 'missing' || p.status === 'differs')) return false;
      return compareRow(spec, effectiveCurrent(spec, proposals, core), spec.vendor(reference || {}, {}));
    }).map(spec => spec.field);
  }

  // ---- Background difference screening: silent, it only marks the picker ----
  const SCREEN_MS = 10 * 60 * 1000;
  // pairKey -> {count, fields}; only pairs with differences are stored.
  let diffs = new Map(), screenRun = 0;
  function diffText(count) { return count + (count === 1 ? ' difference' : ' differences'); }
  function otherText(count) { return count + (count === 1 ? ' other difference' : ' other differences'); }
  function diffSummary(diff) {
    if (diff.count && diff.other) return diff.count + ' editable · ' + otherText(diff.other);
    return diff.count ? diffText(diff.count) : otherText(diff.other);
  }
  // Each run schedules the next one; a run that was superseded stops the chain.
  async function screenDiffs() {
    const run = ++screenRun;
    setTimeout(() => { if (run === screenRun) screenDiffs(); }, SCREEN_MS);
    try {
      const byKind = new Map();
      pairMap(() => true).forEach(p => kindsFor(p).forEach(k => { if (!byKind.has(k)) byKind.set(k, []); byKind.get(k).push(p); }));
      const found = new Map(), cores = new Map();
      // One CLIProxyAPI catalog read per channel; a failed read means no core values.
      for (const p of pairMap(() => true).values()) {
        if (p.provider.startsWith('openai-compatible-') || cores.has(coreChannel(p.provider))) continue;
        cores.set(coreChannel(p.provider), await coreModels(coreChannel(p.provider)));
        if (run !== screenRun) return;
      }
      for (const [k, list] of byKind) {
        const section = await readSection(k);
        if (run !== screenRun) return;
        for (let i = 0; i < list.length; i += 512) {
          const data = await plan(k, section.text, 'propose', list.slice(i, i + 512).map(p => ({provider: p.provider, model_id: p.model})));
          if (run !== screenRun) return;
          (data && Array.isArray(data.targets) ? data.targets : []).forEach(t => {
            if (!t || t.error || !Array.isArray(t.proposals)) return;
            const fields = t.proposals.filter(p => p && (p.status === 'missing' || p.status === 'differs')).map(p => p.field);
            const byField = {};
            t.proposals.forEach(p => { if (p && p.field) byField[p.field] = p; });
            const list = t.provider.startsWith('openai-compatible-') ? null : cores.get(coreChannel(t.provider));
            const core = Array.isArray(list) ? list.find(m => m && m.id === t.model_id) || null : null;
            const other = otherDifferences(t.reference_values, byField, core);
            if (!fields.length && !other.length) return;
            const key = matchKey(t.provider, t.model_id), entry = found.get(key) || {count: 0, fields: [], other: new Set()};
            entry.count += fields.length; entry.fields.push(...fields); other.forEach(f => entry.other.add(f)); found.set(key, entry);
          });
        }
      }
      if (run !== screenRun) return;
      diffs = new Map([...found].map(([key, e]) => [key, {count: e.count, other: e.other.size, fields: [...new Set(e.fields)]}]));
      renderPicker(false);
    } catch (_) { /* Screening never reports errors; the markers simply stay as they were. */ }
  }

  // ---- Selected model: aliases, core catalog, proposals per config section ----
  let aliasCache = null; // Promise of the oauth.model-alias map
  const coreCache = new Map(); // channel -> Promise of model list or null
  const CORE_CHANNELS = {'gemini-cli': 'gemini'};
  function coreChannel(provider) { const p = provider.toLowerCase(); return CORE_CHANNELS[p] || p; }
  function loadAliases() {
    if (!aliasCache) {
      aliasCache = managementFetch('/v8/management/config/oauth/model-alias', {method: 'GET'})
        .then(r => r.status === 404 ? {} : r.ok ? r.json() : null).catch(() => null);
    }
    return aliasCache;
  }
  function coreModels(channel) {
    if (!coreCache.has(channel)) {
      coreCache.set(channel, managementFetch('/v8/management/routing/model-definitions/' + encodeURIComponent(channel), {method: 'GET'})
        .then(r => r.ok ? r.json() : null).then(d => d && Array.isArray(d.models) ? d.models : null).catch(() => null));
    }
    return coreCache.get(channel);
  }
  // Global aliases live in oauth.model-alias.<channel>; the registry does not
  // expose them, so they are reconstructed from the config.
  function globalAlias(aliases, channel, model) {
    if (!aliases || typeof aliases !== 'object') return null;
    const key = Object.keys(aliases).find(k => k.toLowerCase() === channel);
    const list = key && Array.isArray(aliases[key]) ? aliases[key].filter(e => e && e.alias === model && typeof e.name === 'string') : [];
    if (!list.length) return null;
    return {channel, names: [...new Set(list.map(e => e.name))], fork: list.some(e => e.fork === true)};
  }
  // Live provider values, best effort. The api-call answer is parsed in memory
  // and only the values reach the page; one call per URL and auth index.
  const liveCache = new Map();
  function providerCall(request) {
    const key = request.url + '\u0000' + request.auth_index;
    if (!liveCache.has(key)) {
      liveCache.set(key, managementFetch('/v8/management/requests/api-call', {method: 'POST', headers: {'Content-Type': 'application/json'}, body: JSON.stringify({auth_index: request.auth_index, method: request.method, url: request.url, header: request.header})})
        .then(r => r.ok ? r.json() : null).then(d => d && d.status_code === 200 && typeof d.body === 'string' ? d.body : null).catch(() => null));
    }
    return liveCache.get(key);
  }
  async function fetchLive(request, modelID) {
    try {
      const body = await providerCall(request);
      if (body === null) return null;
      const response = await managementFetch('/v0/management/model-inspector/live', {method: 'POST', headers: {'Content-Type': 'application/json'}, body: JSON.stringify({format: request.format, model_id: modelID, body})});
      if (!response.ok) return null;
      const data = await response.json();
      if (!data || typeof data !== 'object') return null;
      return {values: data.found === true && data.values && typeof data.values === 'object' ? data.values : {}, model_id: typeof data.model_id === 'string' ? data.model_id : modelID};
    } catch (_) { return null; }
  }
  let view = null, modelGeneration = 0;
  async function showModel() {
    const generation = ++modelGeneration;
    view = null; clear(modelInfo); clear(strip);
    const pair = pairs.find(p => p.key === selected);
    if (!pair) return;
    const kinds = kindsFor(pair);
    const target = {provider: pair.provider, model_id: pair.model};
    const entry = matches ? matches.get(pair.key) : null;
    const v = {pair, kinds, kind: kinds[0] || '', plans: {}, target, entry, alias: null, aliasError: false, core: undefined, coreChannel: '', loading: true};
    view = v; renderStrip();
    // A newer selection supersedes this one; stop issuing requests for it.
    const stale = () => generation !== modelGeneration;
    try {
      if (pair.creds.some(c => c.kind === 'oauth') && !pair.provider.startsWith('openai-compatible-')) {
        const aliases = await loadAliases();
        if (stale()) return;
        if (aliases === null) v.aliasError = true;
        v.alias = globalAlias(aliases, pair.provider.toLowerCase(), pair.model);
      }
      const upstream = v.alias && v.alias.names.length === 1 ? v.alias.names[0] : '';
      for (const k of kinds) {
        try {
          const section = await readSection(k);
          if (stale()) return;
          const t = upstream ? Object.assign({}, target, {match_id: upstream}) : target;
          const data = await plan(k, section.text, 'propose', [t]);
          if (stale()) return;
          const planned = data && Array.isArray(data.targets) ? data.targets[0] : null;
          if (!planned || !Array.isArray(planned.proposals)) throw new Error('invalid proposals');
          v.plans[k] = {planned};
        } catch (err) {
          v.plans[k] = {error: err && err.status === 400 ? 'This core or plugin version cannot edit ' + KIND_LABELS[k] + '.' : 'The config values could not be read. Check authentication and try again.'};
        }
      }
      // Prefer the first section that actually holds this model.
      const usable = kinds.find(k => v.plans[k] && v.plans[k].planned && !v.plans[k].planned.error);
      if (usable && !v.userKind) v.kind = usable;
      const planned = currentPlan(v);
      // Live values load in the background and never delay the first render.
      if (planned && !planned.error && planned.live_request && !stale()) {
        fetchLive(planned.live_request, planned.match_id || pair.model).then(result => {
          if (stale()) return;
          v.live = result || {error: true};
          if (result && view === v) renderStrip();
        });
      }
      const coreID = upstream || (planned && planned.alias && planned.upstream) || pair.model;
      v.coreID = coreID;
      if (!pair.provider.startsWith('openai-compatible-')) {
        v.coreChannel = coreChannel(pair.provider);
        const list = await coreModels(v.coreChannel);
        v.core = list ? list.find(m => m && m.id === coreID) || null : undefined;
      }
    } finally {
      v.loading = false;
      if (generation === modelGeneration) renderStrip();
    }
  }
  function currentPlan(v) { const p = v.plans[v.kind]; return p && p.planned ? p.planned : null; }
  function optional(o) { return o && o.Present === true ? o.Value : undefined; }
  function vendorValues(v) {
    const planned = Object.values(v.plans).map(p => p.planned).find(p => p && p.reference_values);
    if (planned) return planned.reference_values;
    return v.entry && v.entry.match && v.entry.match.status === 'exact' && v.entry.reference ? v.entry.reference : null;
  }
  // models.dev names the budget option "budget_tokens"; "budget" is accepted too.
  function reasoningOption(ref, kindName) {
    const options = optional(ref.reasoning_options);
    const kinds = kindName === 'budget' ? ['budget', 'budget_tokens'] : [kindName];
    return Array.isArray(options) ? options.find(o => o && kinds.includes(o.Kind)) : undefined;
  }
  function lower(list) { return Array.isArray(list) ? list.map(x => String(x).toLowerCase()) : undefined; }
  // Live provider values win over models.dev when present.
  const liveOr = (lv, key, fallback) => lv && lv[key] !== undefined && lv[key] !== null ? lv[key] : fallback;
  // One spec per row; every card renders the same rows so values line up.
  const ROWS = [
    {section: 'Basics'},
    {field: 'display-name', vendor: (r, lv) => liveOr(lv, 'display_name', optional(r.name)), live: 'display_name', core: m => m.display_name},
    {field: 'max-context-length', vendor: (r, lv) => liveOr(lv, 'context_length', optional(r.context_limit)), live: 'context_length', core: m => m.context_length || m.inputTokenLimit},
    {field: 'output-limit', label: 'Max output tokens', readOnly: 'The core has no per-model output-limit field.', vendor: (r, lv) => liveOr(lv, 'max_output_tokens', optional(r.output_limit)), live: 'max_output_tokens', core: m => m.max_completion_tokens || m.outputTokenLimit},
    {section: 'Input & output types'},
    {field: 'input-modalities', vendor: (r, lv) => liveOr(lv, 'input_modalities', optional(r.input_modalities)), live: 'input_modalities', core: m => lower(m.supportedInputModalities)},
    {field: 'vision', label: 'Vision (image input)', proposal: 'input-modalities', live: 'input_modalities', readOnly: 'The core stores vision only as an input type of OpenAI-compatible models.', vendor: (r, lv) => { const list = liveOr(lv, 'input_modalities', optional(r.input_modalities)); return Array.isArray(list) && list.some(x => String(x).toLowerCase() === 'image') ? true : optional(r.attachment); }, core: m => { const list = lower(m.supportedInputModalities); return list ? list.includes('image') : undefined; }},
    {field: 'output-modalities', vendor: (r, lv) => liveOr(lv, 'output_modalities', optional(r.output_modalities)), live: 'output_modalities', core: m => lower(m.supportedOutputModalities)},
    {section: 'Reasoning'},
    {field: 'thinking.levels', vendor: r => { const o = reasoningOption(r, 'effort'); return o ? optional(o.Values) : undefined; }, core: m => m.thinking && m.thinking.levels},
    {field: 'thinking.min', vendor: r => { const o = reasoningOption(r, 'budget'); return o ? optional(o.Min) : undefined; }, core: m => m.thinking && m.thinking.levels ? undefined : m.thinking && m.thinking.min},
    {field: 'thinking.max', vendor: r => { const o = reasoningOption(r, 'budget'); return o ? optional(o.Max) : undefined; }, core: m => m.thinking && m.thinking.levels ? undefined : m.thinking && m.thinking.max},
    {field: 'thinking.zero-allowed', vendor: () => undefined, core: m => m.thinking ? m.thinking.zero_allowed === true : undefined},
    {field: 'thinking.dynamic-allowed', vendor: () => undefined, core: m => m.thinking ? m.thinking.dynamic_allowed === true : undefined},
    {section: 'Capabilities'},
    {field: 'capabilities', label: 'Model capabilities', readOnly: 'The core has no per-model capability fields.', live: 'reasoning', vendor: (r, lv) => capabilityList([['Reasoning', liveOr(lv, 'reasoning', optional(r.reasoning))], ['Tool calls', optional(r.tool_call)], ['Structured output', optional(r.structured_output)], ['Attachments', optional(r.attachment)], ['Temperature', optional(r.temperature)]]), core: m => capabilityList([['Reasoning', m.thinking ? true : undefined], ['Web search', m.supports_web_search === true ? true : undefined]])}
  ];
  function capabilityList(pairsList) { const known = pairsList.filter(p => p[1] !== undefined); return known.length ? known : undefined; }
  function valueNode(value) {
    if (value === undefined || value === null || value === '') return element('span', '—', 'value');
    if (Array.isArray(value) && value.length && Array.isArray(value[0])) {
      const chips = element('span', undefined, 'chips');
      value.forEach(([name, ok]) => chips.appendChild(element('span', (ok ? '✓ ' : '✗ ') + name, 'chip ' + (ok ? 'yes' : 'no'))));
      return chips;
    }
    if (Array.isArray(value)) {
      const chips = element('span', undefined, 'chips');
      if (!value.length) chips.appendChild(element('span', '[]', 'chip'));
      value.forEach(x => chips.appendChild(element('span', String(x), 'chip')));
      return chips;
    }
    if (typeof value === 'boolean') return element('span', value ? '✓ yes' : '✗ no', 'chip ' + (value ? 'yes' : 'no'));
    return element('span', typeof value === 'number' ? value.toLocaleString('en-US') : String(value), 'value');
  }
  // Cards share one row grid (CSS subgrid) so a field lines up across all three.
  function card(title, subtitle, tone) {
    const box = element('div', undefined, 'card ' + tone);
    if (box.style && typeof box.style.setProperty === 'function') box.style.setProperty('--rows', String(ROWS.length + 2));
    const head = element('div', undefined, 'card-head');
    head.appendChild(element('h3', title));
    head.appendChild(element('p', subtitle, 'hint'));
    box.appendChild(head);
    box.head = head;
    return box;
  }
  function row(box, label) {
    const r = element('div', undefined, 'row');
    r.appendChild(element('span', label, 'label'));
    box.appendChild(r);
    return r;
  }
  function badge(text, className) { return element('span', text, 'badge ' + className); }
  function renderInfo(v) {
    clear(modelInfo);
    const p = v.pair;
    modelInfo.appendChild(element('p', p.model, 'title'));
    modelInfo.appendChild(tint(badge(providerLabel(p.provider), 'prov'), p.provider));
    [...new Set(p.creds.map(c => labelKind(c.kind)))].forEach(k => modelInfo.appendChild(badge(k, 'kind')));
    modelInfo.appendChild(badge(p.creds.length + ' credential(s)', 'count'));
    const st = matchStatus(p.provider, p.model);
    modelInfo.appendChild(badge(MATCH_LABELS[st] || st, st));
    const diff = diffs.get(p.key);
    if (diff) modelInfo.appendChild(badge(diffSummary(diff), 'diff'));
    let aliasText = 'native model ID';
    const planned = currentPlan(v);
    if (v.alias) aliasText = 'global alias oauth.model-alias/' + v.alias.channel + ': ' + v.alias.names.join(' | ') + ' → ' + p.model + (v.alias.fork ? ' (fork: original also listed)' : '') + (v.alias.names.length > 1 ? ' (round-robin pool; vendor values not matched)' : '');
    else if (planned && planned.alias) aliasText = 'provider alias: ' + planned.upstream + ' → ' + planned.alias;
    else if (v.aliasError) aliasText = 'alias status unknown (oauth.model-alias could not be read)';
    modelInfo.appendChild(badge(aliasText, 'alias'));
    const ref = planned && planned.reference ? planned.reference : v.entry && v.entry.match ? v.entry.match.match : null;
    if (ref) modelInfo.appendChild(element('p', 'models.dev: ' + ref.provider_id + ' / ' + ref.model_id + ' (' + (RULE_LABELS[ref.rule] || ref.rule) + ').', 'hint'));
    const candidates = (v.entry && v.entry.match && Array.isArray(v.entry.match.candidates)) ? v.entry.match.candidates : [];
    if (!ref && candidates.length) modelInfo.appendChild(element('p', 'Suggestions only, not used: ' + candidates.map(r => r.provider_id + ' / ' + r.model_id + ' (' + (RULE_LABELS[r.rule] || r.rule) + ')').join('; '), 'hint'));
    if (planned && planned.path) modelInfo.appendChild(element('p', 'Config entry: ' + planned.path, 'hint'));
  }
  function renderStrip() {
    const v = view;
    if (!v) return;
    renderInfo(v);
    clear(strip);
    const planned = currentPlan(v);
    const proposals = {};
    if (planned && !planned.error) planned.proposals.forEach(p => { proposals[p.field] = p; });
    const ref = vendorValues(v);
    let note = '';
    const plan = v.plans[v.kind];
    if (v.loading) note = 'Loading config…';
    else if (!v.kind) note = 'Not editable: the core has no config section for this provider type.';
    else if (plan && plan.error) note = plan.error;
    else if (planned && planned.error) note = 'Not editable in ' + KIND_LABELS[v.kind] + ': ' + planned.error;
    const current = card('Current', note || 'Settings in ' + KIND_LABELS[v.kind] + '. Edits are queued automatically.', 'current');
    if (v.kinds.length > 1) {
      const switcher = element('div', undefined, 'kind-switch');
      v.kinds.forEach(k => {
        const b = button(KIND_LABELS[k], 'tab', () => { v.kind = k; v.userKind = true; renderStrip(); });
        b.setAttribute('aria-selected', String(k === v.kind));
        switcher.appendChild(b);
      });
      current.head.appendChild(switcher);
    }
    const pinGroups = planned && Array.isArray(planned.pin_groups) ? planned.pin_groups.filter(g => g && typeof g.index === 'number') : [];
    if (pinGroups.length) current.head.appendChild(pinBox(v, pinGroups));
    const lv = v.live && v.live.values ? v.live.values : {};
    const hasLive = Object.keys(lv).some(k => lv[k] !== undefined && lv[k] !== null);
    const refText = ref && ref.source ? 'models.dev ' + ref.provider_id + ' / ' + ref.model_id + ' · retrieved ' + ref.source.RetrievedAt : 'No exact models.dev match.';
    const vendor = card('Vendor', hasLive ? 'Provider (live) + ' + refText : refText, 'vendor');
    const coreTitle = v.pair.provider.startsWith('openai-compatible-') ? 'OpenAI-compatible providers have no CLIProxyAPI catalog entry.' : v.loading ? 'Loading…' : v.core ? 'CLIProxyAPI model definition for channel ' + v.coreChannel + '.' : v.core === null ? 'Not in the CLIProxyAPI catalog for channel ' + v.coreChannel + '.' : 'CLIProxyAPI catalog unavailable.';
    const core = card('CLIProxyAPI catalog', coreTitle, 'core');
    const vals = {};
    ROWS.forEach(spec => {
      if (spec.section) {
        [current, vendor, core].forEach(c => c.appendChild(element('div', spec.section, 'section-title')));
        return;
      }
      const label = spec.label || fieldLabel(spec.field);
      const coreValue = v.core ? spec.core(v.core) : undefined;
      const vendorValue = spec.vendor(ref || {}, lv);
      vals[spec.field] = {vendor: vendorValue, core: coreValue, live: !!(spec.live && lv[spec.live] !== undefined && lv[spec.live] !== null)};
      const vendorRow = row(vendor, label);
      vendorRow.appendChild(valueNode(vendorValue));
      if (spec.live && lv[spec.live] !== undefined && lv[spec.live] !== null) vendorRow.appendChild(element('span', 'live', 'src'));
      else if (spec.live && ref && vendorValue !== undefined) vendorRow.appendChild(element('span', 'models.dev', 'src'));
      const coreRow = row(core, label);
      coreRow.appendChild(valueNode(coreValue));
      const currentR = row(current, label), writable = !!proposals[spec.proposal || spec.field];
      currentRow(currentR, spec, proposals[spec.proposal || spec.field], coreValue, vendorValue, v);
      // Differences are shown on every row, including those that cannot be edited here.
      if (compareRow(spec, effectiveCurrent(spec, proposals, v.core), vendorValue)) {
        [vendorRow, coreRow, currentR].forEach(r => { r.className = 'row row-diff'; });
        currentR.appendChild(element('span', 'Differs from vendor' + (writable ? '' : ' (not editable here)'), 'hint diff-note'));
      }
    });
    current.appendChild(planned && !planned.error && planned.proposals.length ? formActions(v, planned) : element('div'));
    vendor.appendChild(element('div')); core.appendChild(element('div'));
    [current, vendor, core].forEach(c => strip.appendChild(c));
    renderEcpa(v, vals, ref);
  }
  // Values for EasyCLIProxyAPI's client model dialogs (e.g. ZCode): those settings
  // live in EasyCLIProxyAPI, not in the core, so the page only shows them to copy.
  function ecpaLines(v, vals, ref) {
    const pick = field => {
      const x = vals[field] || {};
      if (x.vendor !== undefined && x.vendor !== null) return [x.vendor, x.live ? 'live' : 'models.dev'];
      if (x.core !== undefined && x.core !== null) return [x.core, 'CLIProxyAPI catalog'];
      return [undefined, ''];
    };
    const has = (list, name) => Array.isArray(list) ? list.some(x => String(x).toLowerCase() === name) : undefined;
    const yesNo = b => b === undefined ? undefined : b ? 'yes' : 'no';
    const [ctx, ctxSrc] = pick('max-context-length'), [out, outSrc] = pick('output-limit');
    const [types, typesSrc] = pick('input-modalities'), [vision, visionSrc] = pick('vision');
    let [levels, levelsSrc] = pick('thinking.levels');
    if (Array.isArray(levels)) levels = levels.map(l => String(l).toLowerCase() === 'none' ? 'disabled' : String(l).toLowerCase());
    const structured = ref ? optional(ref.structured_output) : undefined;
    return [
      ['Context window (tokens)', ctx, ctxSrc],
      ['Max output tokens', out, outSrc],
      ['Reasoning levels', levels, levelsSrc],
      ['Image (Vision)', yesNo(vision), visionSrc],
      ['PDF', yesNo(has(types, 'pdf')), types ? typesSrc : ''],
      ['Video', yesNo(has(types, 'video')), types ? typesSrc : ''],
      ['Structured output (JSON Schema)', yesNo(structured), structured === undefined ? '' : 'models.dev'],
      ['Native web search', undefined, ''],
      ['Mid-conversation system messages', undefined, '']
    ];
  }
  function renderEcpa(v, vals, ref) {
    const lines = ecpaLines(v, vals, ref);
    renderEcpaView(v.pair.model, v.pair.provider, lines);
    // The values travel in the URL fragment, so the new window needs no key and
    // makes no requests; EasyCLIProxyAPI opens it in the system browser.
    const payload = JSON.stringify({model: v.pair.model, provider: v.pair.provider, lines: lines.map(([label, value, src]) => [label, value === undefined ? null : value, src])});
    ecpaBox.appendChild(button('Open in new window', 'btn small', () => {
      window.open(location.href.split('#')[0] + '#ecpa=' + encodeURIComponent(payload), '_blank', 'noopener');
    }));
  }
  // Strict reader for a fragment that anyone could craft: only short text values.
  function parseEcpaFragment(hash) {
    if (typeof hash !== 'string' || hash.indexOf('#ecpa=') !== 0 || hash.length > 8192) return null;
    try {
      const d = JSON.parse(decodeURIComponent(hash.slice(6)));
      const text = (s, max) => typeof s === 'string' && s.length <= max;
      const val = x => x === null || typeof x === 'number' || text(x, 200) || (Array.isArray(x) && x.length <= 20 && x.every(y => text(y, 40)));
      if (!d || !text(d.model, 256) || !text(d.provider, 256) || !Array.isArray(d.lines) || d.lines.length > 20) return null;
      if (!d.lines.every(l => Array.isArray(l) && l.length === 3 && text(l[0], 80) && val(l[1]) && text(l[2], 40))) return null;
      return {model: d.model, provider: d.provider, lines: d.lines.map(([label, value, src]) => [label, value === null ? undefined : value, src])};
    } catch (_) { return null; }
  }
  function renderEcpaView(model, provider, lines) {
    clear(ecpaBox);
    ecpaBox.appendChild(element('h3', 'For EasyCLIProxyAPI client dialogs · ' + model + ' · ' + provider));
    ecpaBox.appendChild(element('p', 'Clients such as ZCode take these values from their model dialog in EasyCLIProxyAPI, not from CLIProxyAPI. Enter them there and save. Unknown values are not stated by any source.', 'hint'));
    const list = element('dl', undefined, 'ecpa-list');
    lines.forEach(([label, value, src]) => {
      list.appendChild(element('dt', label));
      const dd = element('dd'); dd.appendChild(valueNode(value === undefined ? 'not stated' : value));
      if (src) dd.appendChild(element('span', src, 'src'));
      list.appendChild(dd);
    });
    ecpaBox.appendChild(list);
    const text = model + ' (' + provider + ')\n' + lines.map(([label, value, src]) => label + ': ' + (value === undefined ? 'not stated' : show(value)) + (src ? ' [' + src + ']' : '')).join('\n');
    ecpaBox.appendChild(button('Copy values', 'btn small', async () => {
      try { await navigator.clipboard.writeText(text); copyNote.textContent = 'Copied.'; }
      catch (_) { copyNote.textContent = 'Copying is not available here; select the values instead.'; }
    }));
    const copyNote = element('span', '', 'hint');
    ecpaBox.appendChild(copyNote);
  }
  function formActions(v, planned) {
    const box = element('div', undefined, 'form-actions');
    const usable = planned.proposals.filter(p => p.proposed !== undefined && p.proposed !== null && (p.status === 'missing' || p.status === 'differs'));
    const take = button('Use all vendor values', 'btn small', () => {
      if (usable.some(p => THINKING_FIELDS.includes(p.field))) seedThinking(v, usable.map(p => p.field));
      usable.forEach(p => { const change = proposalChange(v.target, p); queue(v.kind, change, changeLabel(v.target, p.field, change)); });
      renderStrip();
    });
    take.disabled = !usable.length;
    box.appendChild(take);
    const queued = planned.proposals.some(p => pending.has(changeKey(v.kind, v.target, p.field)));
    const reset = button('Reset form', 'btn small ghost', () => { planned.proposals.forEach(p => unqueue(v.kind, v.target, p.field)); renderStrip(); });
    reset.disabled = !queued;
    box.appendChild(reset);
    return box;
  }
  // An API-key group without a models list serves the core default catalog, so its
  // per-model settings cannot be stored. Pinning writes the catalog list into the group.
  const PIN_TEXT = "This API-key group has no model list, so CLIProxyAPI serves its default catalog and per-model settings cannot be stored. Pin the list to edit this model: the group gets exactly today's default models; later catalog additions are not offered by this group until you remove the list again.";
  function groupName(g) { return typeof g.name === 'string' && g.name ? g.name : 'group ' + g.index; }
  function pinBox(v, groups) {
    const box = element('div', undefined, 'pin-box');
    box.appendChild(element('p', PIN_TEXT));
    let choice = null;
    if (groups.length > 1) {
      choice = element('select');
      choice.setAttribute('aria-label', 'API-key group to pin');
      groups.forEach(g => { const o = element('option', groupName(g)); o.value = String(g.index); choice.appendChild(o); });
      box.appendChild(choice);
    }
    box.appendChild(button('Pin model list', 'btn small', () => {
      const group = choice && groups.find(g => String(g.index) === choice.value) || groups[0];
      return pinModelList(v, group);
    }));
    return box;
  }
  // Queues the channel's CLIProxyAPI catalog list as the group's models; only the
  // queued change is written, after the usual preview.
  async function pinModelList(v, group) {
    const list = await coreModels(v.coreChannel);
    const ids = Array.isArray(list) ? [...new Set(list.map(m => m && typeof m.id === 'string' ? m.id : '').filter(Boolean))] : [];
    if (!ids.includes(v.coreID)) { applyStatus.textContent = 'The CLIProxyAPI catalog for this channel is unavailable or does not list this model; the list cannot be pinned.'; return; }
    const name = typeof group.name === 'string' && group.name ? group.name : String(group.index);
    queue(v.kind, {target: v.target, field: 'models', group: group.index, value: ids, expect_absent: true}, v.pair.provider + ': pin model list of group ' + name + ' (' + ids.length + ' models)');
    renderStrip();
  }
  function currentRow(r, spec, p, coreValue, vendorValue, v) {
    if (!p) {
      // Not writable here: show what applies instead and why.
      if (coreValue !== undefined && coreValue !== null && spec.field !== 'capabilities') {
        const effective = element('span', undefined, 'change');
        effective.appendChild(element('span', 'CLIProxyAPI default:', 'hint'));
        effective.appendChild(valueNode(coreValue));
        r.appendChild(effective);
      } else r.appendChild(element('span', '—', 'value'));
      r.appendChild(element('span', spec.readOnly || readOnlyReason(v, spec.field), 'hint'));
      return;
    }
    if (spec.field === 'vision') { r.appendChild(visionEditor(p, v)); return; }
    const item = pending.get(changeKey(v.kind, v.target, p.field));
    if (item) {
      const shown = element('span', undefined, 'change');
      shown.appendChild(element('del', p.current_present ? show(p.current) : 'not set', 'old'));
      shown.appendChild(element('span', '→ ' + (item.change.delete ? 'remove' : show(item.change.value)), 'new'));
      shown.appendChild(button('↺ Revert', 'btn small ghost', () => { unqueue(v.kind, v.target, p.field); renderStrip(); }));
      r.appendChild(shown);
    } else if (!p.current_present) {
      // The editor shows a configured value itself; an empty one needs context.
      r.appendChild(element('span', 'not set' + (coreValue !== undefined && coreValue !== null ? ' · CLIProxyAPI default: ' + show(coreValue) : ''), 'hint'));
    } else if (BOOL_FIELDS.includes(p.field)) {
      r.appendChild(element('span', 'configured: ' + show(p.current), 'hint'));
    }
    r.appendChild(editor(p, item, v, vendorValue === undefined ? coreValue : vendorValue));
    // Core ThinkingSupport: levels switch the model to level-based reasoning, and
    // a configured thinking object replaces the catalog profile as a whole.
    if (p.field === 'thinking.levels') r.appendChild(element('span', 'When levels are set, the core uses them instead of the token budget below. Reasoning settings replace the catalog profile as a whole, so the first change copies the remaining CLIProxyAPI catalog values.', 'hint'));
    if (p.proposed !== undefined && p.proposed !== null && p.status !== 'equal') {
      r.appendChild(button('Use vendor value', 'btn small', () => edit(v, p, p.proposed)));
    }
  }
  // Vision is the image entry of the input types; it switches the same list as
  // the input-modalities proposal (OpenAI-compatible models only).
  function visionEditor(p, v) {
    const item = pending.get(changeKey(v.kind, v.target, p.field));
    const list = item ? (item.change.delete ? null : item.change.value) : p.current_present ? p.current : null;
    const names = Array.isArray(list) ? list.map(x => String(x)) : [];
    const on = names.some(x => x.toLowerCase() === 'image');
    const l = element('label', undefined, 'switch');
    const box = element('input'); box.type = 'checkbox'; box.checked = on;
    box.setAttribute('aria-label', 'Vision (image input)');
    box.addEventListener('change', () => {
      const rest = names.filter(x => x.toLowerCase() !== 'image');
      const next = box.checked ? [...rest, 'image'] : rest;
      edit(v, p, next.length ? next : null);
    });
    l.appendChild(box); l.appendChild(element('span', on ? 'on' : 'off'));
    return l;
  }
  function readOnlyReason(v, field) {
    if (v.loading) return '';
    if (v.kind === 'oauth-settings') return 'OAuth channels: the core only allows the context window here.';
    if (!v.kind) return 'Not configurable for this provider type.';
    const p = v.plans[v.kind];
    if (!p || p.error || !currentPlan(v) || currentPlan(v).error) return 'Not configurable: no editable config entry.';
    if (/modalities$/.test(field) && v.kind !== 'openai-compatibility') return 'The core has no modality fields for ' + KIND_LABELS[v.kind] + 's.';
    return 'Not configurable for this entry.';
  }
  function editor(p, item, v, hint) {
    const value = item ? (item.change.delete ? null : item.change.value) : p.current_present ? p.current : null;
    const label = fieldLabel(p.field);
    if (INT_FIELDS[p.field] || p.field === 'display-name') {
      const input = element('input');
      input.type = INT_FIELDS[p.field] ? 'number' : 'text';
      if (INT_FIELDS[p.field]) { input.min = String(INT_FIELDS[p.field][0]); input.step = '1'; }
      input.value = value === null || value === undefined ? '' : String(value);
      if (hint !== undefined && hint !== null && !Array.isArray(hint)) input.placeholder = String(hint);
      input.setAttribute('aria-label', 'New ' + label);
      input.addEventListener('change', () => {
        const raw = input.value.trim();
        if (p.field === 'display-name') return edit(v, p, raw || null);
        if (!raw) return edit(v, p, null);
        const n = Number(raw), [lo, hi] = INT_FIELDS[p.field];
        if (!Number.isInteger(n) || n < lo || n > hi) { applyStatus.textContent = label + ' must be a whole number between ' + lo + ' and ' + hi + '.'; return; }
        edit(v, p, n);
      });
      return input;
    }
    if (BOOL_FIELDS.includes(p.field)) {
      const l = element('label', undefined, 'switch');
      const box = element('input'); box.type = 'checkbox'; box.checked = value === true;
      box.setAttribute('aria-label', label);
      box.addEventListener('change', () => edit(v, p, box.checked ? true : null));
      l.appendChild(box); l.appendChild(element('span', value === true ? 'on' : 'off'));
      return l;
    }
    const allowed = p.field === 'thinking.levels' ? LEVELS : MODALITIES;
    const chosen = new Set((Array.isArray(value) ? value : []).map(x => String(x).toLowerCase()));
    const group = element('span', undefined, 'chips');
    const boxes = [];
    allowed.forEach(name => {
      const l = element('label', undefined, 'chip');
      const box = element('input'); box.type = 'checkbox'; box.checked = chosen.has(name);
      box.setAttribute('aria-label', label + ' ' + name);
      box.addEventListener('change', () => {
        const next = allowed.filter((_, i) => boxes[i].checked);
        edit(v, p, next.length ? next : null);
      });
      boxes.push(box);
      l.appendChild(box); l.appendChild(element('span', name)); group.appendChild(l);
    });
    return group;
  }
  // The core uses a configured thinking object instead of the catalog profile
  // (it does not merge fields). When no thinking object is configured yet, the
  // first thinking change also queues the remaining catalog values, so the
  // written object keeps the model's profile apart from the edit.
  const THINKING_FIELDS = ['thinking.levels', 'thinking.min', 'thinking.max', 'thinking.zero-allowed', 'thinking.dynamic-allowed'];
  function coreThinkingValue(v, field) {
    const t = v.core && v.core.thinking;
    if (!t) return undefined;
    if (field === 'thinking.levels') { const l = Array.isArray(t.levels) ? t.levels.map(x => String(x).toLowerCase()).filter(x => LEVELS.includes(x)) : []; return l.length ? l : undefined; }
    if (field === 'thinking.min') return typeof t.min === 'number' && t.min > 0 ? t.min : undefined;
    if (field === 'thinking.max') return typeof t.max === 'number' && t.max > 0 ? t.max : undefined;
    if (field === 'thinking.zero-allowed') return t.zero_allowed === true ? true : undefined;
    if (field === 'thinking.dynamic-allowed') return t.dynamic_allowed === true ? true : undefined;
    return undefined;
  }
  function seedThinking(v, except) {
    const planned = currentPlan(v);
    if (!planned) return;
    const props = planned.proposals.filter(p => THINKING_FIELDS.includes(p.field));
    // An existing object is edited field by field; an earlier edit already seeded.
    if (!props.length || props.some(p => p.current_present || pending.has(changeKey(v.kind, v.target, p.field)))) return;
    props.forEach(p => {
      if (except.includes(p.field)) return;
      const value = coreThinkingValue(v, p.field);
      if (value === undefined) return;
      const change = {target: v.target, field: p.field, value, expect_absent: true};
      queue(v.kind, change, changeLabel(v.target, p.field, change) + ' (copied from CLIProxyAPI catalog)');
    });
  }
  // Every difference from the configured value is queued; equal values unqueue.
  function edit(v, p, value) {
    const target = v.target;
    if (value !== null && THINKING_FIELDS.includes(p.field)) seedThinking(v, [p.field]);
    if (value === null) {
      if (!p.current_present) unqueue(v.kind, target, p.field);
      else queue(v.kind, {target, field: p.field, delete: true, expect: p.current}, changeLabel(target, p.field, {delete: true}));
    } else if (p.current_present && sameValue(p.field, p.current, value)) {
      unqueue(v.kind, target, p.field);
    } else {
      const change = {target, field: p.field, value};
      if (p.current_present) change.expect = p.current; else change.expect_absent = true;
      queue(v.kind, change, changeLabel(target, p.field, change));
    }
    renderStrip();
  }

  $('queue-missing').addEventListener('click', async () => {
    const targets = {};
    pairs.forEach(p => {
      if (matchStatus(p.provider, p.model) !== 'exact') return;
      kindsFor(p).forEach(k => { (targets[k] = targets[k] || new Map()).set(p.key, {provider: p.provider, model_id: p.model}); });
    });
    if (!Object.keys(targets).length) { applyStatus.textContent = 'No matched, editable models among the filtered models.'; return; }
    let queued = 0, skipped = 0;
    applyStatus.textContent = 'Collecting vendor values…';
    try {
      for (const k of Object.keys(targets)) {
        const list = [...targets[k].values()];
        let section;
        try { section = await readSection(k); } catch (_) { skipped += list.length; continue; }
        for (let i = 0; i < list.length; i += 512) {
          let data;
          try { data = await plan(k, section.text, 'propose', list.slice(i, i + 512)); } catch (err) { if (err && err.status === 400) { skipped += list.length; break; } throw err; }
          (data && Array.isArray(data.targets) ? data.targets : []).forEach(t => {
            if (t.error || !Array.isArray(t.proposals)) { skipped++; return; }
            const target = {provider: t.provider, model_id: t.model_id};
            t.proposals.forEach(p => { if (p.status === 'missing') { const change = proposalChange(target, p); queue(k, change, changeLabel(target, p.field, change)); queued++; } });
          });
        }
      }
      applyStatus.textContent = queued + ' missing value(s) queued' + (skipped ? '; ' + skipped + ' model entr(ies) are not editable.' : '.');
      renderStrip();
    } catch (_) { applyStatus.textContent = 'Vendor values could not be collected. Check authentication and try again.'; }
  });
  $('clear-pending').addEventListener('click', () => { pending.clear(); invalidatePreview(); renderPending(); renderStrip(); applyStatus.textContent = ''; });
  $('preview').addEventListener('click', async () => {
    invalidatePreview();
    if (!pending.size) { applyStatus.textContent = 'Nothing to review.'; return; }
    applyStatus.textContent = 'Checking for Model Meta Sync…';
    try {
      const blocked = await metaSyncBlock();
      if (blocked) { applyStatus.textContent = blocked; return; }
      const byKind = new Map();
      pending.forEach(item => { if (!byKind.has(item.kind)) byKind.set(item.kind, []); byKind.get(item.kind).push(item.change); });
      const batches = [];
      for (const [k, changes] of byKind) {
        const section = await readSection(k);
        const data = await plan(k, section.text, 'apply', changes);
        if (!data || typeof data.section_json !== 'string' || !Array.isArray(data.diff)) throw new Error('invalid plan');
        batches.push({kind: k, etag: section.etag, sectionJSON: data.section_json, diff: data.diff, warnings: Array.isArray(data.warnings) ? data.warnings : [], changes});
      }
      let total = 0;
      batches.forEach(b => {
        previewResult.appendChild(element('h3', 'Section ' + SECTION_PATHS[b.kind]));
        const list = element('ul', undefined, 'list');
        b.diff.forEach(d => { total++; list.appendChild(element('li', d.path + ' · ' + fieldLabel(d.field) + ': ' + showField(d.field, d.old) + ' → ' + (d.new === null ? 'removed' : showField(d.field, d.new)))); });
        if (!b.diff.length) list.appendChild(element('li', 'No effective change (values are already set).'));
        previewResult.appendChild(list);
        b.warnings.forEach(w => previewResult.appendChild(element('p', 'Note: ' + w, 'hint')));
      });
      previewed = batches.filter(b => b.diff.length);
      applyButton.disabled = !previewed.length;
      applyStatus.textContent = previewed.length ? total + ' field change(s) previewed. Nothing has been written yet.' : 'Nothing to write.';
    } catch (err) {
      invalidatePreview();
      applyStatus.textContent = err && err.status === 409 ? 'A configured value changed since it was queued. Revert the change and edit the model again.' : err && err.status === 422 ? 'A change cannot be applied: ' + err.message : 'Preview failed. Check authentication and try again.';
    }
  });
  applyButton.addEventListener('click', async () => {
    if (!previewed) return;
    const batches = previewed; previewed = null; applyButton.disabled = true;
    let written = 0, allVerified = true;
    // The ETag covers the whole file. All sections were previewed against the
    // same revision; each successful If-Match write yields exactly that
    // revision plus our change, so its new ETag guards the next section.
    if (batches.some(b => b.etag !== batches[0].etag)) {
      applyStatus.textContent = 'The config changed while the preview was being prepared. Nothing was written; preview again.';
      clear(previewResult);
      return;
    }
    let ifMatch = batches[0].etag;
    applyStatus.textContent = 'Writing…';
    try {
      for (const b of batches) {
        const response = await managementFetch('/v8/management/config/' + SECTION_PATHS[b.kind], {method: 'PUT', headers: {'Content-Type': 'application/json', 'If-Match': ifMatch}, body: b.sectionJSON});
        if (response.status === 412 || response.status === 409) {
          applyStatus.textContent = 'The config changed after the preview, so ' + SECTION_PATHS[b.kind] + ' was not written. Preview again.' + (written ? ' Earlier sections were written; see the history.' : '');
          break;
        }
        if (!response.ok) {
          applyStatus.textContent = 'The core rejected the write for ' + SECTION_PATHS[b.kind] + ' (HTTP ' + response.status + '); it was not written.' + (written ? ' Earlier sections were written; see the history.' : '');
          break;
        }
        written++;
        const etagAfter = header(response, 'ETag') || '';
        const etagBefore = ifMatch;
        ifMatch = etagAfter;
        // Read back; re-applying the same values must be a no-op.
        let verified = false;
        try {
          const readback = await readSection(b.kind);
          // Field changes: re-applying the same values must be a no-op. A pinned
          // list cannot be pinned again, so it is checked by its inverse instead:
          // the exact undo (or, after an unpin, the exact pin) must be applicable.
          const fields = b.changes.filter(c => c.field !== 'models');
          const lists = b.changes.filter(c => c.field === 'models');
          verified = true;
          if (fields.length) {
            const check = await plan(b.kind, readback.text, 'apply', fields.map(c => c.delete ? {target: c.target, field: c.field, delete: true} : {target: c.target, field: c.field, value: c.value}));
            verified = !!check && Array.isArray(check.diff) && check.diff.length === 0;
          }
          for (const c of lists) {
            const inverse = c.delete ? {target: c.target, field: 'models', group: c.group, value: c.expect, expect_absent: true} : {target: c.target, field: 'models', group: c.group, delete: true, expect: c.value};
            const check = await plan(b.kind, readback.text, 'apply', [inverse]);
            verified = verified && !!check && Array.isArray(check.diff) && check.diff.length === 1;
          }
        } catch (_) { verified = false; }
        allVerified = allVerified && verified;
        b.diff.forEach(d => history.push(Object.assign({time: new Date().toISOString(), kind: b.kind, target: d.target, path: d.path, field: d.field, old: d.old, new: d.new, etag_before: etagBefore, etag_after: etagAfter, verified}, d.field === 'models' ? pinOf(b, d) : {})));
        b.changes.forEach(c => pending.delete(changeKey(b.kind, c.target, c.field, c.group)));
        if (!etagAfter && written < batches.length) {
          applyStatus.textContent = 'The core returned no ETag after writing ' + SECTION_PATHS[b.kind] + ', so the remaining sections were not written. Preview again.';
          break;
        }
      }
      if (written === batches.length) applyStatus.textContent = (allVerified ? 'Saved and read back.' : 'Saved, but the read-back could not confirm every value; check the history.') + ' CLIProxyAPI reloads within about a second; the runtime effect is not checked here. Clients with their own model settings (for example zcode, configured through EasyCLIProxyAPI) pick up changes only after you save their model dialog in EasyCLIProxyAPI again.';
    } catch (_) {
      applyStatus.textContent = 'The write result is unknown after an error. Reload the page and review the values before retrying.';
    }
    clear(previewResult); renderPending(); renderHistory();
    if (written) { showModel(); screenDiffs(); }
  });
  // A pinned model list is recorded with its group and ids; the history shows only the count.
  function pinOf(b, d) {
    const c = b.changes.find(x => x.field === 'models' && d.target && x.target.provider === d.target.provider && x.target.model_id === d.target.model_id && (typeof d.group !== 'number' || x.group === d.group));
    return c && Array.isArray(c.value) ? {group: c.group, pinned: c.value} : {};
  }
  function renderHistory() {
    clear(historyList);
    history.forEach(h => {
      const li = element('li', h.time + ' · ' + h.path + ' · ' + fieldLabel(h.field) + ': ' + showField(h.field, h.old) + ' → ' + (h.new === null ? 'removed' : showField(h.field, h.new)) + (h.verified ? ' · read back' : ' · read-back mismatch') + ' ');
      li.appendChild(button('Queue undo', 'btn small ghost', () => {
        const change = {target: h.target, field: h.field};
        if (Array.isArray(h.pinned)) { change.group = h.group; change.delete = true; change.expect = h.pinned; }
        else {
          if (h.new === null) change.expect_absent = true; else change.expect = h.new;
          if (h.old === null) change.delete = true; else change.value = h.old;
        }
        queue(h.kind, change, 'Undo: ' + changeLabel(h.target, h.field, change));
        applyStatus.textContent = 'Undo queued. Review and apply it like any other change.';
      }));
      historyList.appendChild(li);
    });
  }
  function download(name, type, text) {
    try {
      const url = URL.createObjectURL(new Blob([text], {type}));
      const link = document.createElement('a'); link.href = url; link.download = name;
      document.body.appendChild(link); link.click(); document.body.removeChild(link);
      setTimeout(() => URL.revokeObjectURL(url), 1000);
      return true;
    } catch (_) { return false; }
  }
  // Uses the browser's save dialog when it exists; otherwise a download.
  async function saveFile(name, type, text) {
    const picker = globalThis.showSaveFilePicker;
    if (typeof picker === 'function') {
      try {
        const handle = await picker({suggestedName: name, types: [{description: type === 'application/json' ? 'JSON file' : 'YAML file', accept: {[type]: ['.' + name.split('.').pop()]}}]});
        const writable = await handle.createWritable();
        await writable.write(text);
        await writable.close();
        return {ok: true, picked: true, name: handle.name};
      } catch (err) {
        if (err && err.name === 'AbortError') return {ok: false, cancelled: true};
      }
    }
    return {ok: download(name, type, text), picked: false};
  }
  function saveNote(saved, name, note) {
    if (saved.cancelled) return 'Export cancelled.';
    if (!saved.ok) return 'Downloads are not available in this view.';
    const where = saved.picked ? 'Saved as ' + saved.name + ' in the folder you chose.' : "Downloaded " + name + " to your browser's download folder (the browser decides the location).";
    return where + ' ' + note;
  }
  function stamp() { return new Date().toISOString().replace(/[:.]/g, '-'); }
  $('backup').addEventListener('click', async () => {
    try {
      const response = await managementFetch('/v8/management/config.yaml', {method: 'GET'});
      if (!response.ok) throw new Error('backup unavailable');
      const name = 'cliproxyapi-config-' + stamp() + '.yaml';
      const saved = await saveFile(name, 'application/yaml', await response.text());
      applyStatus.textContent = saveNote(saved, name, 'It contains upstream API keys; store it privately.');
    } catch (_) { applyStatus.textContent = 'The config could not be exported.'; }
  });
  $('export-history').addEventListener('click', async () => {
    const name = 'model-inspector-history.json';
    const saved = await saveFile(name, 'application/json', JSON.stringify(history, null, 2));
    applyStatus.textContent = saveNote(saved, name, 'It contains no secrets.');
  });

  // ---- Config import: whole-file replace via PUT config.yaml with If-Match ----
  const importFile = $('import-file'), importPanel = $('import-panel'), importSummary = $('import-summary');
  const importConfirm = $('import-confirm'), importBackup = $('import-backup');
  const MAX_IMPORT_BYTES = 8 << 20;
  let importState = null;
  // Top-level keys only: enough to spot a wrong or truncated file without
  // parsing YAML; the core validates the file itself.
  function topKeys(text) {
    const keys = new Set();
    text.split(/\r?\n/).forEach(line => { const m = /^([A-Za-z0-9_.-]+)\s*:/.exec(line); if (m) keys.add(m[1]); });
    return keys;
  }
  function cancelImport(message) {
    importState = null; importConfirm.disabled = true; importPanel.hidden = true; clear(importSummary);
    if (message !== undefined) applyStatus.textContent = message;
  }
  importFile.addEventListener('change', async () => {
    const file = importFile.files && importFile.files[0];
    importFile.value = '';
    cancelImport();
    if (!file) return;
    importPanel.hidden = false;
    if (!(file.size > 0 && file.size <= MAX_IMPORT_BYTES)) { importSummary.appendChild(element('p', 'The file must be between 1 byte and 8 MB.')); return; }
    try {
      const text = await file.text();
      const response = await managementFetch('/v8/management/config.yaml', {method: 'GET'});
      if (!response.ok || !header(response, 'ETag')) throw new Error('config unavailable');
      const current = await response.text(), etag = header(response, 'ETag');
      const now = topKeys(current), next = topKeys(text);
      const list = element('ul', undefined, 'list');
      list.appendChild(element('li', 'File: ' + file.name + ' · ' + text.length + ' characters · ' + text.split(/\r?\n/).length + ' lines'));
      list.appendChild(element('li', 'Current config: ' + current.length + ' characters · ' + current.split(/\r?\n/).length + ' lines'));
      if (!next.size) { list.appendChild(element('li', 'The file has no top-level YAML keys; it does not look like a config. Import is not offered.')); importSummary.appendChild(list); return; }
      const added = [...next].filter(k => !now.has(k)), removed = [...now].filter(k => !next.has(k));
      list.appendChild(element('li', 'Top-level sections only in the file: ' + (added.join(', ') || 'none')));
      list.appendChild(element('li', 'Top-level sections that would be removed: ' + (removed.join(', ') || 'none')));
      if (text === current) list.appendChild(element('li', 'The file is identical to the current config.'));
      importSummary.appendChild(list);
      importSummary.appendChild(element('p', 'The whole config file is replaced. The core validates it and reloads asynchronously; it re-encodes the YAML, so comments may be lost.', 'hint'));
      importState = {text, current, etag};
      importConfirm.disabled = false;
    } catch (_) { importSummary.appendChild(element('p', 'The file or the current config could not be read. Check authentication and try again.')); }
  });
  $('import-cancel').addEventListener('click', () => cancelImport('Import cancelled.'));
  importConfirm.addEventListener('click', async () => {
    const s = importState;
    if (!s) return;
    importConfirm.disabled = true;
    if (importBackup.checked) {
      const saved = await saveFile('cliproxyapi-config-before-import-' + stamp() + '.yaml', 'application/yaml', s.current);
      if (!saved.ok) {
        applyStatus.textContent = saved.cancelled ? 'Import stopped: the backup save was cancelled, so nothing was imported. Confirm again to choose a location.' : 'The backup download is not available in this view, so nothing was imported. Untick the backup option to import without it.';
        importConfirm.disabled = false;
        return;
      }
    }
    try {
      const response = await managementFetch('/v8/management/config.yaml', {method: 'PUT', headers: {'Content-Type': 'application/yaml', 'If-Match': s.etag}, body: s.text});
      if (response.status === 412 || response.status === 409) return cancelImport('The config changed after the file was checked, so nothing was imported. Choose the file again.');
      if (!response.ok) {
        let detail = '';
        try { const data = await response.json(); detail = String((data && (data.message || data.error)) || '').slice(0, 300); } catch (_) { detail = ''; }
        importConfirm.disabled = false;
        applyStatus.textContent = 'The core rejected the file (HTTP ' + response.status + ')' + (detail ? ': ' + detail : '') + '. Nothing was imported.';
        return;
      }
      pending.clear(); invalidatePreview(); renderPending();
      cancelImport('Config replaced. The core reloads asynchronously; the page reloads its data now.');
      load();
    } catch (_) {
      cancelImport('The import result is unknown after an error. Reload the page and check the config before retrying.');
    }
  });

  // ---- Manual models.dev lookup ----
  const referenceStart = $('reference-start'), referenceCheck = $('reference-check'), referenceCancel = $('reference-cancel');
  const referenceStatus = $('reference-status'), referenceResult = $('reference-result');
  let referenceToken = '', referenceGeneration = 0;
  function optionalValue(value) {
    return value && value.Present === true ? JSON.stringify(value.Value) : 'unknown (not present in reference)';
  }
  function referenceFields(result) {
    const list = element('ul', undefined, 'list');
    [['Context limit', 'context_limit'], ['Input limit', 'input_limit'], ['Output limit', 'output_limit'],
      ['Attachment', 'attachment'], ['Reasoning', 'reasoning'], ['Tool calls', 'tool_call'],
      ['Structured output', 'structured_output'], ['Temperature', 'temperature'],
      ['Input modalities', 'input_modalities'], ['Output modalities', 'output_modalities'],
      ['Reasoning options', 'reasoning_options']].forEach(([label, field]) => {
      const value = result[field];
      let display = optionalValue(value);
      if (field === 'reasoning_options' && value && value.Present === true && Array.isArray(value.Value)) {
        display = value.Value.map(option => 'type ' + JSON.stringify(option.Kind) + ', values ' + optionalValue(option.Values) + ', min ' + optionalValue(option.Min) + ', max ' + optionalValue(option.Max)).join(' | ') || '[]';
      }
      list.appendChild(element('li', label + ' — models.dev reference: ' + display));
    });
    return list;
  }
  async function referenceCommand(body) {
    const response = await managementFetch('/v0/management/model-inspector/reference', {method: 'POST', headers: {'Content-Type': 'application/json'}, body: JSON.stringify(body)});
    if (!response.ok) throw new Error('reference unavailable');
    return response.json();
  }
  function renderReference(result) {
    if (!result || !result.source) throw new Error('invalid reference');
    clear(referenceResult);
    referenceResult.appendChild(element('p', 'models.dev reference only — not manufacturer or account evidence and not a change recommendation.', 'hint'));
    referenceResult.appendChild(element('p', 'Exact pair: ' + result.provider_id + ' / ' + result.model_id));
    referenceResult.appendChild(element('p', 'Source: ' + result.source.Origin + ' · retrieved: ' + result.source.RetrievedAt + ' · SHA-256: ' + result.source.SHA256, 'hint'));
    referenceResult.appendChild(referenceFields(result));
  }
  async function pollReference(generation) {
    try {
      const data = await referenceCommand({action: 'status', token: referenceToken});
      if (generation !== referenceGeneration) return;
      if (data.state === 'running') {
        referenceCheck.disabled = false;
        referenceStatus.textContent = 'Reference fetch is still running. Check status again or cancel.';
        return;
      }
      referenceToken = ''; referenceStart.disabled = false; referenceCheck.disabled = true; referenceCancel.disabled = true;
      if (data.state === 'complete') { renderReference(data.result); referenceStatus.textContent = 'Reference retrieved.'; }
      else if (data.state === 'not_found') referenceStatus.textContent = 'No exact provider/model pair was found in the reference.';
      else if (data.state === 'cancelled') referenceStatus.textContent = 'Reference request cancelled or timed out.';
      else referenceStatus.textContent = 'Reference could not be retrieved or parsed.';
    } catch (_) {
      if (generation === referenceGeneration) {
        referenceCheck.disabled = !referenceToken;
        referenceCancel.disabled = !referenceToken;
        referenceStatus.textContent = referenceToken ? 'Reference status unavailable. Check again or cancel the request.' : 'Reference result could not be displayed.';
      }
    }
  }
  referenceStart.addEventListener('click', async () => {
    const providerID = $('reference-provider').value, modelID = $('reference-model').value;
    if (!providerID || !modelID) { referenceStatus.textContent = 'Enter both exact IDs.'; return; }
    const generation = ++referenceGeneration;
    referenceStart.disabled = true; referenceCheck.disabled = true; referenceCancel.disabled = true; clear(referenceResult);
    referenceStatus.textContent = 'Starting reference fetch…';
    try {
      const data = await referenceCommand({action: 'start', provider_id: providerID, model_id: modelID});
      if (generation !== referenceGeneration) return;
      if (!data || typeof data.token !== 'string' || !data.token) throw new Error('invalid job');
      referenceToken = data.token; referenceCancel.disabled = false;
      referenceStatus.textContent = 'Fetching reference…';
      pollReference(generation);
    } catch (_) {
      if (generation === referenceGeneration) { referenceStart.disabled = false; referenceStatus.textContent = 'Reference request could not be started. Check authentication or try again later.'; }
    }
  });
  referenceCheck.addEventListener('click', () => {
    if (!referenceToken) return;
    referenceCheck.disabled = true;
    pollReference(referenceGeneration);
  });
  referenceCancel.addEventListener('click', async () => {
    if (!referenceToken) return;
    const generation = ++referenceGeneration;
    referenceCheck.disabled = true; referenceCancel.disabled = true; referenceStatus.textContent = 'Cancelling reference request…';
    try {
      await referenceCommand({action: 'cancel', token: referenceToken});
      if (generation === referenceGeneration) pollReference(generation);
    } catch (_) {
      if (generation === referenceGeneration) { referenceCheck.disabled = false; referenceCancel.disabled = false; referenceStatus.textContent = 'Cancel request failed; try again.'; }
    }
  });

  [search, kind, state, match].forEach(control => control.addEventListener(control === search ? 'input' : 'change', () => { limit = 100; render(false); }));
  modelSelect.addEventListener('change', () => { selected = modelSelect.value; renderPicker(true); });
  function step(delta) {
    const index = pairs.findIndex(p => p.key === selected) + delta;
    if (index < 0 || index >= pairs.length) return;
    selected = pairs[index].key; renderPicker(true);
  }
  prevButton.addEventListener('click', () => step(-1));
  nextButton.addEventListener('click', () => step(1));
  more.addEventListener('click', () => { limit += 100; renderCredentials(); });
  refresh.addEventListener('click', load);
  const keyBox = $('key-box'), keyInput = $('key-input');
  function useKey() {
    enteredKey = keyInput.value.trim();
    keyInput.value = '';
    if (enteredKey) load();
  }
  $('key-submit').addEventListener('click', useKey);
  keyInput.addEventListener('keydown', event => { if (event.key === 'Enter') useKey(); });
  catalogRefresh.addEventListener('click', () => syncCatalog(true));
  // ---- View: text size and theme, remembered in this browser only ----
  const zoomOut = $('zoom-out'), zoomIn = $('zoom-in'), themeToggle = $('theme-toggle');
  const THEMES = ['system', 'light', 'dark'], THEME_LABELS = {system: 'Theme: System', light: 'Theme: Light', dark: 'Theme: Dark'};
  let prefs = {scale: 1, theme: 'system'};
  try {
    const saved = JSON.parse(localStorage.getItem('model-inspector.view') || 'null');
    if (saved && typeof saved.scale === 'number' && saved.scale >= 0.7 && saved.scale <= 1.3) prefs.scale = Math.round(saved.scale * 10) / 10;
    if (saved && THEMES.includes(saved.theme)) prefs.theme = saved.theme;
  } catch (_) { /* Storage may be unavailable or malformed; defaults apply. */ }
  function savePrefs() {
    try { localStorage.setItem('model-inspector.view', JSON.stringify(prefs)); } catch (_) { /* The choice lasts for this page only. */ }
  }
  function applyView() {
    const root = document.documentElement;
    root.style.setProperty('--scale', String(prefs.scale));
    if (prefs.theme === 'system') root.removeAttribute('data-theme'); else root.setAttribute('data-theme', prefs.theme);
    themeToggle.textContent = THEME_LABELS[prefs.theme];
    zoomOut.disabled = prefs.scale <= 0.7; zoomIn.disabled = prefs.scale >= 1.3;
  }
  function stepScale(delta) {
    const next = Math.round((prefs.scale + delta) * 10) / 10;
    if (next < 0.7 || next > 1.3) return;
    prefs.scale = next; applyView(); savePrefs();
  }
  zoomOut.addEventListener('click', () => stepScale(-0.1));
  zoomIn.addEventListener('click', () => stepScale(0.1));
  themeToggle.addEventListener('click', () => { prefs.theme = THEMES[(THEMES.indexOf(prefs.theme) + 1) % THEMES.length]; applyView(); savePrefs(); });
  applyView();
  // A window opened by "Open in new window" shows only the passed values.
  const fragment = typeof location !== 'undefined' ? parseEcpaFragment(location.hash) : null;
  if (fragment) { document.body.classList.add('ecpa-only'); renderEcpaView(fragment.model, fragment.provider, fragment.lines); } else load();
})();
