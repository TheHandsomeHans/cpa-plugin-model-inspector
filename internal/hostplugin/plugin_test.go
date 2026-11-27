package hostplugin

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
)

type testEnvelope struct {
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result"`
}
type testResponse struct {
	StatusCode int
	Body       []byte
}

func invoke(t *testing.T, p *Plugin, method string, payload any) testEnvelope {
	t.Helper()
	raw, _ := json.Marshal(payload)
	var e testEnvelope
	if err := json.Unmarshal(p.Handle(method, raw), &e); err != nil {
		t.Fatal(err)
	}
	return e
}
func request(t *testing.T, p *Plugin, path string) testResponse {
	t.Helper()
	e := invoke(t, p, "management.handle", map[string]any{"Method": "GET", "Path": path, "host_callback_id": "context"})
	if !e.OK {
		t.Fatal(string(e.Result))
	}
	var r testResponse
	if err := json.Unmarshal(e.Result, &r); err != nil {
		t.Fatal(err)
	}
	return r
}
func TestInventoryPrivacyAndSeparation(t *testing.T) {
	calls := []string{}
	p, err := New(func(method string, req []byte) (json.RawMessage, error) {
		calls = append(calls, method)
		if !strings.Contains(string(req), "context") {
			t.Error("callback context missing")
		}
		var payload map[string]any
		if err := json.Unmarshal(req, &payload); err != nil {
			t.Fatal(err)
		}
		switch method {
		case "host.auth.models":
			if payload["include_auth_kind"] != true {
				t.Error("auth kind opt-in missing")
			}
			return json.RawMessage(`{"credentials":[{"id":"alice@example.com.json","auth_index":"index1","provider":"openai","models":["gpt-4","alice@example.com"]},{"id":"secret-api-key","auth_index":"index2","provider":"openai","models":["gpt-5"]}]}`), nil
		case "host.auth.list":
			if _, ok := payload["include_auth_kind"]; ok {
				t.Error("auth kind opt-in must only be sent to host.auth.models")
			}
			return json.RawMessage(`{"files":[{"id":"alice@example.com.json","auth_index":"index1","account_type":"oauth","email":"alice@example.com","label":"Alice","path":"privatepath","note":"private-note","account":"private-account"},{"id":"secret-api-key","auth_index":"index2","account_type":"api_key","base_url":"https://private.example"}]}`), nil
		default:
			t.Fatalf("unexpected callback %s", method)
			return nil, nil
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	r := request(t, p, InventoryPath)
	if r.StatusCode != 200 {
		t.Fatal(r.StatusCode)
	}
	var got inventory
	if err := json.Unmarshal(r.Body, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Credentials) != 2 {
		t.Fatalf("credentials: %s", r.Body)
	}
	kinds := map[string]credential{}
	for _, c := range got.Credentials {
		kinds[c.AuthKind] = c
		if len(c.ID) != 64 {
			t.Fatalf("pseudonym %q", c.ID)
		}
	}
	if kinds["oauth"].ModelsState != "partial" || len(kinds["oauth"].Models) != 1 || kinds["api_key"].Models[0] != "gpt-5" {
		t.Fatalf("unexpected %s", r.Body)
	}
	for _, secret := range []string{"alice", "secret-api-key", "index1", "index2", "private", "context"} {
		if strings.Contains(string(r.Body), secret) {
			t.Fatalf("leak %q: %s", secret, r.Body)
		}
	}
	if strings.Join(calls, ",") != "host.auth.models,host.auth.list" {
		t.Fatal(calls)
	}
	if string(request(t, p, InventoryPath).Body) != string(r.Body) {
		t.Fatal("pseudonyms changed in lifetime")
	}
	p2, _ := New(p.call)
	if string(request(t, p2, InventoryPath).Body) == string(r.Body) {
		t.Fatal("pseudonyms reused between lifetimes")
	}
}
func TestUnmatchedAndAmbiguous(t *testing.T) {
	p, _ := New(func(method string, _ []byte) (json.RawMessage, error) {
		if method == "host.auth.models" {
			return json.RawMessage(`{"credentials":[{"id":"id1","auth_index":"same","provider":"p","models":[]}]}`), nil
		}
		return json.RawMessage(`{"files":[{"id":"id1","auth_index":"same","account_type":"oauth"},{"id":"id1","auth_index":"same","account_type":"api_key"},{"name":"file","provider":"p"}]}`), nil
	})
	r := request(t, p, InventoryPath)
	var inv inventory
	_ = json.Unmarshal(r.Body, &inv)
	if len(inv.Credentials) != 2 {
		t.Fatal(string(r.Body))
	}
	for _, c := range inv.Credentials {
		if c.AuthKind != "unknown" {
			t.Fatal(string(r.Body))
		}
	}
}
func TestRoutesErrorsAndLifecycle(t *testing.T) {
	n := 0
	p, _ := New(func(string, []byte) (json.RawMessage, error) { n++; return nil, errors.New("sensitive host error") })
	e := invoke(t, p, "management.register", nil)
	if !e.OK || !strings.Contains(string(e.Result), StatusPath) || !strings.Contains(string(e.Result), InventoryPath) {
		t.Fatal(string(e.Result))
	}
	for _, path := range []string{ResourcePath, StatusPath, "/v0/resource/plugins/model-inspector/inventory", "/v0/management/model-inspector/apply"} {
		r := request(t, p, path)
		want := 200
		if strings.Contains(path, "inventory") || strings.Contains(path, "apply") {
			want = 404
		}
		if r.StatusCode != want {
			t.Fatalf("%s: got %d, want %d", path, r.StatusCode, want)
		}
	}
	if n != 0 {
		t.Fatal("public resource called host")
	}
	r := request(t, p, InventoryPath)
	if r.StatusCode != 502 || strings.Contains(string(r.Body), "sensitive") {
		t.Fatal(string(r.Body))
	}
	e = invoke(t, p, "management.handle", map[string]any{"Method": "POST", "Path": InventoryPath})
	var m testResponse
	_ = json.Unmarshal(e.Result, &m)
	if m.StatusCode != 405 {
		t.Fatal(m.StatusCode)
	}
	p.Shutdown()
	if invoke(t, p, "plugin.register", nil).OK {
		t.Fatal("shutdown not enforced")
	}
}
func TestResourcePathUsesHostRegistration(t *testing.T) {
	p, _ := New(func(string, []byte) (json.RawMessage, error) { t.Fatal("resource invoked host"); return nil, nil })
	e := invoke(t, p, "management.register", map[string]string{"ResourceBasePath": "/v0/resource/plugins/renamed-plugin"})
	if !e.OK {
		t.Fatal("registration failed")
	}
	if r := request(t, p, "/v0/resource/plugins/renamed-plugin/index"); r.StatusCode != 200 {
		t.Fatal(r.StatusCode)
	}
	if r := request(t, p, ResourcePath); r.StatusCode != 404 {
		t.Fatal(r.StatusCode)
	}
	if invoke(t, p, "management.register", map[string]string{"ResourceBasePath": "/v0/resource/plugins/../bad"}).OK {
		t.Fatal("unsafe resource path accepted")
	}
}

func TestShutdownWaitsForCallback(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	done := make(chan struct{})
	p, _ := New(func(string, []byte) (json.RawMessage, error) {
		close(entered)
		<-release
		return nil, errors.New("failed")
	})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		p.Handle("management.handle", []byte(`{"Method":"GET","Path":"/v0/management/model-inspector/inventory"}`))
	}()
	<-entered
	go func() { p.Shutdown(); close(done) }()
	select {
	case <-done:
		t.Fatal("shutdown did not wait")
	default:
	}
	close(release)
	wg.Wait()
	<-done
}
