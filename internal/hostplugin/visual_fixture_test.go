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
		map[string]any{"id": "fixture-api-1", "auth_index": "fixture-2", "provider": "example-api", "auth_kind": "api_key", "models": []string{"chat-mini", "budget-model"}},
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
	p.matchOptions = matching.Options{FirstParty: []string{"alpha", "beta"}, ProviderHints: map[string][]string{"example-api": {"alpha"}}, Suffixes: []string{"-thinking"}}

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
	for _, path := range []string{InventoryPath, ReferencePath, MatchesPath} {
		mux.HandleFunc(path, management)
	}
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
