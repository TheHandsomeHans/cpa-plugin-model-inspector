package hostplugin

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"cpa-model-inspector/internal/reference"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func fakeResponse(code int, body io.Reader, headers http.Header) *http.Response {
	if headers == nil {
		headers = make(http.Header)
	}
	return &http.Response{StatusCode: code, Header: headers, Body: io.NopCloser(body), ContentLength: -1}
}
func fixture(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("../reference/testdata/api_fixture.json")
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func TestReferenceFixtureAndExactMatching(t *testing.T) {
	b := fixture(t)
	client := referenceClient(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || r.URL.String() != reference.DefaultOrigin || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("Referer") != "" || r.URL.RawQuery != "" {
			t.Errorf("unexpected outgoing request: %+v", r)
		}
		return fakeResponse(200, bytes.NewReader(b), nil), nil
	}))
	got, err := fetchReferenceWithClient(context.Background(), "alpha", "chat-mini", client)
	if err != nil {
		t.Fatal(err)
	}
	if got.Source.Origin != reference.DefaultOrigin || got.Source.RetrievedAt.IsZero() || len(got.Source.SHA256) != 64 || got.Source.Bytes != len(b) {
		t.Fatalf("source: %+v", got.Source)
	}
	if !got.ContextLimit.Present || got.ContextLimit.Value != 200000 || got.InputLimit.Value != 180000 || got.OutputLimit.Value != 8192 || !got.StructuredOutput.Present || got.StructuredOutput.Value || !got.InputModalities.Present || len(got.InputModalities.Value) != 2 || !got.ReasoningOptions.Present || got.ReasoningOptions.Value[0].Kind != "effort" {
		t.Fatalf("fields: %+v", got)
	}
	for _, pair := range [][2]string{{"ALPHA", "chat-mini"}, {"alpha", "CHAT-MINI"}, {"alpha", "vendor/chat-mini"}, {"beta", "chat-mini"}, {" alpha", "chat-mini"}} {
		_, err := fetchReferenceWithClient(context.Background(), pair[0], pair[1], client)
		if !errors.Is(err, reference.ErrNotFound) {
			t.Fatalf("%v: %v", pair, err)
		}
	}
	alpha, err := fetchReferenceWithClient(context.Background(), "alpha", "shared-id", client)
	if err != nil {
		t.Fatal(err)
	}
	beta, err := fetchReferenceWithClient(context.Background(), "beta", "shared-id", client)
	if err != nil {
		t.Fatal(err)
	}
	if alpha.ContextLimit.Value != 32000 || beta.ContextLimit.Value != 200000 || alpha.InputLimit.Present || !alpha.Reasoning.Present || alpha.Reasoning.Value || !beta.Reasoning.Value {
		t.Fatal("provider binding or optional values lost")
	}
	zero, err := fetchReferenceWithClient(context.Background(), "alpha", "zero-limit", client)
	if err != nil || !zero.ContextLimit.Present || zero.ContextLimit.Value != 0 {
		t.Fatalf("zero: %+v %v", zero, err)
	}
}

func TestReferenceRedirectAndLimits(t *testing.T) {
	for _, location := range []string{"https://attacker.invalid/path", "http://models.dev/api.json", "https://user:pass@models.dev/api.json", "https://models.dev/api.json?secret=1", "https://models.dev:444/api.json"} {
		t.Run(location, func(t *testing.T) {
			calls := 0
			client := referenceClient(roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				return fakeResponse(302, strings.NewReader(""), http.Header{"Location": {location}}), nil
			}))
			_, err := fetchReferenceWithClient(context.Background(), "alpha", "chat-mini", client)
			if err == nil || calls != 1 {
				t.Fatalf("redirect followed: calls=%d err=%v", calls, err)
			}
		})
	}
	calls := 0
	client := referenceClient(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if calls == 1 {
			return fakeResponse(302, strings.NewReader(""), http.Header{"Location": {"https://models.dev/next"}}), nil
		}
		return fakeResponse(200, bytes.NewReader(fixture(t)), nil), nil
	}))
	if _, err := fetchReferenceWithClient(context.Background(), "alpha", "chat-mini", client); err != nil || calls != 2 {
		t.Fatalf("same origin: %d %v", calls, err)
	}
	client = referenceClient(roundTripFunc(func(*http.Request) (*http.Response, error) {
		return fakeResponse(200, io.LimitReader(zeroReader{}, reference.DefaultMaxBytes+1), nil), nil
	}))
	if _, err := fetchReferenceWithClient(context.Background(), "alpha", "chat-mini", client); !errors.Is(err, reference.ErrTooLarge) {
		t.Fatalf("size: %v", err)
	}
	client = referenceClient(roundTripFunc(func(*http.Request) (*http.Response, error) {
		return fakeResponse(200, strings.NewReader(`{"x":1,"x":2}`), nil), nil
	}))
	if _, err := fetchReferenceWithClient(context.Background(), "alpha", "chat-mini", client); err == nil {
		t.Fatal("ambiguous document accepted")
	}
}

