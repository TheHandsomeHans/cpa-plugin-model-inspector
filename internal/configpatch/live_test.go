package configpatch

import (
	"reflect"
	"testing"
)

func liveSection(t *testing.T, raw string) any {
	t.Helper()
	v, err := Decode([]byte(raw))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	return v
}

func TestLiveRequestFor(t *testing.T) {
	tests := []struct {
		name    string
		kind    Kind
		section string
		want    *LiveRequest
	}{
		{
			name:    "openai compatible keeps custom headers and auth",
			kind:    KindOpenAI,
			section: `[{"name":"p","base-url":" https://example.invalid/v1/ ","api-key-entries":[{"api-key":"SECRET","auth-index":"a1"}],"headers":{"user-agent":"custom","Authorization":"Bearer mine","X-Num":3},"models":[]}]`,
			want:    &LiveRequest{AuthIndex: "a1", Method: "GET", URL: "https://example.invalid/v1/models", Format: "openai", Header: map[string]string{"user-agent": "custom", "Authorization": "Bearer mine", "Accept": "application/json"}},
		},
		{
			name:    "openai compatible default auth header and keys field",
			kind:    KindOpenAI,
			section: `[{"name":"p","base-url":"http://example.invalid/v1","keys":[{"auth_index":"b2"}],"models":[]}]`,
			want:    &LiveRequest{AuthIndex: "b2", Method: "GET", URL: "http://example.invalid/v1/models", Format: "openai", Header: map[string]string{"Authorization": "Bearer $TOKEN$", "User-Agent": "EasyCLIProxyAPI/1.0", "Accept": "application/json"}},
		},
		{
			name:    "codex needs base-url",
			kind:    KindCodex,
			section: `[{"keys":[{"auth-index":"c1"}],"models":[]}]`,
			want:    nil,
		},
		{
			name:    "codex with base-url",
			kind:    KindCodex,
			section: `[{"base-url":"https://example.invalid/backend/","keys":[{"auth-index":"c1"}],"models":[]}]`,
			want:    &LiveRequest{AuthIndex: "c1", Method: "GET", URL: "https://example.invalid/backend/models", Format: "openai", Header: map[string]string{"Authorization": "Bearer $TOKEN$", "User-Agent": "EasyCLIProxyAPI/1.0", "Accept": "application/json"}},
		},
		{
			name:    "meta needs base-url",
			kind:    KindMeta,
			section: `[{"keys":[{"auth-index":"m1"}],"models":[]}]`,
			want:    nil,
		},
		{
			name:    "xai default base",
			kind:    KindXAI,
			section: `[{"keys":[{"auth-index":"x1"}],"models":[]}]`,
			want:    &LiveRequest{AuthIndex: "x1", Method: "GET", URL: "https://api.x.ai/v1/models", Format: "openai", Header: map[string]string{"Authorization": "Bearer $TOKEN$", "User-Agent": "EasyCLIProxyAPI/1.0", "Accept": "application/json"}},
		},
		{
			name:    "claude default base",
			kind:    KindClaude,
			section: `[{"keys":[{"auth-index":"k1"}],"headers":{"X-Extra":"1","x-api-key":"keep"},"models":[]}]`,
			want:    &LiveRequest{AuthIndex: "k1", Method: "GET", URL: "https://api.anthropic.com/v1/models?limit=1000", Format: "anthropic", Header: map[string]string{"X-Extra": "1", "x-api-key": "keep", "anthropic-version": "2023-06-01", "User-Agent": "EasyCLIProxyAPI/1.0", "Accept": "application/json"}},
		},
		{
			name:    "claude without auth header in group",
			kind:    KindClaude,
			section: `[{"keys":[{"auth-index":"k1"}],"models":[]}]`,
			want:    &LiveRequest{AuthIndex: "k1", Method: "GET", URL: "https://api.anthropic.com/v1/models?limit=1000", Format: "anthropic", Header: map[string]string{"x-api-key": "$TOKEN$", "anthropic-version": "2023-06-01", "User-Agent": "EasyCLIProxyAPI/1.0", "Accept": "application/json"}},
		},
		{
			name:    "gemini default base",
			kind:    KindGemini,
			section: `[{"keys":[{"auth-index":"g1"}],"models":[]}]`,
			want:    &LiveRequest{AuthIndex: "g1", Method: "GET", URL: "https://generativelanguage.googleapis.com/v1beta/models?pageSize=1000", Format: "gemini", Header: map[string]string{"x-goog-api-key": "$TOKEN$", "User-Agent": "EasyCLIProxyAPI/1.0", "Accept": "application/json"}},
		},
		{
			name:    "no auth index",
			kind:    KindGemini,
			section: `[{"keys":[{"api-key":"SECRET"},{"auth_index":""}],"models":[]}]`,
			want:    nil,
		},
		{
			name:    "non-http scheme",
			kind:    KindClaude,
			section: `[{"base-url":"ftp://example.invalid","keys":[{"auth-index":"k1"}],"models":[]}]`,
			want:    nil,
		},
		{
			name:    "scheme without host",
			kind:    KindOpenAI,
			section: `[{"base-url":"https://","api-key-entries":[{"auth-index":"a1"}],"models":[]}]`,
			want:    nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			section := liveSection(t, tt.section)
			got := LiveRequestFor(tt.kind, section, Location{Kind: tt.kind, Group: 0})
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestLiveRequestForOAuthAndBadLocation(t *testing.T) {
	section := liveSection(t, `{"codex":[{"name":"gpt-x"}]}`)
	if got := LiveRequestFor(KindOAuth, section, Location{Kind: KindOAuth, Channel: "codex", Entry: 0}); got != nil {
		t.Fatalf("oauth: %+v", got)
	}
	groups := liveSection(t, `[{"base-url":"https://example.invalid/v1","api-key-entries":[{"auth-index":"a1"}],"models":[]}]`)
	if got := LiveRequestFor(KindOpenAI, groups, Location{Kind: KindOpenAI, Group: 1}); got != nil {
		t.Fatalf("group out of range: %+v", got)
	}
}
