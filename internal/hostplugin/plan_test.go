package hostplugin

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"cpa-model-inspector/internal/reference"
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
	if exact.MatchStatus != "exact" || exact.OutputLimit != float64(8192) || len(exact.Proposals) != 9 {
		t.Fatalf("exact: %+v", exact)
	}
	want := map[string]string{"max-context-length": `200000`, "display-name": `"Chat Mini"`, "input-modalities": `["text","image"]`, "output-modalities": `["text"]`, "thinking.levels": `["low","high"]`}
	for _, pr := range exact.Proposals {
		v, _ := json.Marshal(pr.Proposed)
		if want[pr.Field] == "" {
			// chat-mini has an effort option: no budget bounds, no booleans.
			if pr.Status != "unavailable" {
				t.Fatalf("%s: %s %s", pr.Field, pr.Status, v)
			}
			continue
		}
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

func TestPlanAPIKeyFamily(t *testing.T) {
	h := newCatalogHarness(t, hostModels)
	h.refresh(t, false)
	section := `[{"api-key":"PLAN-SENTINEL-KEY","base-url":"https://example.invalid","models":[{"name":"chat-mini","alias":"my-chat","thinking":{"levels":["low"]}}]}]`
	r := planCall(h.p, `{"action":"propose","kind":"claude-api-key","section":`+section+`,"targets":[{"provider":"claude","model_id":"my-chat"},{"provider":"claude","model_id":"absent"}]}`)
	if r.StatusCode != 200 || strings.Contains(string(r.Body), "PLAN-SENTINEL-KEY") {
		t.Fatalf("propose: %d %s", r.StatusCode, r.Body)
	}
	var got struct {
		Targets []struct {
			Error, Path, Upstream, Alias string
			MatchID                      string `json:"match_id"`
			Proposals                    []any  `json:"proposals"`
		} `json:"targets"`
		Warnings []string `json:"warnings"`
	}
	if err := json.Unmarshal(r.Body, &got); err != nil || len(got.Targets) != 2 || len(got.Warnings) != 2 || !strings.Contains(got.Warnings[0], "api-keys.claude list") {
		t.Fatalf("decode: %v %s", err, r.Body)
	}
	if a := got.Targets[0]; a.Error != "" || a.Path != "api-keys.claude[0].models[alias=my-chat]" || a.Upstream != "chat-mini" || a.MatchID != "chat-mini" || len(a.Proposals) != 7 {
		t.Fatalf("family target: %s", r.Body)
	}
	if !strings.Contains(got.Targets[1].Error, "adding one would change routing") {
		t.Fatalf("absent model: %s", r.Body)
	}
	apply := planCall(h.p, `{"action":"apply","kind":"claude-api-key","section":`+section+`,"changes":[{"target":{"provider":"claude","model_id":"my-chat"},"field":"thinking.zero-allowed","value":false}]}`)
	var res struct {
		SectionJSON string `json:"section_json"`
	}
	if apply.StatusCode != 200 || json.Unmarshal(apply.Body, &res) != nil || !strings.Contains(res.SectionJSON, `"thinking":{"levels":["low"],"zero-allowed":false}`) {
		t.Fatalf("apply: %d %s", apply.StatusCode, apply.Body)
	}
	// Outside section_json the key never appears.
	if strings.Count(string(apply.Body), "PLAN-SENTINEL-KEY") != 1 {
		t.Fatalf("key echoed outside section_json: %s", apply.Body)
	}
	bad := planCall(h.p, `{"action":"apply","kind":"claude-api-key","section":`+section+`,"changes":[{"target":{"provider":"claude","model_id":"my-chat"},"field":"thinking.zero-allowed","value":"false"}]}`)
	if bad.StatusCode != 422 || strings.Contains(string(bad.Body), "PLAN-SENTINEL-KEY") {
		t.Fatalf("string bool: %d %s", bad.StatusCode, bad.Body)
	}
}

func TestToPatchReferenceBudget(t *testing.T) {
	var r referenceResult
	r.ReasoningOptions.Present = true
	r.ReasoningOptions.Value = []reference.ReasoningOption{{Kind: "budget_tokens", Min: reference.Optional[int64]{Present: true, Value: 1024}, Max: reference.Optional[int64]{Present: true, Value: 32000}}}
	ref := toPatchReference(r)
	if ref.BudgetMin == nil || *ref.BudgetMin != 1024 || ref.BudgetMax == nil || *ref.BudgetMax != 32000 {
		t.Fatalf("budget: %+v", ref)
	}
	r.ReasoningOptions.Value[0].Kind = "effort"
	if ref := toPatchReference(r); ref.BudgetMin != nil || ref.BudgetMax != nil {
		t.Fatalf("effort option carried bounds: %+v", ref)
	}
}

func TestPlanLiveRequest(t *testing.T) {
	h := newCatalogHarness(t, hostModels)
	h.refresh(t, false)
	section := `[{"name":"Fixture-Prov","base-url":"https://example.invalid/v1","api-key-entries":[{"api-key":"PLAN-SENTINEL-KEY","auth-index":"idx-1"}],"models":[{"name":"chat-mini"}]}]`
	r := planCall(h.p, `{"action":"propose","kind":"openai-compatibility","section":`+section+`,"targets":[{"provider":"openai-compatible-fixture-prov","model_id":"chat-mini"}]}`)
	if r.StatusCode != 200 || strings.Contains(string(r.Body), "PLAN-SENTINEL-KEY") {
		t.Fatalf("propose: %d %s", r.StatusCode, r.Body)
	}
	var got struct {
		Targets []struct {
			Error       string `json:"error"`
			LiveRequest *struct {
				AuthIndex string `json:"auth_index"`
				URL       string `json:"url"`
				Format    string `json:"format"`
			} `json:"live_request"`
		} `json:"targets"`
	}
	if err := json.Unmarshal(r.Body, &got); err != nil || len(got.Targets) != 1 || got.Targets[0].LiveRequest == nil {
		t.Fatalf("live_request missing: %v %s", err, r.Body)
	}
	if lr := got.Targets[0].LiveRequest; lr.AuthIndex != "idx-1" || lr.URL != "https://example.invalid/v1/models" || lr.Format != "openai" {
		t.Fatalf("live_request: %+v", lr)
	}

	oauth := planCall(h.p, `{"action":"propose","kind":"oauth-settings","section":{"codex":[{"name":"gpt-x","max-context-length":1}]},"targets":[{"provider":"codex","model_id":"gpt-x"}]}`)
	if oauth.StatusCode != 200 || strings.Contains(string(oauth.Body), "live_request") {
		t.Fatalf("oauth live_request: %d %s", oauth.StatusCode, oauth.Body)
	}
}

func TestPlanPinGroups(t *testing.T) {
	h := newCatalogHarness(t, hostModels)
	h.refresh(t, false)
	section := `[{"name":"empty","api-key":"PLAN-SENTINEL-KEY","models":[]},{"name":"listed","api-key":"PLAN-SENTINEL-KEY-2","models":[{"name":"chat-mini"}]},{"name":"absent","prefix":"pfx","api-key":"PLAN-SENTINEL-KEY-3"}]`
	r := planCall(h.p, `{"action":"propose","kind":"claude-api-key","section":`+section+`,"targets":[{"provider":"claude","model_id":"absent"},{"provider":"gemini","model_id":"absent"}]}`)
	if r.StatusCode != 200 || strings.Contains(string(r.Body), "PLAN-SENTINEL-KEY") {
		t.Fatalf("propose: %d %s", r.StatusCode, r.Body)
	}
	var got struct {
		Targets []struct {
			Error     string `json:"error"`
			PinGroups []struct {
				Index  int    `json:"index"`
				Name   string `json:"name"`
				Prefix string `json:"prefix"`
			} `json:"pin_groups"`
		} `json:"targets"`
		Warnings []string `json:"warnings"`
	}
	if err := json.Unmarshal(r.Body, &got); err != nil || len(got.Targets) != 2 {
		t.Fatalf("decode: %v %s", err, r.Body)
	}
	pins := got.Targets[0].PinGroups
	if !strings.Contains(got.Targets[0].Error, "adding one would change routing") || len(pins) != 2 || pins[0].Index != 0 || pins[0].Name != "empty" || pins[1].Index != 2 || pins[1].Prefix != "pfx" {
		t.Fatalf("pin groups: %s", r.Body)
	}
	if !strings.Contains(got.Warnings[0], "Pinning a model list freezes") {
		t.Fatalf("warning: %s", r.Body)
	}
	// The gemini target names another family than the section: nothing to pin.
	if got.Targets[1].PinGroups != nil {
		t.Fatalf("wrong family offered pins: %s", r.Body)
	}

	apply := planCall(h.p, `{"action":"apply","kind":"claude-api-key","section":`+section+`,"changes":[{"target":{"provider":"claude","model_id":"absent"},"field":"models","group":0,"value":["chat-mini"]},{"target":{"provider":"claude","model_id":"chat-mini"},"field":"display-name","value":"Chat"}]}`)
	var res struct {
		SectionJSON string `json:"section_json"`
		Diff        []struct {
			Path, Field string
			Old, New    any
		} `json:"diff"`
	}
	// Pinned only in batch order: chat-mini then also sits in the "listed" group.
	if apply.StatusCode != 422 {
		t.Fatalf("display-name on a model listed in two groups must be ambiguous: %d %s", apply.StatusCode, apply.Body)
	}
	apply = planCall(h.p, `{"action":"apply","kind":"claude-api-key","section":`+section+`,"changes":[{"target":{"provider":"claude","model_id":"absent"},"field":"models","group":0,"value":["chat-mini"]}]}`)
	if apply.StatusCode != 200 || json.Unmarshal(apply.Body, &res) != nil {
		t.Fatalf("apply: %d %s", apply.StatusCode, apply.Body)
	}
	if len(res.Diff) != 1 || res.Diff[0].Path != "api-keys.claude[0].models" || res.Diff[0].Field != "models" || res.Diff[0].Old != nil || res.Diff[0].New != float64(1) {
		t.Fatalf("diff: %s", apply.Body)
	}
	if !strings.Contains(res.SectionJSON, `"models":[{"name":"chat-mini"}]`) {
		t.Fatalf("section_json: %s", res.SectionJSON)
	}
	// The keys appear only inside section_json, as they did in the request.
	if strings.Count(string(apply.Body), "PLAN-SENTINEL-KEY") != strings.Count(res.SectionJSON, "PLAN-SENTINEL-KEY") {
		t.Fatalf("key echoed outside section_json: %s", apply.Body)
	}
}
