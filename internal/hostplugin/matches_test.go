package hostplugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"cpa-model-inspector/internal/matching"
	"cpa-model-inspector/internal/reference"
)

// catalogPlugin returns a plugin whose catalog downloads are counted and served
// from the synthetic fixture, with a controllable clock and host inventory.
type catalogHarness struct {
	p     *Plugin
	mu    sync.Mutex
	now   time.Time
	calls int
	fail  bool
}

func newCatalogHarness(t *testing.T, hostModels string) *catalogHarness {
	t.Helper()
	data := fixture(t)
	h := &catalogHarness{now: time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)}
	p, err := New(func(method string, _ []byte) (json.RawMessage, error) {
		switch method {
		case "host.auth.models":
			return json.RawMessage(hostModels), nil
		case "host.auth.list":
			return json.RawMessage(`{"files":[{"id":"secret-file.json","auth_index":"idx-a","account_type":"oauth","email":"person@example.com"}]}`), nil
		}
		return nil, errors.New("unexpected callback")
	})
	if err != nil {
		t.Fatal(err)
	}
	p.references.now = func() time.Time { h.mu.Lock(); defer h.mu.Unlock(); return h.now }
	p.references.fetchDoc = func(ctx context.Context) (*reference.Document, error) {
		h.mu.Lock()
		h.calls++
		fail := h.fail
		h.mu.Unlock()
		if fail {
			return nil, errors.New("synthetic outage")
		}
		return reference.Parse(bytes.NewReader(data), reference.ParseOptions{RetrievedAt: time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)})
	}
	// Synthetic fixture providers stand in for first parties.
	p.matchOptions = matching.Options{FirstParty: []string{"alpha", "beta"}, ProviderHints: map[string][]string{"cpa-beta": {"beta"}}, Suffixes: []string{"-thinking"}}
	h.p = p
	t.Cleanup(p.Shutdown)
	return h
}

func (h *catalogHarness) advance(d time.Duration) { h.mu.Lock(); h.now = h.now.Add(d); h.mu.Unlock() }
func (h *catalogHarness) downloads() int          { h.mu.Lock(); defer h.mu.Unlock(); return h.calls }

// refresh issues refresh_catalog and waits for any started job.
func (h *catalogHarness) refresh(t *testing.T, force bool) managementResponse {
	t.Helper()
	body := `{"action":"refresh_catalog"}`
	if force {
		body = `{"action":"refresh_catalog","force":true}`
	}
	r := referenceCall(h.p, body, "application/json")
	if r.StatusCode == 202 {
		h.p.references.wait()
	}
	return r
}