func TestReferenceDisplayLimits(t *testing.T) {
	m := reference.Model{InputModalities: reference.Optional[[]string]{Present: true, Value: []string{strings.Repeat("x", 257)}}}
	if safeReferenceModel(m) {
		t.Fatal("oversized field accepted")
	}
	m.InputModalities.Value = []string{"text"}
	m.ReasoningOptions = reference.Optional[[]reference.ReasoningOption]{Present: true, Value: make([]reference.ReasoningOption, 33)}
	if safeReferenceModel(m) {
		t.Fatal("oversized options accepted")
	}
	m.ReasoningOptions.Value = nil
	if !safeReferenceModel(m) {
		t.Fatal("small fields rejected")
	}
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) { clear(p); return len(p), nil }

func referenceCall(p *Plugin, body string, contentType string) managementResponse {
	raw, _ := json.Marshal(managementRequest{Method: "POST", Path: ReferencePath, Headers: http.Header{"Content-Type": {contentType}}, Body: []byte(body)})
	var e struct{ Result managementResponse }
	_ = json.Unmarshal(p.Handle("management.handle", raw), &e)
	return e.Result
}
func newReferenceTestPlugin(t *testing.T) *Plugin {
	t.Helper()
	p, err := New(func(string, []byte) (json.RawMessage, error) { return nil, errors.New("must not call host") })
	if err != nil {
		t.Fatal(err)
	}
	return p
}
func startReference(t *testing.T, p *Plugin) string {
	t.Helper()
	r := referenceCall(p, `{"action":"start","provider_id":"alpha","model_id":"chat-mini"}`, "application/json")
	if r.StatusCode != 202 {
		t.Fatalf("start: %d %s", r.StatusCode, r.Body)
	}
	var b struct{ Token string }
	if json.Unmarshal(r.Body, &b) != nil || b.Token == "" {
		t.Fatal(string(r.Body))
	}
	return b.Token
}
func TestReferenceParallelCancelAndShutdown(t *testing.T) {
	p := newReferenceTestPlugin(t)
	entered, stopped := make(chan struct{}), make(chan struct{})
	p.references.fetch = func(ctx context.Context, _, _ string) (referenceResult, error) {
		close(entered)
		<-ctx.Done()
		close(stopped)
		return referenceResult{}, ctx.Err()
	}
	token := startReference(t, p)
	<-entered
	if r := referenceCall(p, `{"action":"start","provider_id":"beta","model_id":"shared-id"}`, "application/json"); r.StatusCode != 409 {
		t.Fatalf("parallel: %d", r.StatusCode)
	}
	if r := referenceCall(p, `{"action":"cancel","token":"wrong"}`, "application/json"); r.StatusCode != 404 {
		t.Fatal(r.StatusCode)
	}
	if r := referenceCall(p, `{"action":"cancel","token":"`+token+`"}`, "application/json"); r.StatusCode != 200 {
		t.Fatal(r.StatusCode)
	}
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("cancel did not reach worker")
	}
	done := make(chan struct{})
	go func() { p.Shutdown(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("shutdown did not join cancelled worker")
	}
	if invoke(t, p, "management.handle", nil).OK {
		t.Fatal("stopped plugin accepted call")
	}
}
func TestReferenceConcurrentStartsAndQuiesce(t *testing.T) {
	p := newReferenceTestPlugin(t)
	entered, stopped := make(chan struct{}), make(chan struct{})
	p.references.fetch = func(ctx context.Context, _, _ string) (referenceResult, error) {
		close(entered)
		<-ctx.Done()
		close(stopped)
		return referenceResult{}, ctx.Err()
	}
	const count = 24
	results := make(chan int, count)
	for i := 0; i < count; i++ {
		go func() {
			results <- referenceCall(p, `{"action":"start","provider_id":"alpha","model_id":"chat-mini"}`, "application/json").StatusCode
		}()
	}
	accepted := 0
	for i := 0; i < count; i++ {
		code := <-results
		if code == 202 {
			accepted++
		} else if code != 409 {
			t.Fatalf("unexpected status %d", code)
		}
	}
	if accepted != 1 {
		t.Fatalf("accepted %d jobs", accepted)
	}
	<-entered
	done := make(chan struct{})
	go func() { p.Handle("plugin.quiesce", nil); close(done) }()
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("quiesce did not cancel")
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("quiesce did not join")
	}
	p.Shutdown()
}

