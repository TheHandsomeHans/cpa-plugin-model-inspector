package hostplugin

import (
	"bytes"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"strings"
	"unicode/utf8"
)

// The live route parses a provider's models response that the browser fetched
// through the core proxy. The upstream body is never echoed or stored; only
// values with a well-typed, present source field are returned.

const maxLiveBody = 8<<20 + 64<<10

const (
	maxLiveString     = 256
	maxLiveTokens     = 100_000_000
	maxLiveList       = 64
	maxLiveModelIDLen = 256
)

type liveRequest struct {
	Format  string `json:"format"`
	ModelID string `json:"model_id"`
	Body    string `json:"body"`
}

func (p *Plugin) liveRequest(req managementRequest) managementResponse {
	media, _, err := mime.ParseMediaType(req.Headers.Get("Content-Type"))
	if err != nil || media != "application/json" || len(req.Body) == 0 || len(req.Body) > maxLiveBody {
		return planError(http.StatusBadRequest, "invalid_request", "JSON body required")
	}
	var r liveRequest
	dec := json.NewDecoder(bytes.NewReader(req.Body))
	dec.DisallowUnknownFields()
	dec.UseNumber()
	if dec.Decode(&r) != nil || dec.Decode(new(any)) != io.EOF {
		return planError(http.StatusBadRequest, "invalid_request", "malformed request")
	}
	if r.Format != "openai" && r.Format != "anthropic" && r.Format != "gemini" {
		return planError(http.StatusBadRequest, "invalid_request", "unknown format")
	}
	if n := utf8.RuneCountInString(r.ModelID); n < 1 || n > maxLiveModelIDLen {
		return planError(http.StatusBadRequest, "invalid_request", "model_id must be 1 to 256 characters")
	}
	root, ok := parseLiveBody(r.Body)
	if !ok {
		return jsonResponse(http.StatusOK, map[string]any{"found": false, "reason": "unreadable response"})
	}
	entries, ok := liveEntries(r.Format, root)
	if !ok {
		return jsonResponse(http.StatusOK, map[string]any{"found": false, "reason": "unreadable response"})
	}
	entry, id := findLiveModel(r.Format, entries, r.ModelID)
	if entry == nil {
		return jsonResponse(http.StatusOK, map[string]any{"found": false})
	}
	return jsonResponse(http.StatusOK, map[string]any{"found": true, "model_id": id, "values": liveValues(r.Format, entry)})
}

// parseLiveBody decodes the upstream JSON with exact numbers and no trailing data.
func parseLiveBody(body string) (any, bool) {
	dec := json.NewDecoder(strings.NewReader(body))
	dec.UseNumber()
	var v any
	if dec.Decode(&v) != nil || dec.Decode(new(any)) != io.EOF {
		return nil, false
	}
	return v, true
}

// liveEntries returns the model list. OpenAI-style responses may also be a
// bare top-level array; every other top-level value must be an object.
func liveEntries(format string, root any) ([]map[string]any, bool) {
	var list []any
	switch v := root.(type) {
	case []any:
		if format != "openai" {
			return nil, false
		}
		list = v
	case map[string]any:
		key := "data"
		if format == "gemini" {
			key = "models"
		}
		list, _ = v[key].([]any)
	default:
		return nil, false
	}
	out := make([]map[string]any, 0, len(list))
	for _, e := range list {
		if m, ok := e.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out, true
}

// findLiveModel returns the entry and its ID. An exact ID match wins; a
// case-insensitive match is used only when it is unique. Gemini names are
// matched exactly as "models/<id>" or by baseModelId.
func findLiveModel(format string, entries []map[string]any, modelID string) (map[string]any, string) {
	if format == "gemini" {
		for _, e := range entries {
			if s, _ := e["name"].(string); s == "models/"+modelID {
				return e, modelID
			}
			if s, _ := e["baseModelId"].(string); s == modelID {
				return e, modelID
			}
		}
		return nil, ""
	}
	for _, e := range entries {
		if s, _ := e["id"].(string); s == modelID {
			return e, s
		}
	}
	var found map[string]any
	count := 0
	for _, e := range entries {
		if s, _ := e["id"].(string); strings.EqualFold(s, modelID) {
			found = e
			count++
		}
	}
	if count != 1 {
		return nil, ""
	}
	id, _ := found["id"].(string)
	return found, id
}

func liveValues(format string, e map[string]any) map[string]any {
	values := map[string]any{}
	switch format {
	case "openai":
		setString(values, "display_name", e, "name")
		top := nestedMap(e, "top_provider")
		setFirstTokens(values, "context_length", e["context_length"], top["context_length"], e["max_context_length"], e["context_window"])
		setFirstTokens(values, "max_output_tokens", e["max_completion_tokens"], top["max_completion_tokens"], e["max_output_tokens"])
		arch := nestedMap(e, "architecture")
		setModalities(values, "input_modalities", arch, "input_modalities")
		setModalities(values, "output_modalities", arch, "output_modalities")
		if params, ok := stringList(e["supported_parameters"]); ok {
			values["supported_parameters"] = params
			if containsAny(params, "reasoning", "include_reasoning") {
				values["reasoning"] = true
			}
		}
	case "anthropic":
		setString(values, "display_name", e, "display_name")
		setFirstTokens(values, "context_length", e["max_input_tokens"])
		setFirstTokens(values, "max_output_tokens", e["max_tokens"])
	case "gemini":
		setString(values, "display_name", e, "displayName")
		setFirstTokens(values, "context_length", e["inputTokenLimit"])
		setFirstTokens(values, "max_output_tokens", e["outputTokenLimit"])
		if b, ok := e["thinking"].(bool); ok {
			values["reasoning"] = b
		}
	}
	return values
}

func nestedMap(e map[string]any, key string) map[string]any {
	m, _ := e[key].(map[string]any)
	return m
}

func setString(values map[string]any, out string, e map[string]any, key string) {
	s, ok := e[key].(string)
	if !ok {
		return
	}
	s = strings.TrimSpace(s)
	if s == "" || len(s) > maxLiveString {
		return
	}
	values[out] = s
}

// setFirstTokens stores the first candidate that is a valid token count.
func setFirstTokens(values map[string]any, out string, candidates ...any) {
	for _, c := range candidates {
		if n, ok := tokenValue(c); ok {
			values[out] = n
			return
		}
	}
}

func tokenValue(v any) (int64, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	i, err := n.Int64()
	if err != nil || i <= 0 || i > maxLiveTokens {
		return 0, false
	}
	return i, true
}

func setModalities(values map[string]any, out string, m map[string]any, key string) {
	list, ok := stringList(m[key])
	if !ok {
		return
	}
	lowered := make([]string, 0, len(list))
	for _, s := range list {
		if s = strings.ToLower(strings.TrimSpace(s)); s != "" {
			lowered = append(lowered, s)
		}
	}
	if len(lowered) > 0 {
		values[out] = lowered
	}
}

// stringList returns the string elements of an array, at most maxLiveList long.
func stringList(v any) ([]string, bool) {
	list, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := []string{}
	for _, e := range list {
		if s, ok := e.(string); ok && len(out) < maxLiveList {
			out = append(out, s)
		}
	}
	return out, true
}

func containsAny(list []string, wants ...string) bool {
	for _, s := range list {
		for _, w := range wants {
			if s == w {
				return true
			}
		}
	}
	return false
}
