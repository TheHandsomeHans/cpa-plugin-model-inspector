package hostplugin

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

const liveSentinel = "LIVE-SENTINEL-UPSTREAM-FIELD"

// The route is stateless, so a bare plugin is enough.
func liveCall(raw []byte) managementResponse {
	return (&Plugin{}).liveRequest(managementRequest{Method: "POST", Path: LivePath, Headers: http.Header{"Content-Type": {"application/json"}}, Body: raw})
}

func liveBody(t *testing.T, format, modelID, upstream string) []byte {
	t.Helper()
	raw, err := json.Marshal(map[string]string{"format": format, "model_id": modelID, "body": upstream})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

type liveResult struct {
	Found   bool           `json:"found"`
	Reason  string         `json:"reason"`
	ModelID string         `json:"model_id"`
	Values  map[string]any `json:"values"`
}

func decodeLive(t *testing.T, r managementResponse) liveResult {
	t.Helper()
	if r.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", r.StatusCode, r.Body)
	}
	var got liveResult
	if err := json.Unmarshal(r.Body, &got); err != nil {
		t.Fatalf("decode: %v %s", err, r.Body)
	}
	return got
}

const openRouterSample = `{"data":[
 {"id":"other/model","name":"Other","context_length":1000},
 {"id":"openai/gpt-x","name":"OpenAI: GPT X","created":1700000000,"context_length":128000,
  "architecture":{"modality":"text+image->text","input_modalities":["Text","image"],"output_modalities":["text"],"tokenizer":"GPT"},
  "top_provider":{"context_length":100000,"max_completion_tokens":16384,"is_moderated":false},
  "supported_parameters":["max_tokens","reasoning","include_reasoning","temperature"],
  "pricing":{"prompt":"0.000001"},
  "note":"` + liveSentinel + `"}]}`

func TestLiveOpenAIFormat(t *testing.T) {
	r := liveCall(liveBody(t, "openai", "openai/gpt-x", openRouterSample))
	got := decodeLive(t, r)
	if !got.Found || got.ModelID != "openai/gpt-x" {
		t.Fatalf("not found: %s", r.Body)
	}
	want := map[string]any{
		"display_name":         "OpenAI: GPT X",
		"context_length":       float64(128000),
		"max_output_tokens":    float64(16384),
		"input_modalities":     []any{"text", "image"},
		"output_modalities":    []any{"text"},
		"reasoning":            true,
		"supported_parameters": []any{"max_tokens", "reasoning", "include_reasoning", "temperature"},
	}
	if len(got.Values) != len(want) {
		t.Fatalf("values: %v", got.Values)
	}
	for k, v := range want {
		a, _ := json.Marshal(got.Values[k])
		b, _ := json.Marshal(v)
		if string(a) != string(b) {
			t.Fatalf("%s: got %s want %s", k, a, b)
		}
	}
	if strings.Contains(string(r.Body), liveSentinel) || r.Headers.Get("Cache-Control") != "no-store" {
		t.Fatalf("upstream leaked or not no-store: %s", r.Body)
	}
}

func TestLiveOpenAIArrayAndFallbacks(t *testing.T) {
	upstream := `[{"id":"Mixed/Case-Model","context_window":4096,"max_output_tokens":512,"supported_parameters":["temperature"],"architecture":{"input_modalities":[]}}]`
	got := decodeLive(t, liveCall(liveBody(t, "openai", "mixed/case-model", upstream)))
	if !got.Found || got.ModelID != "Mixed/Case-Model" {
		t.Fatalf("case-insensitive fallback: %+v", got)
	}
	if got.Values["context_length"] != float64(4096) || got.Values["max_output_tokens"] != float64(512) {
		t.Fatalf("fallback fields: %+v", got.Values)
	}
	if _, ok := got.Values["reasoning"]; ok {
		t.Fatalf("reasoning invented: %+v", got.Values)
	}
	if _, ok := got.Values["input_modalities"]; ok {
		t.Fatalf("empty modalities emitted: %+v", got.Values)
	}
}

func TestLiveOpenAIAmbiguousCaseIsNotFound(t *testing.T) {
	upstream := `{"data":[{"id":"Model-A"},{"id":"model-a"}]}`
	if got := decodeLive(t, liveCall(liveBody(t, "openai", "MODEL-A", upstream))); got.Found {
		t.Fatalf("ambiguous match accepted: %+v", got)
	}
}

