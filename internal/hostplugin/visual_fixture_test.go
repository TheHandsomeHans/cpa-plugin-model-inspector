package hostplugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"cpa-model-inspector/internal/matching"
	"cpa-model-inspector/internal/reference"
)

// TestVisualFixture is opt-in and only serves synthetic data on an OS-selected
// loopback port. Management routes run through the real plugin code with
// synthetic host callbacks and the synthetic models.dev fixture; nothing is
// downloaded. It exits on /fixture-done or after a bounded timeout.
func TestVisualFixture(t *testing.T) {
	info := os.Getenv("INSPECTOR_VISUAL_INFO")
	if info == "" {
		t.Skip("visual fixture not requested")
	}
	models := []string{"chat-mini", "shared-id", "shared-id-thinking", "vendor/model-alpha", "fixture/budget-model"}
	if os.Getenv("INSPECTOR_VISUAL_MANY") == "1" {
		for i := 0; i < 505; i++ {
			models = append(models, fmt.Sprintf("vendor/fixture-model-%03d", i))
		}
	}
	hostModels, _ := json.Marshal(map[string]any{"credentials": []any{
		map[string]any{"id": "fixture-oauth-1", "auth_index": "fixture-1", "provider": "example-oauth", "auth_kind": "oauth", "models": models},
		map[string]any{"id": "fixture-api-1", "auth_index": "fixture-2", "provider": "openai-compatible-example", "auth_kind": "api_key", "models": []string{"chat-mini", "budget-model", "my-chat"}},
		map[string]any{"id": "fixture-oauth-2", "auth_index": "fixture-3", "provider": "claude", "auth_kind": "oauth", "models": []string{"chat-mini", "my-alias"}},
		map[string]any{"id": "fixture-api-2", "auth_index": "fixture-4", "provider": "claude", "auth_kind": "api_key", "models": []string{"chat-mini", "budget-model", "opus-z"}},
	}})
	p, err := New(func(method string, _ []byte) (json.RawMessage, error) {
		switch method {
		case "host.auth.models":
			return hostModels, nil
		case "host.auth.list":
			return json.RawMessage(`{"files":[]}`), nil
		}
		return nil, errors.New("unexpected callback")
	})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Shutdown()
	catalog := fixture(t)
	p.references.fetchDoc = func(ctx context.Context) (*reference.Document, error) {
		select { // Simulate a short download so the status polling is visible.
		case <-time.After(1500 * time.Millisecond):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return reference.Parse(bytes.NewReader(catalog), reference.ParseOptions{RetrievedAt: time.Now().UTC()})
	}
	p.matchOptions = matching.Options{FirstParty: []string{"alpha", "beta"}, ProviderHints: map[string][]string{"openai-compatible-example": {"alpha"}}, Suffixes: []string{"-thinking"}}

	// Simulated core config API: sections with ETag, PUT only with matching If-Match.
	var cfgMu sync.Mutex
	sections := map[string][]byte{
		"api-keys/openai-compatibility": []byte(`[{"name":"example","base-url":"https://provider.invalid/v1","api-key-entries":[{"api-key":"synthetic-visual-key","auth_index":"fx-openai"}],"models":[{"name":"chat-mini","display-name":"Old Name"},{"name":"budget-model"},{"name":"chat-mini","alias":"my-chat"}]}]`),
		"oauth/model-alias":             []byte(`{"claude":[{"name":"chat-mini","alias":"my-alias","fork":true}]}`),
		"api-keys/claude":               []byte(`[{"name":"anthropic","keys":[{"api-key":"synthetic-visual-claude-key","auth_index":"fx-claude"}],"models":[{"name":"chat-mini","thinking":{"min":1024,"max":32000,"dynamic-allowed":true}},{"name":"budget-model","display-name":"Budget"}]},{"name":"default-group","keys":[{"api-key":"synthetic-visual-claude-key-2","auth_index":"fx-claude2"}]}]`),
	}
	configYAML := []byte("api-keys:\n  openai-compatibility:\n    - name: example\n      api-key-entries:\n        - api-key: synthetic-visual-key\nrouting:\n  strategy: round-robin\n")
	revision := 1
	etag := func() string { return fmt.Sprintf("\"fixture-rev-%d\"", revision) }

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	done := make(chan struct{}, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("/fixture", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<script>localStorage.setItem('cli-proxy-auth',JSON.stringify({state:{managementKey:'synthetic-fixture-key'}}));location.replace('/v0/resource/plugins/model-inspector/index');</script>`)
	})
	// Like the web UI: same-origin iframe, no key handed over.
	mux.HandleFunc("/fixture-frame", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<!doctype html><title>Frame host</title><script>localStorage.removeItem('cli-proxy-auth')</script><iframe id="plugin" src="/v0/resource/plugins/model-inspector/index" style="width:100%;height:90vh"></iframe>`)
	})
	write := func(w http.ResponseWriter, r managementResponse) {
		for key, values := range r.Headers {
			for _, value := range values {
				w.Header().Add(key, value)
			}
		}
		w.WriteHeader(r.StatusCode)
		_, _ = w.Write(r.Body)
	}
	mux.HandleFunc(ResourcePath, func(w http.ResponseWriter, _ *http.Request) { write(w, resourceResponse()) })
	// Stand-in for the core's management router: authenticate, then delegate.
	management := func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer synthetic-fixture-key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		body, _ := io.ReadAll(io.LimitReader(r.Body, 8192))
		raw, _ := json.Marshal(managementRequest{Method: r.Method, Path: r.URL.Path, HostCallbackID: "fixture", Headers: r.Header, Body: body})
		var e struct {
			OK     bool
			Result managementResponse
		}
		if json.Unmarshal(p.Handle("management.handle", raw), &e) != nil || !e.OK {
			http.Error(w, "plugin error", http.StatusBadGateway)
			return
		}
		write(w, e.Result)
	}
	for _, path := range []string{InventoryPath, ReferencePath, MatchesPath, PlanPath, LivePath} {
		mux.HandleFunc(path, management)
	}
	mux.HandleFunc("/v8/management/plugins", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"plugins_enabled":true,"plugins":[{"id":"model-inspector","enabled":true,"registered":true}]}`)
	})
	mux.HandleFunc("/v8/management/routing/model-definitions/", func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/claude") {
			http.Error(w, `{"error":"unknown channel"}`, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"channel":"claude","models":[{"id":"chat-mini","display_name":"Chat Mini (core)","context_length":150000,"max_completion_tokens":32000,"supportedInputModalities":["TEXT","IMAGE"],"thinking":{"levels":["low","medium","high"]}},{"id":"budget-model","display_name":"Budget (core)","context_length":200000,"max_completion_tokens":64000,"thinking":{"min":1024,"max":64000,"zero_allowed":true}},{"id":"opus-z","display_name":"Opus Z (core)","context_length":400000,"max_completion_tokens":64000,"thinking":{"min":1024,"max":64000}}]}`)
	})
	// Stand-in for the core's api-call proxy: answers models lists for the fixture credentials only.
	mux.HandleFunc("/v8/management/requests/api-call", func(w http.ResponseWriter, r *http.Request) {
		var call struct {
			AuthIndex string            `json:"auth_index"`
			URL       string            `json:"url"`
			Header    map[string]string `json:"header"`
		}
		if r.Header.Get("Authorization") != "Bearer synthetic-fixture-key" || json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&call) != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		body := `{"error":"unknown"}`
		switch call.AuthIndex {
		case "fx-openai":
			body = `{"data":[{"id":"chat-mini","name":"Chat Mini (provider)","context_length":262144,"top_provider":{"max_completion_tokens":65536},"architecture":{"input_modalities":["text","image","file"],"output_modalities":["text"]},"supported_parameters":["reasoning","tools"]}]}`
		case "fx-claude":
			body = `{"data":[{"id":"chat-mini","display_name":"Chat Mini (Anthropic)","max_input_tokens":500000,"max_tokens":128000}]}`
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"status_code": 200, "header": map[string][]string{}, "body": body})
	})
	mux.HandleFunc("/v8/management/config.yaml", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer synthetic-fixture-key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		cfgMu.Lock()
		defer cfgMu.Unlock()
		switch r.Method {
		case http.MethodGet:
			w.Header().Set("ETag", etag())
			w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
			_, _ = w.Write(configYAML)
		case http.MethodPut:
			if r.Header.Get("If-Match") != etag() {
				http.Error(w, `{"error":"precondition_failed"}`, http.StatusPreconditionFailed)
				return
			}
			body, _ := io.ReadAll(io.LimitReader(r.Body, 8<<20))
			if !bytes.Contains(body, []byte(":")) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnprocessableEntity)
				fmt.Fprint(w, `{"error":"invalid_config","message":"yaml: not a mapping"}`)
				return
			}
			configYAML = body
			revision++
			w.Header().Set("ETag", etag())
			fmt.Fprint(w, `{"status":"ok"}`)
		default:
			http.Error(w, "unsupported", http.StatusMethodNotAllowed)
		}
	})
	mux.HandleFunc("/v8/management/config/", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer synthetic-fixture-key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		path := strings.TrimPrefix(r.URL.Path, "/v8/management/config/")
		cfgMu.Lock()
		defer cfgMu.Unlock()
		w.Header().Set("Cache-Control", "no-store")
		switch {
		case r.Method == http.MethodGet && path == "config-version":
			w.Header().Set("ETag", etag())
			fmt.Fprint(w, "8")
		case r.Method == http.MethodGet:
			body, ok := sections[path]
			if !ok {
				http.Error(w, `{"error":"not_found"}`, http.StatusNotFound)
				return
			}
			w.Header().Set("ETag", etag())
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(body)
		case r.Method == http.MethodPut && (strings.HasPrefix(path, "api-keys/") || path == "oauth/settings"):
			if r.Header.Get("If-Match") != etag() {
				w.Header().Set("ETag", etag())
				http.Error(w, `{"error":"precondition_failed"}`, http.StatusPreconditionFailed)
				return
			}
			body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
			if !json.Valid(body) {
				http.Error(w, `{"error":"invalid_json"}`, http.StatusBadRequest)
				return
			}
			sections[path] = body
			revision++
			w.Header().Set("ETag", etag())
			fmt.Fprint(w, `{"status":"ok"}`)
		default:
			http.Error(w, "unsupported", http.StatusMethodNotAllowed)
		}
	})
	// Simulates another writer changing the file (the next PUT gets 412).
	mux.HandleFunc("/fixture-bump", func(w http.ResponseWriter, _ *http.Request) {
		cfgMu.Lock()
		revision++
		cfgMu.Unlock()
		fmt.Fprint(w, "Config revision bumped.")
	})
	mux.HandleFunc("/fixture-done", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "Fixture finished.")
		select {
		case done <- struct{}{}:
		default:
		}
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	defer srv.Close()
	go func() { _ = srv.Serve(listener) }()
	f, err := os.OpenFile(info, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = fmt.Fprint(f, "http://"+listener.Addr().String()+"/fixture"); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Minute):
		t.Fatal("visual fixture timed out")
	}
}
