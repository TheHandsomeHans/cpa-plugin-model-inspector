package hostplugin

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"testing"
	"time"
)

// TestVisualFixture is opt-in and only serves synthetic data on an OS-selected
// loopback port. It exits on /fixture-done or after a bounded timeout.
func TestVisualFixture(t *testing.T) {
	info := os.Getenv("INSPECTOR_VISUAL_INFO")
	if info == "" {
		t.Skip("visual fixture not requested")
	}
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
	mux.HandleFunc(ResourcePath, func(w http.ResponseWriter, _ *http.Request) {
		r := resourceResponse()
		for key, values := range r.Headers {
			for _, value := range values {
				w.Header().Add(key, value)
			}
		}
		w.WriteHeader(r.StatusCode)
		_, _ = w.Write(r.Body)
	})
	mux.HandleFunc(InventoryPath, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer synthetic-fixture-key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		models := []string{"vendor/model-alpha", "vendor/model-beta"}
		if os.Getenv("INSPECTOR_VISUAL_MANY") == "1" {
			for i := 0; i < 505; i++ {
				models = append(models, fmt.Sprintf("vendor/fixture-model-%03d", i))
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"credentials": []any{
			map[string]any{"credential_id": "fixture-oauth-1", "provider": "example-oauth", "auth_kind": "oauth", "models_state": "known", "models": models},
			map[string]any{"credential_id": "fixture-api-1", "provider": "example-api", "auth_kind": "api_key", "models_state": "known", "models": []string{"vendor/model-alpha"}},
		}})
	})
	mux.HandleFunc(ReferencePath, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer synthetic-fixture-key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var request struct {
			Action string `json:"action"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			http.Error(w, "invalid fixture", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if request.Action == "start" {
			_ = json.NewEncoder(w).Encode(map[string]string{"token": "fixture-job", "state": "running"})
		} else {
			_ = json.NewEncoder(w).Encode(map[string]any{"state": "complete", "result": map[string]any{
				"provider_id": "fixture-provider", "model_id": "fixture-model", "source": map[string]string{"Origin": "https://models.dev/api.json", "RetrievedAt": "2026-01-01T00:00:00Z", "SHA256": "synthetic"},
				"context_limit": map[string]any{"Present": true, "Value": 4096},
			}})
		}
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