func TestReferenceShutdownCancelsBeforeCallbackCompletes(t *testing.T) {
	callbackEntered, callbackRelease := make(chan struct{}), make(chan struct{})
	p, _ := New(func(string, []byte) (json.RawMessage, error) {
		close(callbackEntered)
		<-callbackRelease
		return nil, errors.New("failed")
	})
	entered, stopped := make(chan struct{}), make(chan struct{})
	p.references.fetch = func(ctx context.Context, _, _ string) (referenceResult, error) {
		close(entered)
		<-ctx.Done()
		close(stopped)
		return referenceResult{}, ctx.Err()
	}
	startReference(t, p)
	<-entered
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		p.Handle("management.handle", []byte(`{"Method":"GET","Path":"/v0/management/model-inspector/inventory"}`))
	}()
	<-callbackEntered
	done := make(chan struct{})
	go func() { p.Shutdown(); close(done) }()
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("network not cancelled while host callback runs")
	}
	select {
	case <-done:
		t.Fatal("native callback not awaited")
	default:
	}
	close(callbackRelease)
	wg.Wait()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("shutdown did not finish")
	}
}
func TestReferenceCompletedJobAndQuiesce(t *testing.T) {
	p := newReferenceTestPlugin(t)
	data := fixture(t)
	p.references.fetch = func(ctx context.Context, provider, model string) (referenceResult, error) {
		return fetchReferenceWithClient(ctx, provider, model, referenceClient(roundTripFunc(func(*http.Request) (*http.Response, error) {
			return fakeResponse(200, bytes.NewReader(data), nil), nil
		})))
	}
	token := startReference(t, p)
	p.references.mu.Lock()
	done := p.references.job.done
	p.references.mu.Unlock()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("job did not complete")
	}
	r := referenceCall(p, `{"action":"status","token":"`+token+`"}`, "application/json")
	if r.StatusCode != 200 || !strings.Contains(string(r.Body), `"state":"complete"`) || !strings.Contains(string(r.Body), `"Value":180000`) || strings.Contains(string(r.Body), token) {
		t.Fatalf("status: %d %s", r.StatusCode, r.Body)
	}
	if !invoke(t, p, "plugin.quiesce", nil).OK {
		t.Fatal("quiesce failed")
	}
	if invoke(t, p, "plugin.register", nil).OK {
		t.Fatal("quiesced plugin accepted call")
	}
	p.Shutdown()
}

