(() => {
  'use strict';
  const $ = id => document.getElementById(id);
  const status = $('status'), results = $('results'), summary = $('summary');
  const search = $('search'), provider = $('provider'), kind = $('kind'), state = $('state'), view = $('view');
  const refresh = $('refresh'), more = $('more');
  let credentials = [], limit = 100, loaded = false;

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
        if (!models.has(m)) models.set(m, []);
        models.get(m).push(c);
      }));
      rows = [...models.entries()].sort((a, b) => a[0].localeCompare(b[0]));
      rows.slice(0, limit).forEach(([model, variants]) => {
        const detail = element('details', undefined, 'item');
        detail.appendChild(element('summary', model + ' · ' + variants.length + ' credential variant(s)'));
        const list = element('ul');
        variants.forEach(c => list.appendChild(element('li', credentialText(c))));
        detail.appendChild(list); results.appendChild(detail);
      });
    }
    $('result-count').textContent = rows.length ? 'Showing ' + Math.min(limit, rows.length) + ' of ' + rows.length + ' ' + (view.value === 'models' ? 'models' : 'credentials') + '.' : 'No matching results.';
    more.hidden = rows.length <= limit;
  }
  async function load() {
    refresh.disabled = true;
    status.textContent = 'Loading inventory…';
    credentials = []; loaded = false; renderSummary(); render();
    try {
      let key;
      try {
        const auth = JSON.parse(localStorage.getItem('cli-proxy-auth') || 'null');
        key = auth && auth.state && auth.state.managementKey;
      } catch (_) { /* Storage may be unavailable or malformed. */ }
      if (typeof key !== 'string' || !key.trim()) {
        status.textContent = 'Management authentication is unavailable. Open this plugin from a signed-in host and try Refresh inventory.';
        return;
      }
      const response = await fetch('/v0/management/model-inspector/inventory', {
        method: 'GET', mode: 'same-origin', credentials: 'same-origin', redirect: 'error', cache: 'no-store', referrerPolicy: 'no-referrer',
        headers: { 'Authorization': 'Bearer ' + key, 'Accept': 'application/json' }
      });
      key = undefined;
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
  }
  const referenceStart = $('reference-start'), referenceCheck = $('reference-check'), referenceCancel = $('reference-cancel');
  const referenceStatus = $('reference-status'), referenceResult = $('reference-result');
  let referenceToken = '', referenceGeneration = 0;
  async function referenceCommand(body) {
    let key;
    try {
      const auth = JSON.parse(localStorage.getItem('cli-proxy-auth') || 'null');
      key = auth && auth.state && auth.state.managementKey;
    } catch (_) { /* Storage may be unavailable. */ }
    if (typeof key !== 'string' || !key.trim()) throw new Error('authentication unavailable');
    const response = await fetch('/v0/management/model-inspector/reference', {
      method: 'POST', mode: 'same-origin', credentials: 'same-origin', redirect: 'error', cache: 'no-store', referrerPolicy: 'no-referrer',
      headers: { 'Authorization': 'Bearer ' + key, 'Accept': 'application/json', 'Content-Type': 'application/json' }, body: JSON.stringify(body)
    });
    key = undefined;
    if (!response.ok) throw new Error('reference unavailable');
    return response.json();
  }
  function renderReference(result) {
    if (!result || !result.source) throw new Error('invalid reference');
    clear(referenceResult);
    referenceResult.appendChild(element('p', 'models.dev reference only — not manufacturer or account evidence and not a change recommendation.'));
    referenceResult.appendChild(element('p', 'Exact pair: ' + result.provider_id + ' / ' + result.model_id));
    referenceResult.appendChild(element('p', 'Source: ' + result.source.Origin + ' · retrieved: ' + result.source.RetrievedAt + ' · SHA-256: ' + result.source.SHA256));
    const list = element('ul');
    function optionalValue(value) {
      return value && value.Present === true ? JSON.stringify(value.Value) : 'unknown (not present in reference)';
    }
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
    referenceResult.appendChild(list);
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
  [search, provider, kind, state, view].forEach(control => control.addEventListener(control === search ? 'input' : 'change', () => { limit = 100; render(); }));
  more.addEventListener('click', () => { limit += 100; render(); });
  refresh.addEventListener('click', load);
  load();
})();
