package hostplugin

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

const planSection = `[{"name":"Fixture-Prov","api-key-entries":[{"api-key":"PLAN-SENTINEL-KEY"}],"models":[{"name":"chat-mini"},{"name":"unknown-model","max-context-length":7}]}]`

func planCall(p *Plugin, body string) managementResponse {
	raw, _ := json.Marshal(managementRequest{Method: "POST", Path: PlanPath, Headers: http.Header{"Content-Type": {"application/json"}}, Body: []byte(body)})
	var e struct{ Result managementResponse }
	_ = json.Unmarshal(p.Handle("management.handle", raw), &e)
	return e.Result
}

type planTargetResult struct {
	Error       string `json:"error"`
	MatchStatus string `json:"match_status"`
	OutputLimit any    `json:"output_limit"`
	Proposals   []struct {
		Field    string `json:"field"`
		Status   string `json:"status"`
		Proposed any    `json:"proposed"`
	} `json:"proposals"`
}

func TestPlanProposeUsesPluginCatalog(t *testing.T) {
	h := newCatalogHarness(t, hostModels)
	h.refresh(t, false)
	r := planCall(h.p, `{"action":"propose","kind":"openai-compatibility","section":`+planSection+`,"targets":[{"provider":"openai-compatible-fixture-prov","model_id":"chat-mini"},{"provider":"openai-compatible-fixture-prov","model_id":"unknown-model"},{"provider":"openai-compatible-nope","model_id":"x"}]}`)
	if r.StatusCode != 200 || strings.Contains(string(r.Body), "PLAN-SENTINEL-KEY") {
		t.Fatalf("propose: %d %s", r.StatusCode, r.Body)
	}
	var got struct {
		Targets  []planTargetResult `json:"targets"`
		Warnings []string           `json:"warnings"`
	}
	if err := json.Unmarshal(r.Body, &got); err != nil || len(got.Targets) != 3 || len(got.Warnings) == 0 {
		t.Fatalf("decode: %v %s", err, r.Body)
	}
	exact := got.Targets[0]
	if exact.MatchStatus != "exact" || exact.OutputLimit != float64(8192) || len(exact.Proposals) != 5 {
		t.Fatalf("exact: %+v", exact)
	}
	want := map[string]string{"max-context-length": `200000`, "display-name": `"Chat Mini"`, "input-modalities": `["text","image"]`, "output-modalities": `["text"]`, "thinking.levels": `["low","high"]`}
	for _, pr := range exact.Proposals {
		v, _ := json.Marshal(pr.Proposed)
		if pr.Status != "missing" || string(v) != want[pr.Field] {
			t.Fatalf("%s: %s %s", pr.Field, pr.Status, v)
		}
	}
	none := got.Targets[1]
	if none.MatchStatus != "not_found" {
		t.Fatalf("unknown: %+v", none)
	}
	for _, pr := range none.Proposals {
		if pr.Status != "unavailable" {
			t.Fatalf("value invented without exact match: %+v", pr)
		}
	}
	if got.Targets[2].Error == "" || len(got.Targets[2].Proposals) != 0 {
		t.Fatalf("unresolved: %+v", got.Targets[2])
	}
}

func TestPlanProposeMatchesUpstreamNameOfAlias(t *testing.T) {
	h := newCatalogHarness(t, hostModels)
	h.refresh(t, false)
	section := `[{"name":"Fixture-Prov","models":[{"name":"chat-mini","alias":"my-chat"}]}]`
	r := planCall(h.p, `{"action":"propose","kind":"openai-compatibility","section":`+section+`,"targets":[{"provider":"openai-compatible-fixture-prov","model_id":"my-chat"},{"provider":"openai-compatible-fixture-prov","model_id":"my-chat","match_id":"unknown-model"}]}`)
	var got struct {
		Targets []struct {
			Upstream, Alias string
			MatchID         string                                 `json:"match_id"`
			Values          *struct{ Name struct{ Value string } } `json:"reference_values"`
		} `json:"targets"`
	}
	if err := json.Unmarshal(r.Body, &got); err != nil || len(got.Targets) != 2 {
		t.Fatalf("decode: %v %s", err, r.Body)
	}
	if a := got.Targets[0]; a.Upstream != "chat-mini" || a.Alias != "my-chat" || a.MatchID != "chat-mini" || a.Values == nil || a.Values.Name.Value != "Chat Mini" {
		t.Fatalf("alias: %s", r.Body)
	}
	if b := got.Targets[1]; b.MatchID != "unknown-model" || b.Values != nil {
		t.Fatalf("explicit match_id: %s", r.Body)
	}
}