func TestLiveAnthropicFormat(t *testing.T) {
	upstream := `{"data":[{"type":"model","id":"claude-sonnet-x","display_name":"Claude Sonnet X","created_at":"2025-01-01T00:00:00Z","max_input_tokens":200000,"max_tokens":64000,"capabilities":{"` + liveSentinel + `":true}}],"has_more":false,"first_id":"claude-sonnet-x"}`
	r := liveCall(liveBody(t, "anthropic", "claude-sonnet-x", upstream))
	got := decodeLive(t, r)
	if !got.Found || got.ModelID != "claude-sonnet-x" {
		t.Fatalf("not found: %s", r.Body)
	}
	if got.Values["display_name"] != "Claude Sonnet X" || got.Values["context_length"] != float64(200000) || got.Values["max_output_tokens"] != float64(64000) || len(got.Values) != 3 {
		t.Fatalf("values: %+v", got.Values)
	}
	if strings.Contains(string(r.Body), liveSentinel) {
		t.Fatalf("upstream field echoed: %s", r.Body)
	}
}

func TestLiveGeminiFormat(t *testing.T) {
	upstream := `{"models":[{"name":"models/gemini-x","baseModelId":"gemini-x","version":"001","displayName":"Gemini X","description":"` + liveSentinel + `","inputTokenLimit":1048576,"outputTokenLimit":65536,"thinking":true,"supportedGenerationMethods":["generateContent"]}],"nextPageToken":""}`
	r := liveCall(liveBody(t, "gemini", "gemini-x", upstream))
	got := decodeLive(t, r)
	if !got.Found || got.ModelID != "gemini-x" {
		t.Fatalf("not found: %s", r.Body)
	}
	if got.Values["display_name"] != "Gemini X" || got.Values["context_length"] != float64(1048576) || got.Values["max_output_tokens"] != float64(65536) || got.Values["reasoning"] != true || len(got.Values) != 4 {
		t.Fatalf("values: %+v", got.Values)
	}
	if strings.Contains(string(r.Body), liveSentinel) {
		t.Fatalf("upstream field echoed: %s", r.Body)
	}
	byBase := decodeLive(t, liveCall(liveBody(t, "gemini", "gemini-x", `{"models":[{"name":"models/other","baseModelId":"gemini-x"}]}`)))
	if !byBase.Found {
		t.Fatalf("baseModelId not matched")
	}
}

func TestLiveTypedValuesAreNotInvented(t *testing.T) {
	upstream := `{"data":[{"id":"m","display_name":"  ","max_input_tokens":"200000","max_tokens":-1}]}`
	got := decodeLive(t, liveCall(liveBody(t, "anthropic", "m", upstream)))
	if !got.Found || len(got.Values) != 0 {
		t.Fatalf("untyped values emitted: %+v", got)
	}
}

func TestLiveNotFound(t *testing.T) {
	got := decodeLive(t, liveCall(liveBody(t, "gemini", "absent", `{"models":[{"name":"models/other"}]}`)))
	if got.Found || got.Reason != "" || got.Values != nil {
		t.Fatalf("not found: %+v", got)
	}
}

func TestLiveMalformedUpstream(t *testing.T) {
	for _, upstream := range []string{`{"data":`, `"just a string"`, `null`, `{"data":[]} trailing`} {
		r := liveCall(liveBody(t, "openai", "m", upstream))
		got := decodeLive(t, r)
		if got.Found || got.Reason != "unreadable response" {
			t.Fatalf("%q: %s", upstream, r.Body)
		}
	}
	// A bare array is only a model list for the OpenAI format.
	if got := decodeLive(t, liveCall(liveBody(t, "anthropic", "m", `[{"id":"m"}]`))); got.Reason != "unreadable response" {
		t.Fatalf("anthropic array: %+v", got)
	}
}

func TestLiveInvalidRequests(t *testing.T) {
	cases := map[string][]byte{
		"unknown field":  []byte(`{"format":"openai","model_id":"m","body":"{}","extra":1}`),
		"unknown format": []byte(`{"format":"cohere","model_id":"m","body":"{}"}`),
		"empty model id": []byte(`{"format":"openai","model_id":"","body":"{}"}`),
		"malformed":      []byte(`{"format":`),
		"trailing data":  []byte(`{"format":"openai","model_id":"m","body":"{}"} {}`),
	}
	for name, raw := range cases {
		r := liveCall(raw)
		if r.StatusCode != http.StatusBadRequest || !strings.Contains(string(r.Body), `"error":"invalid_request"`) {
			t.Fatalf("%s: %d %s", name, r.StatusCode, r.Body)
		}
	}
	r := (&Plugin{}).liveRequest(managementRequest{Method: "POST", Path: LivePath, Headers: http.Header{"Content-Type": {"text/plain"}}, Body: []byte(`{}`)})
	if r.StatusCode != http.StatusBadRequest {
		t.Fatalf("content type: %d", r.StatusCode)
	}
}

func TestLiveOversizedRequest(t *testing.T) {
	raw := bytes.Repeat([]byte("a"), maxLiveBody+1)
	r := liveCall(raw)
	if r.StatusCode != http.StatusBadRequest || strings.Contains(string(r.Body), "aaaa") {
		t.Fatalf("oversized: %d", r.StatusCode)
	}
}
