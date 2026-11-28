(() => {
  'use strict';
  const $ = id => document.getElementById(id);
  const status = $('status'), results = $('results'), summary = $('summary');
  const search = $('search'), provider = $('provider'), kind = $('kind'), state = $('state'), match = $('match');
  const refresh = $('refresh'), more = $('more');
  const catalogStatus = $('catalog-status'), catalogRefresh = $('catalog-refresh');
  const modelSelect = $('model-select'), prevButton = $('prev'), nextButton = $('next');
  const resultCount = $('result-count'), modelInfo = $('model-info'), strip = $('strip');
  let credentials = [], limit = 100, loaded = false;
  // Match results keyed by provider + NUL + model ID; null until /matches loaded.
  let matches = null, catalog = null;
  // Filtered provider-model pairs shown in the picker, and the selected key.
  let pairs = [], selected = '';
  const MATCH_LABELS = {exact: 'models.dev match', ambiguous: 'ambiguous', candidate: 'suggestion only', not_found: 'no models.dev entry', pending: 'not yet matched'};
  const RULE_LABELS = {exact_first_party: 'exact ID at the only first-party provider listing it', provider_hint: 'exact ID; first-party provider chosen by the CPA provider', exact_case_insensitive: 'same ID up to letter case at the only first-party provider listing it', strip_prefix: 'ID after removing the prefix', strip_suffix: 'ID after removing a suffix', non_first_party: 'exact ID at a third-party host only'};

  function element(tag, text, className) {
    const node = document.createElement(tag);
    if (text !== undefined) node.textContent = text;
    if (className) node.className = className;
    return node;
  }
  function clear(node) { while (node.firstChild) node.removeChild(node.firstChild); }
  function labelKind(value) { return value === 'oauth' ? 'OAuth' : value === 'api_key' ? 'API key' : 'Unknown'; }
  function labelState(value) {
    return value === 'known' ? 'Known model list' : value === 'partial' ? 'Partial model list (some identifiers omitted)' : 'Unknown model list';
  }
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
  function populateProviders() {
    const previous = provider.value;
    clear(provider);
    const all = element('option', 'All providers'); all.value = ''; provider.appendChild(all);
    [...new Set(credentials.map(c => c.provider))].sort().forEach(p => {
      const option = element('option', p); option.value = p; provider.appendChild(option);
    });
    provider.value = [...provider.options].some(o => o.value === previous) ? previous : '';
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
    const rows = credentials.filter(c => (!provider.value || c.provider === provider.value) && (!kind.value || c.kind === kind.value) && (!state.value || c.state === state.value))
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
  // match all depend on the provider.
  function buildPairs() {
    const query = search.value.trim().toLocaleLowerCase();
    const map = new Map();
    credentials.forEach(c => {
      if ((provider.value && c.provider !== provider.value) || (state.value && c.state !== state.value)) return;
      c.models.forEach(m => {
        const key = matchKey(c.provider, m);
        if (!map.has(key)) map.set(key, {key, provider: c.provider, model: m, creds: []});
        map.get(key).creds.push(c);
      });
    });
    return [...map.values()]
      .filter(p => !kind.value || p.creds.some(c => c.kind === kind.value))
      .filter(p => !query || contains(p.model, query) || contains(p.provider, query))
      .filter(p => !match.value || matchStatus(p.provider, p.model) === match.value)
      .sort((a, b) => a.model.localeCompare(b.model) || a.provider.localeCompare(b.provider));
  }
  function renderPicker(force) {
    pairs = loaded ? buildPairs() : [];
    clear(modelSelect);
    pairs.forEach(p => {
      const option = element('option', p.model + ' · ' + p.provider + ' · ' + MATCH_LABELS[matchStatus(p.provider, p.model)]);
      option.value = p.key; modelSelect.appendChild(option);
    });
    const previous = selected;
    selected = pairs.some(p => p.key === previous) ? previous : pairs.length ? pairs[0].key : '';
    modelSelect.value = selected;
    const index = pairs.findIndex(p => p.key === selected);
    resultCount.textContent = !loaded ? '' : pairs.length ? 'Model ' + (index + 1) + ' of ' + pairs.length + '.' : 'No model matches the filters.';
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
    credentials = []; loaded = false; matches = null; aliasCache = null; coreCache.clear(); selected = '';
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
      populateProviders(); renderSummary(); render(true);
      status.textContent = 'Inventory refreshed at ' + new Date().toLocaleTimeString() + '. Completeness and access capabilities are unknown.';
    } catch (_) {
      status.textContent = 'Inventory could not be loaded. Check the host connection and try again.';
    } finally {
      if (!loaded) populateProviders();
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
  const SECTION_PATHS = {'openai-compatibility': 'api-keys/openai-compatibility', 'oauth-settings': 'oauth/settings'};
  const FIELD_LABELS = {'max-context-length': 'Context length', 'display-name': 'Display name', 'input-modalities': 'Input modalities', 'output-modalities': 'Output modalities', 'thinking.levels': 'Thinking levels'};
  // Same allowlists as internal/configpatch: only values with a core meaning.
  const MODALITIES = ['text', 'image', 'audio', 'video', 'pdf'];
  const LEVELS = ['none', 'auto', 'minimal', 'low', 'medium', 'high', 'xhigh', 'max'];
  const pendingList = $('pending'), pendingStatus = $('pending-status'), previewResult = $('preview-result');
  const applyButton = $('apply'), applyStatus = $('apply-status'), historyList = $('history');
  const pending = new Map(), history = [];
  let previewed = null;
  function kindFor(pair) {
    if (pair.provider.indexOf('openai-compatible-') === 0) return 'openai-compatibility';
    return pair.creds.some(c => c.kind === 'oauth') ? 'oauth-settings' : '';
  }
  function show(value) { return value === null || value === undefined ? 'not set' : Array.isArray(value) ? value.join(', ') || '[]' : String(value); }
  function fieldLabel(field) { return FIELD_LABELS[field] || field; }
  function changeKey(kind, target, field) { return [kind, target.provider, target.model_id, field].join('\u0000'); }
  // Sections are kept as raw text: parsing them could round large integers
  // in unrelated fields, which would then be written back.
  async function readSection(kind) {
    const response = await managementFetch('/v8/management/config/' + SECTION_PATHS[kind], {method: 'GET'});
    if (kind === 'oauth-settings' && response.status === 404) {
      const probe = await managementFetch('/v8/management/config/config-version', {method: 'GET'});
      if (!probe.ok || !header(probe, 'ETag')) throw new Error('config unavailable');
      return {text: '{}', etag: header(probe, 'ETag')};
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
  function renderPending() {
    clear(pendingList);
    pending.forEach((item, key) => {
      const li = element('li', item.label + ' ');
      const remove = element('button', 'Remove'); remove.type = 'button';
      remove.addEventListener('click', () => { pending.delete(key); invalidatePreview(); renderPending(); renderStrip(); });
      li.appendChild(remove); pendingList.appendChild(li);
    });
    pendingStatus.textContent = pending.size ? pending.size + ' pending change(s). Review them before applying.' : 'No pending changes.';
  }
  function queue(kind, change, label) {
    pending.set(changeKey(kind, change.target, change.field), {kind, change, label});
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
    if (field === 'max-context-length') return Number(a) === Number(b);
    return a === b;
  }

  // ---- Selected model: aliases, core catalog, proposals ----
  let aliasCache = null; // Promise of the oauth.model-alias map
  const coreCache = new Map(); // channel -> Promise of model list or null
  const CORE_CHANNELS = {'gemini-cli': 'gemini'};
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
  let view = null, modelGeneration = 0;
  async function showModel() {
    const generation = ++modelGeneration;
    view = null; clear(modelInfo); clear(strip);
    const pair = pairs.find(p => p.key === selected);
    if (!pair) return;
    const sectionKind = kindFor(pair);
    const target = {provider: pair.provider, model_id: pair.model};
    const entry = matches ? matches.get(pair.key) : null;
    const v = {pair, kind: sectionKind, target, entry, alias: null, aliasError: false, core: undefined, coreChannel: '', planned: null, planError: '', loading: true};
    view = v; renderStrip();
    try {
      if (pair.creds.some(c => c.kind === 'oauth') && !sectionKind.startsWith('openai')) {
        const aliases = await loadAliases();
        if (aliases === null) v.aliasError = true;
        v.alias = globalAlias(aliases, pair.provider.toLowerCase(), pair.model);
      }
      const upstream = v.alias && v.alias.names.length === 1 ? v.alias.names[0] : '';
      if (sectionKind) {
        try {
          const section = await readSection(sectionKind);
          const t = upstream ? Object.assign({}, target, {match_id: upstream}) : target;
          const data = await plan(sectionKind, section.text, 'propose', [t]);
          v.planned = data && Array.isArray(data.targets) ? data.targets[0] : null;
          if (!v.planned || !Array.isArray(v.planned.proposals)) throw new Error('invalid proposals');
        } catch (_) { v.planned = null; v.planError = 'The config values could not be read. Check authentication and try again.'; }
      }
      const coreID = upstream || (v.planned && v.planned.alias && v.planned.upstream) || pair.model;
      if (!sectionKind.startsWith('openai')) {
        v.coreChannel = CORE_CHANNELS[pair.provider.toLowerCase()] || pair.provider.toLowerCase();
        const list = await coreModels(v.coreChannel);
        v.core = list ? list.find(m => m && m.id === coreID) || null : undefined;
      }
    } finally {
      v.loading = false;
      if (generation === modelGeneration) renderStrip();
    }
  }
  function optional(o) { return o && o.Present === true ? o.Value : undefined; }
  function vendorValues(v) {
    if (v.planned && v.planned.reference_values) return v.planned.reference_values;
    return v.entry && v.entry.match && v.entry.match.status === 'exact' && v.entry.reference ? v.entry.reference : null;
  }
  function effortLevels(ref) {
    const options = optional(ref.reasoning_options);
    if (Array.isArray(options) && options.length === 1 && options[0].Kind === 'effort') return optional(options[0].Values);
    return undefined;
  }
  const ROWS = [
    {field: 'max-context-length', vendor: r => optional(r.context_limit), core: m => m.context_length || m.inputTokenLimit},
    {field: 'output-limit', label: 'Output limit', readOnly: 'The core config has no output-limit field.', vendor: r => optional(r.output_limit), core: m => m.max_completion_tokens || m.outputTokenLimit},
    {field: 'display-name', vendor: r => optional(r.name), core: m => m.display_name},
    {field: 'input-modalities', vendor: r => optional(r.input_modalities), core: m => m.supportedInputModalities},
    {field: 'output-modalities', vendor: r => optional(r.output_modalities), core: m => m.supportedOutputModalities},
    {field: 'thinking.levels', vendor: r => effortLevels(r), core: m => m.thinking && m.thinking.levels},
    {field: 'reasoning', label: 'Reasoning', readOnly: 'Information only.', vendor: r => optional(r.reasoning), core: m => m.thinking ? true : undefined},
    {field: 'tool-call', label: 'Tool calls', readOnly: 'Information only.', vendor: r => optional(r.tool_call), core: () => undefined}
  ];
  function cell(value) { return value === undefined || value === null || value === '' ? '—' : show(value); }
  function card(title, subtitle) {
    const box = element('div', undefined, 'card');
    box.appendChild(element('h3', title));
    box.appendChild(element('p', subtitle, 'hint'));
    return box;
  }
  function row(box, label) {
    const r = element('div', undefined, 'row');
    r.appendChild(element('span', label, 'label'));
    box.appendChild(r);
    return r;
  }
  function renderInfo(v) {
    clear(modelInfo);
    const p = v.pair;
    const head = element('p', p.model + ' · ' + p.provider + ' · ' + p.creds.length + ' credential(s)', 'title');
    const status = matchStatus(p.provider, p.model);
    head.appendChild(element('span', MATCH_LABELS[status] || status, 'badge ' + status));
    modelInfo.appendChild(head);
    let aliasText = 'native model ID';
    if (v.alias) aliasText = 'global alias oauth.model-alias/' + v.alias.channel + ': ' + v.alias.names.join(' | ') + ' → ' + p.model + (v.alias.fork ? ' (fork: original also listed)' : '') + (v.alias.names.length > 1 ? ' (round-robin pool; vendor values not matched)' : '');
    else if (v.planned && v.planned.alias) aliasText = 'provider alias: ' + v.planned.upstream + ' → ' + v.planned.alias;
    else if (v.aliasError) aliasText = 'alias status unknown (oauth.model-alias could not be read)';
    modelInfo.appendChild(element('span', aliasText, 'badge alias'));
    const m = v.planned ? null : v.entry && v.entry.match;
    const ref = v.planned && v.planned.reference ? v.planned.reference : m && m.match;
    if (ref) modelInfo.appendChild(element('p', 'models.dev: ' + ref.provider_id + ' / ' + ref.model_id + ' (' + (RULE_LABELS[ref.rule] || ref.rule) + ').', 'hint'));
    const candidates = (v.entry && v.entry.match && Array.isArray(v.entry.match.candidates)) ? v.entry.match.candidates : [];
    if (!ref && candidates.length) modelInfo.appendChild(element('p', 'Suggestions only, not used: ' + candidates.map(r => r.provider_id + ' / ' + r.model_id + ' (' + (RULE_LABELS[r.rule] || r.rule) + ')').join('; '), 'hint'));
    if (v.planned && v.planned.path) modelInfo.appendChild(element('p', 'Config entry: ' + v.planned.path, 'hint'));
  }
  function renderStrip() {
    const v = view;
    if (!v) return;
    renderInfo(v);
    clear(strip);
    const proposals = {};
    if (v.planned && !v.planned.error) v.planned.proposals.forEach(p => { proposals[p.field] = p; });
    const ref = vendorValues(v);
    let note = '';
    if (v.loading) note = 'Loading config…';
    else if (!v.kind) note = 'Not editable: config values are supported for OpenAI-compatible providers and OAuth channels.';
    else if (v.planError) note = v.planError;
    else if (v.planned && v.planned.error) note = 'Not editable: ' + v.planned.error;
    const current = card('Current', note || 'Config value; edits are queued automatically.');
    const vendor = card('Vendor', ref && ref.source ? 'models.dev ' + ref.provider_id + ' / ' + ref.model_id + ' · retrieved ' + ref.source.RetrievedAt : 'No exact models.dev match.');
    const coreTitle = v.kind.startsWith('openai') ? 'OpenAI-compatible providers have no core catalog entry.' : v.loading ? 'Loading…' : v.core ? 'Core model definition for channel ' + v.coreChannel + '.' : v.core === null ? 'Not in the core catalog for channel ' + v.coreChannel + '.' : 'Core catalog unavailable.';
    const core = card('Core catalog', coreTitle);
    ROWS.forEach(spec => {
      const label = spec.label || fieldLabel(spec.field);
      const coreValue = v.core ? spec.core(v.core) : undefined;
      row(vendor, label).appendChild(element('span', ref ? cell(spec.vendor(ref)) : '—', 'value'));
      row(core, label).appendChild(element('span', cell(coreValue), 'value'));
      currentRow(row(current, label), spec, proposals[spec.field], coreValue, v);
    });
    [current, vendor, core].forEach(c => strip.appendChild(c));
  }
  function currentRow(r, spec, p, coreValue, v) {
    if (!p) {
      r.appendChild(element('span', spec.readOnly && spec.field !== 'output-limit' ? '' : '—', 'value'));
      if (spec.readOnly) r.appendChild(element('span', spec.readOnly, 'hint'));
      return;
    }
    const item = pending.get(changeKey(v.kind, v.target, p.field));
    const shown = element('span', undefined, 'value');
    if (item) {
      shown.appendChild(element('del', p.current_present ? show(p.current) : 'not set', 'old'));
      shown.appendChild(element('span', ' → ' + (item.change.delete ? 'remove' : show(item.change.value)), 'new'));
    } else {
      shown.textContent = p.current_present ? show(p.current) : 'not set' + (coreValue !== undefined && coreValue !== null ? ' (core default: ' + show(coreValue) + ')' : '');
    }
    r.appendChild(shown);
    r.appendChild(editor(p, item, v));
    const actions = element('span', undefined, 'actions');
    if (item) {
      const revert = element('button', '↺ Revert'); revert.type = 'button';
      revert.addEventListener('click', () => { unqueue(v.kind, v.target, p.field); renderStrip(); });
      actions.appendChild(revert);
    }
    if (p.proposed !== undefined && p.proposed !== null && p.status !== 'equal') {
      const take = element('button', 'Use vendor value'); take.type = 'button';
      take.addEventListener('click', () => { edit(v, p, p.proposed); });
      actions.appendChild(take);
    }
    if (actions.firstChild) r.appendChild(actions);
  }
  function editor(p, item, v) {
    const value = item ? (item.change.delete ? null : item.change.value) : p.current_present ? p.current : null;
    const label = fieldLabel(p.field);
    if (p.field === 'max-context-length' || p.field === 'display-name') {
      const input = element('input');
      input.type = p.field === 'max-context-length' ? 'number' : 'text';
      if (p.field === 'max-context-length') { input.min = '1'; input.step = '1'; }
      input.value = value === null || value === undefined ? '' : String(value);
      input.setAttribute('aria-label', 'New ' + label);
      input.addEventListener('change', () => {
        const raw = input.value.trim();
        if (p.field === 'display-name') return edit(v, p, raw || null);
        if (!raw) return edit(v, p, null);
        const n = Number(raw);
        if (!Number.isInteger(n) || n <= 0 || n > 100000000) { applyStatus.textContent = label + ' must be a whole number between 1 and 100000000.'; return; }
        edit(v, p, n);
      });
      return input;
    }
    const allowed = p.field === 'thinking.levels' ? LEVELS : MODALITIES;
    const chosen = new Set((Array.isArray(value) ? value : []).map(x => String(x).toLowerCase()));
    const group = element('span', undefined, 'choices');
    const boxes = [];
    allowed.forEach(name => {
      const l = element('label', undefined, 'check');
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
  // Every difference from the configured value is queued; equal values unqueue.
  function edit(v, p, value) {
    const target = v.target;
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
    const targets = {'openai-compatibility': new Map(), 'oauth-settings': new Map()};
    pairs.forEach(p => {
      const k = kindFor(p);
      if (k && matchStatus(p.provider, p.model) === 'exact') targets[k].set(p.key, {provider: p.provider, model_id: p.model});
    });
    if (!targets['openai-compatibility'].size && !targets['oauth-settings'].size) { applyStatus.textContent = 'No matched, editable models among the filtered models.'; return; }
    let queued = 0, skipped = 0;
    applyStatus.textContent = 'Collecting vendor values…';
    try {
      for (const k of Object.keys(targets)) {
        const list = [...targets[k].values()];
        if (!list.length) continue;
        const section = await readSection(k);
        for (let i = 0; i < list.length; i += 512) {
          const data = await plan(k, section.text, 'propose', list.slice(i, i + 512));
          (data && Array.isArray(data.targets) ? data.targets : []).forEach(t => {
            if (t.error || !Array.isArray(t.proposals)) { skipped++; return; }
            const target = {provider: t.provider, model_id: t.model_id};
            t.proposals.forEach(p => { if (p.status === 'missing') { const change = proposalChange(target, p); queue(k, change, changeLabel(target, p.field, change)); queued++; } });
          });
        }
      }
      applyStatus.textContent = queued + ' missing value(s) queued' + (skipped ? '; ' + skipped + ' model(s) are not editable.' : '.');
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
        const list = element('ul');
        b.diff.forEach(d => { total++; list.appendChild(element('li', d.path + ' · ' + fieldLabel(d.field) + ': ' + show(d.old) + ' → ' + (d.new === null ? 'removed' : show(d.new)))); });
        if (!b.diff.length) list.appendChild(element('li', 'No effective change (values are already set).'));
        previewResult.appendChild(list);
        b.warnings.forEach(w => previewResult.appendChild(element('p', 'Note: ' + w)));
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
          const check = await plan(b.kind, readback.text, 'apply', b.changes.map(c => c.delete ? {target: c.target, field: c.field, delete: true} : {target: c.target, field: c.field, value: c.value}));
          verified = !!check && Array.isArray(check.diff) && check.diff.length === 0;
        } catch (_) { verified = false; }
        allVerified = allVerified && verified;
        b.diff.forEach(d => history.push({time: new Date().toISOString(), kind: b.kind, target: d.target, path: d.path, field: d.field, old: d.old, new: d.new, etag_before: etagBefore, etag_after: etagAfter, verified}));
        b.changes.forEach(c => pending.delete(changeKey(b.kind, c.target, c.field)));
        if (!etagAfter && written < batches.length) {
          applyStatus.textContent = 'The core returned no ETag after writing ' + SECTION_PATHS[b.kind] + ', so the remaining sections were not written. Preview again.';
          break;
        }
      }
      if (written === batches.length) applyStatus.textContent = (allVerified ? 'Saved and read back.' : 'Saved, but the read-back could not confirm every value; check the history.') + ' The core reloads asynchronously; the runtime effect is not checked here.';
    } catch (_) {
      applyStatus.textContent = 'The write result is unknown after an error. Reload the page and review the values before retrying.';
    }
    clear(previewResult); renderPending(); renderHistory();
    if (written) showModel();
  });
  function renderHistory() {
    clear(historyList);
    history.forEach(h => {
      const li = element('li', h.time + ' · ' + h.path + ' · ' + fieldLabel(h.field) + ': ' + show(h.old) + ' → ' + (h.new === null ? 'removed' : show(h.new)) + (h.verified ? ' · read back' : ' · read-back mismatch') + ' ');
      const undo = element('button', 'Queue undo'); undo.type = 'button';
      undo.addEventListener('click', () => {
        const change = {target: h.target, field: h.field};
        if (h.new === null) change.expect_absent = true; else change.expect = h.new;
        if (h.old === null) change.delete = true; else change.value = h.old;
        queue(h.kind, change, 'Undo: ' + changeLabel(h.target, h.field, change));
        applyStatus.textContent = 'Undo queued. Review and apply it like any other change.';
      });
      li.appendChild(undo); historyList.appendChild(li);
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
  function stamp() { return new Date().toISOString().replace(/[:.]/g, '-'); }
  $('backup').addEventListener('click', async () => {
    try {
      const response = await managementFetch('/v8/management/config.yaml', {method: 'GET'});
      if (!response.ok) throw new Error('backup unavailable');
      applyStatus.textContent = download('cliproxyapi-config-' + stamp() + '.yaml', 'application/yaml', await response.text()) ? 'Config exported. It contains upstream API keys; store it privately.' : 'Downloads are not available in this view.';
    } catch (_) { applyStatus.textContent = 'The config could not be exported.'; }
  });
  $('export-history').addEventListener('click', () => {
    applyStatus.textContent = download('model-inspector-history.json', 'application/json', JSON.stringify(history, null, 2)) ? 'History exported (no secrets).' : 'Downloads are not available in this view.';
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
      const list = element('ul');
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
    if (importBackup.checked && !download('cliproxyapi-config-before-import-' + stamp() + '.yaml', 'application/yaml', s.current)) {
      applyStatus.textContent = 'The backup download is not available in this view, so nothing was imported. Untick the backup option to import without it.';
      importConfirm.disabled = false;
      return;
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
    const list = element('ul');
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
    referenceResult.appendChild(element('p', 'models.dev reference only — not manufacturer or account evidence and not a change recommendation.'));
    referenceResult.appendChild(element('p', 'Exact pair: ' + result.provider_id + ' / ' + result.model_id));
    referenceResult.appendChild(element('p', 'Source: ' + result.source.Origin + ' · retrieved: ' + result.source.RetrievedAt + ' · SHA-256: ' + result.source.SHA256));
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

  [search, provider, kind, state, match].forEach(control => control.addEventListener(control === search ? 'input' : 'change', () => { limit = 100; render(false); }));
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
  load();
})();