func TestPlanApply(t *testing.T) {
	h := newCatalogHarness(t, hostModels)
	r := planCall(h.p, `{"action":"apply","kind":"openai-compatibility","section":`+planSection+`,"changes":[{"target":{"provider":"openai-compatible-fixture-prov","model_id":"chat-mini"},"field":"max-context-length","value":200000}]}`)
	if r.StatusCode != 200 {
		t.Fatalf("apply: %d %s", r.StatusCode, r.Body)
	}
	var got struct {
		SectionJSON string `json:"section_json"`
		Diff        []struct {
			Target      struct{ Provider, ModelID string }
			Path, Field string
			Old, New    any
		} `json:"diff"`
		Warnings []string `json:"warnings"`
	}
	if err := json.Unmarshal(r.Body, &got); err != nil || len(got.Diff) != 1 || got.Diff[0].New != float64(200000) || got.Diff[0].Old != nil || got.Diff[0].Target.Provider != "openai-compatible-fixture-prov" || len(got.Warnings) != 2 {
		t.Fatalf("apply result: %v %s", err, r.Body)
	}
	// The candidate is the full section for the PUT, so it carries the key.
	if !strings.Contains(got.SectionJSON, "PLAN-SENTINEL-KEY") || !strings.Contains(got.SectionJSON, `"max-context-length":200000`) {
		t.Fatal("candidate section incomplete")
	}
	// Large integers survive byte-exact in the candidate string.
	big := planCall(h.p, `{"action":"apply","kind":"openai-compatibility","section":[{"name":"p","huge":12345678901234567890,"models":[{"name":"m"}]}],"changes":[{"target":{"provider":"openai-compatible-p","model_id":"m"},"field":"max-context-length","value":5}]}`)
	if big.StatusCode != 200 || !strings.Contains(string(big.Body), `12345678901234567890`) {
		t.Fatalf("large integer: %s", big.Body)
	}
	for _, tc := range []struct {
		body string
		code int
	}{
		{`{"action":"apply","kind":"openai-compatibility","section":` + planSection + `,"changes":[{"target":{"provider":"openai-compatible-fixture-prov","model_id":"unknown-model"},"field":"max-context-length","value":5,"expect":6}]}`, 409},
		{`{"action":"apply","kind":"openai-compatibility","section":` + planSection + `,"changes":[{"target":{"provider":"openai-compatible-x","model_id":"m"},"field":"max-context-length","value":5}]}`, 422},
		{`{"action":"apply","kind":"openai-compatibility","section":` + planSection + `,"changes":[{"target":{"provider":"openai-compatible-fixture-prov","model_id":"chat-mini"},"field":"max-output-tokens","value":5}]}`, 422},
		{`{"action":"apply","kind":"oauth-settings","section":` + planSection + `,"changes":[{"target":{"provider":"codex","model_id":"m"},"field":"max-context-length","value":5}]}`, 422},
		{`{"action":"apply","kind":"openai-compatibility","section":` + planSection + `,"changes":[],"extra":1}`, 400},
		{`{"action":"apply","kind":"yaml","section":[],"changes":[]}`, 400},
		{`{"action":"delete","kind":"openai-compatibility","section":[]}`, 400},
		{`{"action":"propose","kind":"openai-compatibility","section":[],"targets":[]}`, 400},
		{`{"action":"apply","kind":"openai-compatibility","section":"not json section"}`, 422},
		{`{"action":"apply","kind":"openai-compatibility","section":[]} {}`, 400},
	} {
		res := planCall(h.p, tc.body)
		if res.StatusCode != tc.code || strings.Contains(string(res.Body), "PLAN-SENTINEL-KEY") {
			t.Fatalf("%s: %d %s", tc.body, res.StatusCode, res.Body)
		}
	}
	raw, _ := json.Marshal(managementRequest{Method: "POST", Path: PlanPath, Headers: http.Header{"Content-Type": {"text/plain"}}, Body: []byte(`{}`)})
	var e struct{ Result managementResponse }
	_ = json.Unmarshal(h.p.Handle("management.handle", raw), &e)
	if e.Result.StatusCode != 400 {
		t.Fatalf("content type: %d", e.Result.StatusCode)
	}
	if res := planCall(h.p, strings.Repeat(" ", maxPlanBody+1)); res.StatusCode != 400 {
		t.Fatalf("oversize: %d", res.StatusCode)
	}
}
