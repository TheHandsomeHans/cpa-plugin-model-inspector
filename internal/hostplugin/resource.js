(() => {
  'use strict';
  const $ = id => document.getElementById(id);
  const status = $('status'), results = $('results'), summary = $('summary');
  const search = $('search'), provider = $('provider'), kind = $('kind'), state = $('state'), match = $('match'), view = $('view');
  const refresh = $('refresh'), more = $('more');
  const catalogStatus = $('catalog-status'), catalogRefresh = $('catalog-refresh');
  let credentials = [], limit = 100, loaded = false;
  // Match results keyed by provider + NUL + model ID; null until /matches loaded.
  let matches = null, catalog = null;
  const MATCH_LABELS = {exact: 'models.dev match', ambiguous: 'ambiguous', candidate: 'suggestion only', not_found: 'no models.dev entry', pending: 'not yet matched'};
  const RULE_LABELS = {exact_first_party: 'exact ID at the only first-party provider listing it', provider_hint: 'exact ID; first-party provider chosen by the CPA provider', strip_prefix: 'ID after removing the prefix', strip_suffix: 'ID after removing a suffix', non_first_party: 'exact ID at a third-party host only'};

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
  // Hosts do not hand the key to embedded plugin pages (the web UI stores it
  // obfuscated); a key typed here lives only in this variable, never in storage.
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
  function matchKey(providerID, model) { return providerID + '\u0000' + model; }
  function matchStatus(c, model) {
    const entry = matches && matches.get(matchKey(c.provider, model));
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
      ['Credentials with unknown provider', credentials.filter(c => c.provider === 'unknown').length],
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
  function matchesCredential(c) {
    return (!provider.value || c.provider === provider.value) && (!kind.value || c.kind === kind.value) && (!state.value || c.state === state.value);
  }
  function credentialText(c) { return c.provider + ' · ' + labelKind(c.kind) + (c.kindConflict ? ' (conflicting host auth types)' : '') + ' · ID ' + c.id + ' · ' + labelState(c.state); }
  function contains(text, query) { return text.toLocaleLowerCase().includes(query); }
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
      list.appendChild(element('li', label + ' — models.dev reference: ' + display + '; local, default, provider, manufacturer and account values: unknown.'));
    });
    return list;
  }
  function sourceText(source) {
    return 'Source: ' + source.Origin + ' · retrieved: ' + source.RetrievedAt + ' · SHA-256: ' + source.SHA256;
  }
  // Renders the models.dev association of one provider-model pair.
  function matchDetail(c, model) {
    const box = element('div', undefined, 'match');
    const entry = matches && matches.get(matchKey(c.provider, model));
    if (!entry) { box.appendChild(element('p', 'Provider ' + c.provider + ': not yet matched against models.dev.')); return box; }
    const m = entry.match;
    if (m.status === 'exact' && m.match) {
      box.appendChild(element('p', 'Provider ' + c.provider + ': models.dev match ' + m.match.provider_id + ' / ' + m.match.model_id + ' (' + (RULE_LABELS[m.match.rule] || m.match.rule) + ').'));
      if (entry.reference && entry.reference.source) {
        box.appendChild(element('p', sourceText(entry.reference.source)));
        box.appendChild(referenceFields(entry.reference));
      } else box.appendChild(element('p', 'Reference values could not be displayed.'));
      reviewControls(c, model, box);
    } else if (m.status === 'ambiguous' || m.status === 'candidate') {
      box.appendChild(element('p', 'Provider ' + c.provider + ': ' + (m.status === 'ambiguous' ? 'several first-party entries list this exact ID; none was selected.' : 'no exact first-party entry; suggestions only, not applied.')));
      const list = element('ul');
      (Array.isArray(m.candidates) ? m.candidates : []).forEach(r => list.appendChild(element('li', r.provider_id + ' / ' + r.model_id + ' — ' + (RULE_LABELS[r.rule] || r.rule))));
      box.appendChild(list);
    } else box.appendChild(element('p', 'Provider ' + c.provider + ': no models.dev entry found for this exact ID.'));
    return box;
  }
  function render() {
    clear(results);
    if (!loaded) { $('result-count').textContent = ''; more.hidden = true; return; }
    const query = search.value.trim().toLocaleLowerCase();
    const filtered = credentials.filter(matchesCredential);
    let rows;
    if (view.value === 'credentials') {
      lastModelRows = [];
      rows = filtered.filter(c => !query || contains(credentialText(c), query) || c.models.some(m => contains(m, query)))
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
    } else {
      const models = new Map();
      filtered.forEach(c => c.models.forEach(m => {
        if (query && !contains(m, query) && !contains(credentialText(c), query)) return;
        if (match.value && matchStatus(c, m) !== match.value) return;
        if (!models.has(m)) models.set(m, []);
        models.get(m).push(c);
      }));
      rows = [...models.entries()].sort((a, b) => a[0].localeCompare(b[0]));
      lastModelRows = rows;
      rows.slice(0, limit).forEach(([model, variants]) => {
        const detail = element('details', undefined, 'item');
        const head = element('summary', model + ' · ' + variants.length + ' credential variant(s)');
        const statuses = [...new Set(variants.map(c => matchStatus(c, model)))];
        statuses.forEach(s => head.appendChild(element('span', MATCH_LABELS[s] || s, 'badge ' + s)));
        detail.appendChild(head);
        const list = element('ul');
        variants.forEach(c => list.appendChild(element('li', credentialText(c))));
        detail.appendChild(list);
        [...new Set(variants.map(c => c.provider))].forEach(p => detail.appendChild(matchDetail(variants.find(c => c.provider === p), model)));
        results.appendChild(detail);
      });
    }
    $('result-count').textContent = rows.length ? 'Showing ' + Math.min(limit, rows.length) + ' of ' + rows.length + ' ' + (view.value === 'models' ? 'models' : 'credentials') + '.' : 'No matching results.';
    more.hidden = rows.length <= limit;
  }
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
    credentials = []; loaded = false; matches = null; renderSummary(); render();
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
      populateProviders(); renderSummary(); render();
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
      renderSummary(); render();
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
  // ---- Config corrections: read with ETag, plan in the plugin, write with If-Match ----
  const SECTION_PATHS = {'openai-compatibility': 'api-keys/openai-compatibility', 'oauth-settings': 'oauth/settings'};
  const FIELD_LABELS = {'max-context-length': 'Context length', 'display-name': 'Display name', 'input-modalities': 'Input modalities', 'output-modalities': 'Output modalities', 'thinking.levels': 'Thinking levels'};
  const pendingList = $('pending'), pendingStatus = $('pending-status'), previewResult = $('preview-result');
  const applyButton = $('apply'), applyStatus = $('apply-status'), historyList = $('history');
  const pending = new Map(), history = [];
  let previewed = null;
  function kindFor(c) { return c.provider.indexOf('openai-compatible-') === 0 ? 'openai-compatibility' : c.kind === 'oauth' ? 'oauth-settings' : ''; }
  function show(value) { return value === null || value === undefined ? 'not set' : JSON.stringify(value); }
  function fieldLabel(field) { return FIELD_LABELS[field] || field; }
  function changeKey(kind, target, field) { return [kind, target.provider, target.model_id, field].join('\u0000'); }
  function header(response, name) { return response.headers && typeof response.headers.get === 'function' ? response.headers.get(name) : null; }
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
      remove.addEventListener('click', () => { pending.delete(key); invalidatePreview(); renderPending(); });
      li.appendChild(remove); pendingList.appendChild(li);
    });
    pendingStatus.textContent = pending.size ? pending.size + ' pending change(s). Preview them before applying.' : 'No pending changes.';
  }
  function queue(kind, change, label) {
    pending.set(changeKey(kind, change.target, change.field), {kind, change, label});
    invalidatePreview(); renderPending();
  }
  function changeLabel(target, field, change) {
    return target.provider + ' / ' + target.model_id + ': ' + fieldLabel(field) + ' → ' + (change.delete ? 'remove' : show(change.value));
  }
  function proposalChange(target, p) {
    const change = {target, field: p.field, value: p.proposed};
    if (p.current_present) change.expect = p.current; else change.expect_absent = true;
    return change;
  }
  function reviewControls(c, model, box) {
    const kind = kindFor(c);
    if (!kind) { box.appendChild(element('p', 'Config corrections are available for OpenAI-compatible providers and OAuth channels only.')); return; }
    const button = element('button', 'Review config values'); button.type = 'button';
    const area = element('div');
    button.addEventListener('click', () => reviewModel(kind, {provider: c.provider, model_id: model}, area, button));
    box.appendChild(button); box.appendChild(area);
  }
  async function reviewModel(kind, target, area, button) {
    button.disabled = true; clear(area); area.appendChild(element('p', 'Reading config…'));
    try {
      const section = await readSection(kind);
      const data = await plan(kind, section.text, 'propose', [target]);
      const t = data && Array.isArray(data.targets) ? data.targets[0] : null;
      if (!t || !Array.isArray(t.proposals)) throw new Error('invalid proposals');
      clear(area);
      if (t.error) { area.appendChild(element('p', 'Not correctable: ' + t.error)); return; }
      area.appendChild(element('p', 'Config entry: ' + t.path));
      const choices = [];
      t.proposals.forEach(p => {
        const label = fieldLabel(p.field);
        if (p.status === 'missing' || p.status === 'differs') {
          const row = element('label'); const box = element('input'); box.type = 'checkbox'; box.checked = p.status === 'missing';
          row.appendChild(box);
          row.appendChild(element('span', label + ': ' + show(p.current_present ? p.current : null) + ' → ' + show(p.proposed) + (p.status === 'differs' ? ' (configured value differs; tick to overwrite)' : ' (missing)')));
          area.appendChild(row); choices.push([box, p]);
        } else if (p.status === 'equal') area.appendChild(element('p', label + ': already ' + show(p.current) + '.'));
        else area.appendChild(element('p', label + ': no proposal — ' + (p.reason || 'unavailable') + '.'));
      });
      area.appendChild(element('p', 'Output limit: ' + (t.output_limit !== undefined ? show(t.output_limit) + ' per models.dev; ' : '') + 'read-only, the core config has no output-limit field.'));
      if (choices.length) {
        const add = element('button', 'Queue selected'); add.type = 'button';
        add.addEventListener('click', () => {
          let n = 0;
          choices.forEach(([box, p]) => { if (box.checked) { const change = proposalChange(target, p); queue(kind, change, changeLabel(target, p.field, change)); n++; } });
          applyStatus.textContent = n + ' change(s) queued.';
        });
        area.appendChild(add);
      }
    } catch (_) {
      clear(area); area.appendChild(element('p', 'Config values could not be read. Check authentication and try again.'));
    } finally { button.disabled = false; }
  }
  let lastModelRows = [];
  $('queue-missing').addEventListener('click', async () => {
    const targets = {'openai-compatibility': new Map(), 'oauth-settings': new Map()};
    lastModelRows.forEach(([model, variants]) => variants.forEach(c => {
      const kind = kindFor(c);
      if (kind && matchStatus(c, model) === 'exact') targets[kind].set(c.provider + '\u0000' + model, {provider: c.provider, model_id: model});
    }));
    if (!targets['openai-compatibility'].size && !targets['oauth-settings'].size) { applyStatus.textContent = 'No matched, correctable models in the current Models view.'; return; }
    let queued = 0, skipped = 0;
    applyStatus.textContent = 'Collecting proposals…';
    try {
      for (const kind of Object.keys(targets)) {
        const list = [...targets[kind].values()];
        if (!list.length) continue;
        const section = await readSection(kind);
        for (let i = 0; i < list.length; i += 512) {
          const data = await plan(kind, section.text, 'propose', list.slice(i, i + 512));
          (data && Array.isArray(data.targets) ? data.targets : []).forEach(t => {
            if (t.error || !Array.isArray(t.proposals)) { skipped++; return; }
            const target = {provider: t.provider, model_id: t.model_id};
            t.proposals.forEach(p => { if (p.status === 'missing') { const change = proposalChange(target, p); queue(kind, change, changeLabel(target, p.field, change)); queued++; } });
          });
        }
      }
      applyStatus.textContent = queued + ' missing value(s) queued' + (skipped ? '; ' + skipped + ' model(s) are not correctable (see their details).' : '.');
    } catch (_) { applyStatus.textContent = 'Proposals could not be collected. Check authentication and try again.'; }
  });
  $('clear-pending').addEventListener('click', () => { pending.clear(); invalidatePreview(); renderPending(); applyStatus.textContent = ''; });
  $('preview').addEventListener('click', async () => {
    invalidatePreview();
    if (!pending.size) { applyStatus.textContent = 'Nothing to preview.'; return; }
    applyStatus.textContent = 'Checking for Model Meta Sync…';
    try {
      const blocked = await metaSyncBlock();
      if (blocked) { applyStatus.textContent = blocked; return; }
      const byKind = new Map();
      pending.forEach(item => { if (!byKind.has(item.kind)) byKind.set(item.kind, []); byKind.get(item.kind).push(item.change); });
      const batches = [];
      for (const [kind, changes] of byKind) {
        const section = await readSection(kind);
        const data = await plan(kind, section.text, 'apply', changes);
        if (!data || typeof data.section_json !== 'string' || !Array.isArray(data.diff)) throw new Error('invalid plan');
        batches.push({kind, etag: section.etag, sectionJSON: data.section_json, diff: data.diff, warnings: Array.isArray(data.warnings) ? data.warnings : [], changes});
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
      applyStatus.textContent = err && err.status === 409 ? 'A configured value changed since it was queued. Review the model again.' : err && err.status === 422 ? 'A change cannot be applied: ' + err.message : 'Preview failed. Check authentication and try again.';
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
        applyStatus.textContent = 'Undo queued. Preview and apply it like any other change.';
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
  $('backup').addEventListener('click', async () => {
    try {
      const response = await managementFetch('/v8/management/config.yaml', {method: 'GET'});
      if (!response.ok) throw new Error('backup unavailable');
      const stamp = new Date().toISOString().replace(/[:.]/g, '-');
      applyStatus.textContent = download('cliproxyapi-config-' + stamp + '.yaml', 'application/yaml', await response.text()) ? 'Backup downloaded. It contains upstream API keys; store it privately.' : 'Downloads are not available in this view.';
    } catch (_) { applyStatus.textContent = 'The config backup could not be read.'; }
  });
  $('export-history').addEventListener('click', () => {
    applyStatus.textContent = download('model-inspector-history.json', 'application/json', JSON.stringify(history, null, 2)) ? 'History exported (no secrets).' : 'Downloads are not available in this view.';
  });
  const referenceStart = $('reference-start'), referenceCheck = $('reference-check'), referenceCancel = $('reference-cancel');
  const referenceStatus = $('reference-status'), referenceResult = $('reference-result');
  let referenceToken = '', referenceGeneration = 0;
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
    referenceResult.appendChild(element('p', sourceText(result.source)));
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
  [search, provider, kind, state, match, view].forEach(control => control.addEventListener(control === search ? 'input' : 'change', () => { limit = 100; render(); }));
  more.addEventListener('click', () => { limit += 100; render(); });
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
