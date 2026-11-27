package transport

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestHeadersAndConfiguredProxy(t *testing.T) {
	var calls atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Host != "provider.invalid" || r.Header.Get("Authorization") != "Bearer fixture" || r.Header.Get("User-Agent") != "EasyCLIProxyAPI/1.0" || r.Header.Get("Accept") != "application/json" || r.Header.Get("Proxy-Authorization") != "Basic dXNlcjpwYXNz" {
			t.Error("configured endpoint or headers not preserved")
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		fmt.Fprint(w, `{"data":[]}`)
	}))
	defer proxy.Close()
	got, err := FetchJSON(context.Background(), Config{Endpoint: "http://provider.invalid/v1/models", ProxyURL: strings.Replace(proxy.URL, "http://", "http://user:pass@", 1), Headers: http.Header{"Authorization": {"Bearer fixture"}, "User-Agent": {"EasyCLIProxyAPI/1.0"}}})
	if err != nil || string(got) != `{"data":[]}` || calls.Load() != 1 {
		t.Fatalf("fetch: %s %v", got, err)
	}
}

func TestCrossOriginRedirectDoesNotLeakCredentials(t *testing.T) {
	var calls atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	defer target.Close()
	from := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, http.StatusFound) }))
	defer from.Close()
	_, err := FetchJSON(context.Background(), Config{Endpoint: from.URL, Headers: http.Header{"Authorization": {"Bearer fixture"}}})
	if err == nil || calls.Load() != 0 || strings.Contains(err.Error(), "fixture") {
		t.Fatalf("redirect leaked or unexpectedly succeeded: %v", err)
	}
}

func TestErrorsAreIsolatedAndSanitized(t *testing.T) {
	for _, status := range []int{401, 403, 429, 500} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			var calls atomic.Int32
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.WriteHeader(status)
				fmt.Fprint(w, "secret fixture")
			}))
			defer s.Close()
			_, err := FetchJSON(context.Background(), Config{Endpoint: s.URL})
			var e *StatusError
			if !errors.As(err, &e) || e.Status != status || calls.Load() != 1 || strings.Contains(err.Error(), "secret") {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
	for _, tc := range []struct{ contentType, body string }{{"text/html", "<html>blocked</html>"}, {"application/json", "{"}, {"application/json", strings.Repeat("x", maxResponse+1)}} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", tc.contentType)
			fmt.Fprint(w, tc.body)
		}))
		_, err := FetchJSON(context.Background(), Config{Endpoint: s.URL})
		s.Close()
		if err == nil {
			t.Fatal("invalid response accepted")
		}
	}
}

func TestCancellationAndInvalidURLs(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := FetchJSON(ctx, Config{Endpoint: "http://example.invalid", Timeout: time.Second})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation: %v", err)
	}
	for _, endpoint := range []string{"file:///tmp/a", "http://user:secret@example.com", "https://example.com/#fragment"} {
		_, err := FetchJSON(context.Background(), Config{Endpoint: endpoint})
		if err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatalf("invalid URL accepted or leaked: %v", err)
		}
	}
}