func matchesCall(t *testing.T, p *Plugin) matchesResult {
	t.Helper()
	r := request(t, p, MatchesPath)
	if r.StatusCode != 200 {
		t.Fatalf("matches: %d %s", r.StatusCode, r.Body)
	}
	for _, leak := range []string{"secret-file", "person@example.com", "idx-a", `"context"`} {
		if strings.Contains(string(r.Body), leak) {
			t.Fatalf("leak %q: %s", leak, r.Body)
		}
	}
	var m matchesResult
	if err := json.Unmarshal(r.Body, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

const hostModels = `{"credentials":[
 {"id":"secret-file.json","auth_index":"idx-a","provider":"cpa-alpha","auth_kind":"oauth","models":["chat-mini","shared-id","shared-id-thinking","unknown-model"]},
 {"id":"other","auth_index":"idx-b","provider":"cpa-beta","auth_kind":"api_key","models":["shared-id","chat-mini"]},
 {"id":"third","auth_index":"idx-c","provider":"cpa-alpha","auth_kind":"oauth","models":["chat-mini"]}]}`

func TestCatalogCacheTTLAndStale(t *testing.T) {
	h := newCatalogHarness(t, hostModels)
	if r := h.refresh(t, false); r.StatusCode != 202 || h.downloads() != 1 {
		t.Fatalf("first refresh: %d, downloads %d", r.StatusCode, h.downloads())
	}
	if r := h.refresh(t, false); r.StatusCode != 200 || !strings.Contains(string(r.Body), `"fresh"`) || h.downloads() != 1 {
		t.Fatalf("fresh cache re-downloaded: %d %s", r.StatusCode, r.Body)
	}
	if r := h.refresh(t, true); r.StatusCode != 202 || h.downloads() != 2 {
		t.Fatalf("forced refresh: %d, downloads %d", r.StatusCode, h.downloads())
	}
	h.advance(CatalogTTL + time.Minute)
	if _, info := h.p.references.catalog(); info.State != "stale" {
		t.Fatalf("expired catalog: %+v", info)
	}
	h.mu.Lock()
	h.fail = true
	h.mu.Unlock()
	if r := h.refresh(t, false); r.StatusCode != 202 || h.downloads() != 3 {
		t.Fatalf("expired refresh: %d", r.StatusCode)
	}
	doc, info := h.p.references.catalog()
	if doc == nil || info.State != "stale" || info.Source == nil {
		t.Fatalf("failed refresh must keep last document as stale: %+v", info)
	}
	// A failed refresh is retried even within the TTL window.
	h.mu.Lock()
	h.fail = false
	h.mu.Unlock()
	if r := h.refresh(t, false); r.StatusCode != 202 {
		t.Fatalf("retry after failure: %d", r.StatusCode)
	}
	if _, info := h.p.references.catalog(); info.State != "fresh" {
		t.Fatalf("after successful retry: %+v", info)
	}
}

func TestManualLookupUsesFreshCache(t *testing.T) {
	h := newCatalogHarness(t, hostModels)
	h.refresh(t, false)
	token := startReference(t, h.p)
	h.p.references.wait()
	r := referenceCall(h.p, `{"action":"status","token":"`+token+`"}`, "application/json")
	if r.StatusCode != 200 || !strings.Contains(string(r.Body), `"state":"complete"`) || h.downloads() != 1 {
		t.Fatalf("lookup: %s, downloads %d", r.Body, h.downloads())
	}
}

func TestRefreshCatalogValidation(t *testing.T) {
	h := newCatalogHarness(t, hostModels)
	for _, body := range []string{
		`{"action":"refresh_catalog","provider_id":"alpha"}`,
		`{"action":"refresh_catalog","token":"x"}`,
		`{"action":"start","provider_id":"alpha","model_id":"chat-mini","force":true}`,
	} {
		if r := referenceCall(h.p, body, "application/json"); r.StatusCode != 400 {
			t.Fatalf("accepted %s: %d", body, r.StatusCode)
		}
	}
}

func TestMatchesWithoutCatalog(t *testing.T) {
	h := newCatalogHarness(t, hostModels)
	m := matchesCall(t, h.p)
	if m.Catalog.State != "missing" || m.Catalog.Source != nil || len(m.Models) != 6 || h.downloads() != 0 {
		t.Fatalf("got %+v, downloads %d", m, h.downloads())
	}
	for _, e := range m.Models {
		if e.Match.Status != matching.NotFound || e.Reference != nil {
			t.Fatalf("no catalog must not match: %+v", e)
		}
	}
}

func TestMatchesAgainstCatalog(t *testing.T) {
	h := newCatalogHarness(t, hostModels)
	h.refresh(t, false)
	m := matchesCall(t, h.p)
	if m.Catalog.State != "fresh" || m.Catalog.Source == nil || m.Caveat != reference.ReferenceCaveat {
		t.Fatalf("catalog: %+v", m.Catalog)
	}
	got := map[string]matchEntry{}
	for _, e := range m.Models {
		got[e.Provider+" "+e.ModelID] = e
	}
	if len(got) != 6 {
		t.Fatalf("pairs: %v", got)
	}
	e := got["cpa-alpha chat-mini"]
	if e.CredentialCount != 2 || e.Match.Status != matching.Exact || e.Match.Match.ProviderID != "alpha" || e.Reference == nil || !e.Reference.ContextLimit.Present || e.Reference.ContextLimit.Value != 200000 {
		t.Fatalf("chat-mini: %+v", e)
	}
	if e := got["cpa-alpha shared-id"]; e.Match.Status != matching.Ambiguous || len(e.Match.Candidates) != 2 || e.Reference != nil {
		t.Fatalf("ambiguous: %+v", e)
	}
	if e := got["cpa-beta shared-id"]; e.Match.Status != matching.Exact || e.Match.Match.ProviderID != "beta" || e.Match.Match.Rule != matching.RuleProviderHint || e.Reference.ContextLimit.Value != 200000 {
		t.Fatalf("hinted: %+v", e)
	}
	if e := got["cpa-alpha shared-id-thinking"]; e.Match.Status != matching.Candidate || e.Reference != nil {
		t.Fatalf("suffix candidate: %+v", e)
	}
	if e := got["cpa-alpha unknown-model"]; e.Match.Status != matching.NotFound {
		t.Fatalf("unknown: %+v", e)
	}
}

func TestMatchesHostFailure(t *testing.T) {
	p, _ := New(func(string, []byte) (json.RawMessage, error) { return nil, errors.New("down") })
	defer p.Shutdown()
	if r := request(t, p, MatchesPath); r.StatusCode != 502 {
		t.Fatalf("got %d", r.StatusCode)
	}
}