func TestReferenceTLSLoopback(t *testing.T) {
	data := fixture(t)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "models.dev" || r.URL.Path != "/api.json" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Errorf("unexpected request: %s %s %v", r.Host, r.URL.Path, r.Header)
		}
		_, _ = w.Write(data)
	}))
	defer server.Close()
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	tlsDialer := &tls.Dialer{Config: &tls.Config{RootCAs: roots, ServerName: "127.0.0.1", MinVersion: tls.VersionTLS12}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d := &referenceDialer{ctx: ctx, dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return tlsDialer.DialContext(ctx, network, server.Listener.Addr().String())
	}}
	transport := &http.Transport{Proxy: nil, DialTLSContext: d.DialTLSContext, DisableKeepAlives: true}
	defer func() { cancel(); transport.CloseIdleConnections(); d.closeAndWait() }()
	got, err := fetchReferenceWithClient(ctx, "alpha", "chat-mini", referenceClient(transport))
	if err != nil || got.ContextLimit.Value != 200000 {
		t.Fatalf("TLS fixture: %+v %v", got, err)
	}
}

func TestReferenceDialerCancellationAndJoin(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	entered, cancelled, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	d := &referenceDialer{ctx: ctx, dial: func(ctx context.Context, network, address string) (net.Conn, error) {
		close(entered)
		<-ctx.Done()
		close(cancelled)
		<-release
		return nil, ctx.Err()
	}}
	if _, err := d.DialTLSContext(context.Background(), "tcp", "attacker.invalid:443"); err == nil {
		t.Fatal("foreign target accepted")
	}
	dialDone := make(chan struct{})
	go func() { defer close(dialDone); _, _ = d.DialTLSContext(context.Background(), "tcp", "models.dev:443") }()
	<-entered
	cancel()
	select {
	case <-cancelled:
	case <-time.After(time.Second):
		t.Fatal("job cancellation did not reach detached dial")
	}
	joined := make(chan struct{})
	go func() { d.closeAndWait(); close(joined) }()
	select {
	case <-joined:
		t.Fatal("dial was not joined")
	default:
	}
	close(release)
	select {
	case <-joined:
	case <-time.After(time.Second):
		t.Fatal("dial join did not finish")
	}
	<-dialDone
	if _, err := d.DialTLSContext(context.Background(), "tcp", "models.dev:443"); err == nil {
		t.Fatal("late dial accepted")
	}
}

func TestReferenceNetworkContextCancellation(t *testing.T) {
	client := referenceClient(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err := fetchReferenceWithClient(ctx, "alpha", "chat-mini", client)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout: %v", err)
	}
}

type cancellingBody struct {
	ctx     context.Context
	entered chan struct{}
	closed  chan struct{}
}

func (b *cancellingBody) Read([]byte) (int, error) {
	close(b.entered)
	<-b.ctx.Done()
	return 0, b.ctx.Err()
}
func (b *cancellingBody) Close() error { close(b.closed); return nil }

func TestReferenceShutdownDuringResponseRead(t *testing.T) {
	p := newReferenceTestPlugin(t)
	entered, closed := make(chan struct{}), make(chan struct{})
	p.references.fetch = func(ctx context.Context, provider, model string) (referenceResult, error) {
		client := referenceClient(roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Header: make(http.Header), ContentLength: -1, Body: &cancellingBody{ctx: r.Context(), entered: entered, closed: closed}}, nil
		}))
		return fetchReferenceWithClient(ctx, provider, model, client)
	}
	startReference(t, p)
	<-entered
	done := make(chan struct{})
	go func() { p.Shutdown(); close(done) }()
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("response body not closed")
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("worker not joined")
	}
}

func TestReferenceRequestValidation(t *testing.T) {
	p := newReferenceTestPlugin(t)
	defer p.Shutdown()
	for _, tc := range []struct{ body, content string }{
		{`{"action":"start","provider_id":"p","model_id":"m"}`, "text/plain"},
		{`{"action":"start","provider_id":"p","model_id":"m","url":"https://attacker.invalid"}`, "application/json"},
		{`{"action":"start","model_id":"m"}`, "application/json"},
		{`{"action":"start","provider_id":"p","model_id":"m"} {}`, "application/json"},
	} {
		if r := referenceCall(p, tc.body, tc.content); r.StatusCode != 400 {
			t.Fatalf("accepted: %s %d", tc.body, r.StatusCode)
		}
	}
}
