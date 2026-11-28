package hostplugin

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// The page embeds the repository icon inline; the two copies must not drift.
func TestResourceEmbedsRepositoryIcon(t *testing.T) {
	root, err := os.ReadFile("../../icon.svg")
	if err != nil {
		t.Fatal(err)
	}
	local, err := resourceFiles.ReadFile("icon.svg")
	if err != nil || string(local) != string(root) {
		t.Fatal("internal/hostplugin/icon.svg differs from icon.svg in the repository root")
	}
	html, _ := resourceContent()
	if strings.Contains(html, "EMBEDDED_ICON") || !strings.Contains(html, `<svg viewBox="0 0 256 256"`) || !strings.Contains(html, `aria-hidden="true"`) {
		t.Fatal("icon not embedded inline")
	}
	if !strings.Contains(html, `id="mi-icon-bg"`) || !strings.Contains(html, `url(#mi-icon-bg)`) || !strings.Contains(html, `href="#mi-icon-network"`) || strings.Contains(html, `url(#bg)`) {
		t.Fatal("icon ids are not namespaced")
	}
}

func TestResourceStaticAndCSP(t *testing.T) {
	calls := 0
	p, err := New(func(string, []byte) (json.RawMessage, error) { calls++; return nil, nil })
	if err != nil {
		t.Fatal(err)
	}
	get := func(secret string) managementResponse {
		e := invoke(t, p, "management.handle", map[string]string{"Method": "GET", "Path": ResourcePath, "host_callback_id": secret})
		var r managementResponse
		if err := json.Unmarshal(e.Result, &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	a, b := get("fixture-secret-one"), get("fixture-secret-two")
	if calls != 0 || string(a.Body) != string(b.Body) || strings.Contains(string(a.Body), "fixture-secret") {
		t.Fatal("resource is not static or called host")
	}
	if a.StatusCode != http.StatusOK || a.Headers.Get("Cache-Control") != "no-store" || a.Headers.Get("X-Content-Type-Options") != "nosniff" || a.Headers.Get("Referrer-Policy") != "no-referrer" {
		t.Fatal(a.Headers)
	}
	body := string(a.Body)
	if strings.Count(body, "<script>") != 1 || strings.Count(body, "<style>") != 1 {
		t.Fatal("unexpected inline assets")
	}
	extract := func(open, close string) string {
		start := strings.Index(body, open)
		if start < 0 {
			t.Fatal("missing " + open)
		}
		start += len(open)
		end := strings.Index(body[start:], close)
		if end < 0 {
			t.Fatal("missing " + close)
		}
		return body[start : start+end]
	}
	hash := func(s string) string {
		sum := sha256.Sum256([]byte(s))
		return "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
	}
	script, style := extract("<script>", "</script>"), extract("<style>", "</style>")
	want := "default-src 'none'; script-src " + hash(script) + "; style-src " + hash(style) + "; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'self'"
	if csp := a.Headers.Get("Content-Security-Policy"); csp != want {
		t.Fatalf("CSP: %s", csp)
	}
	for _, forbidden := range []string{"innerHTML", "outerHTML", "insertAdjacentHTML", "document.write", "localStorage.removeItem", "console.", "https://", "http://", "unsafe-inline", "eval("} {
		if strings.Contains(body, forbidden) {
			t.Errorf("resource contains %q", forbidden)
		}
	}
	// The only storage write is the view preference (text size and theme).
	if strings.Count(body, "localStorage.setItem") != 1 || !strings.Contains(body, "localStorage.setItem('model-inspector.view'") {
		t.Fatal("localStorage may only be written once, for the model-inspector.view preference")
	}
	if !strings.Contains(script, "textContent") || !strings.Contains(script, "redirect: 'error'") {
		t.Fatal("missing safe rendering or redirect protection")
	}
}

func TestResourceJavaScript(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed; JavaScript behavior test requires node")
	}
	cmd := exec.Command(node, "resource_test.js")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("JavaScript behavior test: %v\n%s", err, out)
	}
	t.Logf("JavaScript behavior test: %s", out)
}
