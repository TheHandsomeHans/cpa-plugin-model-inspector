package configpatch

import (
	"net/url"
	"strings"
)

// LiveRequest describes the upstream models call that the browser sends
// through the core proxy. Header values contain the literal "$TOKEN$" where
// the core substitutes the credential's key; no key is ever part of it.
type LiveRequest struct {
	AuthIndex string            `json:"auth_index"`
	Method    string            `json:"method"`
	URL       string            `json:"url"`
	Header    map[string]string `json:"header"`
	Format    string            `json:"format"` // "openai", "anthropic" or "gemini"
}

var defaultBaseURL = map[Kind]string{
	KindClaude: "https://api.anthropic.com",
	KindGemini: "https://generativelanguage.googleapis.com",
	KindXAI:    "https://api.x.ai/v1",
}

// LiveRequestFor returns the models request for a resolved API-key group, or
// nil when no safe request can be derived. OAuth sections never qualify.
func LiveRequestFor(kind Kind, section any, loc Location) *LiveRequest {
	if kind == KindOAuth || !listShaped(kind) {
		return nil
	}
	groups, ok := section.([]any)
	if !ok || loc.Group < 0 || loc.Group >= len(groups) {
		return nil
	}
	group, ok := groups[loc.Group].(map[string]any)
	if !ok {
		return nil
	}
	authIndex := authIndexOf(group)
	if authIndex == "" {
		return nil
	}
	base := strings.TrimRight(strings.TrimSpace(str(group["base-url"])), "/")
	if base == "" {
		base = defaultBaseURL[kind]
	}
	if !httpURL(base) {
		return nil
	}

	req := &LiveRequest{AuthIndex: authIndex, Method: "GET", Header: map[string]string{}}
	switch kind {
	case KindClaude:
		req.URL, req.Format = base+"/v1/models?limit=1000", "anthropic"
	case KindGemini:
		req.URL, req.Format = base+"/v1beta/models?pageSize=1000", "gemini"
	default:
		req.URL, req.Format = base+"/models", "openai"
	}

	headers, _ := group["headers"].(map[string]any)
	for name, value := range headers {
		if s, ok := value.(string); ok {
			req.Header[name] = s
		}
	}
	switch req.Format {
	case "openai":
		setIfAbsent(req.Header, "Authorization", "Bearer $TOKEN$")
	case "anthropic":
		setIfAbsent(req.Header, "x-api-key", "$TOKEN$")
		setIfAbsent(req.Header, "anthropic-version", "2023-06-01")
	case "gemini":
		setIfAbsent(req.Header, "x-goog-api-key", "$TOKEN$")
	}
	setIfAbsent(req.Header, "User-Agent", "EasyCLIProxyAPI/1.0")
	setIfAbsent(req.Header, "Accept", "application/json")
	return req
}

// authIndexOf returns the first key entry's non-empty auth index. OpenAI
// groups keep their keys under "api-key-entries", API-key families under "keys".
func authIndexOf(group map[string]any) string {
	for _, field := range []string{"api-key-entries", "keys"} {
		entries, _ := group[field].([]any)
		for _, e := range entries {
			entry, ok := e.(map[string]any)
			if !ok {
				continue
			}
			for _, name := range []string{"auth_index", "auth-index"} {
				if s, ok := entry[name].(string); ok && strings.TrimSpace(s) != "" {
					return strings.TrimSpace(s)
				}
			}
		}
	}
	return ""
}

func httpURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}

// setIfAbsent adds a header unless one with the same name exists, ignoring case.
func setIfAbsent(h map[string]string, name, value string) {
	for k := range h {
		if strings.EqualFold(k, name) {
			return
		}
	}
	h[name] = value
}
