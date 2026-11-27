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
  function managementKey() {
    try {
      const auth = JSON.parse(localStorage.getItem('cli-proxy-auth') || 'null');
      return auth && auth.state && auth.state.managementKey;
    } catch (_) { return undefined; /* Storage may be unavailable or malformed. */ }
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
        status.textContent = 'Management authentication is unavailable. Open this plugin from a signed-in host and try Refresh inventory.';
        return;
      }
      const response = await managementFetch('/v0/management/model-inspector/inventory', {method: 'GET'});
      if (response.status === 401 || response.status === 403) {
        status.textContent = 'Management authentication failed. Sign in again in the host, then refresh the inventory.';
        return;
      }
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
  catalogRefresh.addEventListener('click', () => syncCatalog(true));
  load();
})();
