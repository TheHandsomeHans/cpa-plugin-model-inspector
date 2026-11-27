package hostplugin

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Wire-compatible projections of the reference host's pluginabi.Envelope,
// rpcRegistration and rpcManagementRegistrationResponse, and pluginapi types:
// CLIProxyAPI commit 38fe929502f19f7cce03c69c19aacddf30f1ef5e.
// The production host uses github.com/MoeForge/moego/json; this test uses the
// standard JSON decoder and does not replace an integration test of that host.
type hostEnvelope struct {
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}
type hostMetadata struct {
	Name             string
	Version          string
	Author           string
	GitHubRepository string
	Logo             string
	ConfigFields     []struct {
		Name, Type  string
		Default     any
		EnumValues  []string
		Description string
	}
}
type hostRegistration struct {
	SchemaVersion uint32       `json:"schema_version"`
	Metadata      hostMetadata `json:"metadata"`
	Capabilities  struct {
		ManagementAPI bool `json:"management_api"`
	} `json:"capabilities"`
}
type hostManagementRoute struct {
	Method, Path, Menu, Description string
}
type hostResourceRoute struct {
	Path, Menu, Description string
}
type hostManagementRegistration struct {
	Routes    []hostManagementRoute `json:"routes,omitempty"`
	Resources []hostResourceRoute   `json:"resources,omitempty"`
}
type hostManagementResponse struct {
	StatusCode int
	Headers    http.Header
	Body       []byte
}

// Mirrors the successful-response branch of callPluginRaw/decodeEnvelopeResult:
// decode the envelope first, then decode result into the method-specific type.
func decodeHostResult[T any](raw []byte) (T, error) {
	var out T
	var env hostEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return out, err
	}
	if !env.OK {
		return out, fmt.Errorf("plugin call failed: %+v", env.Error)
	}
	if len(env.Result) == 0 {
		return out, nil
	}
	err := json.Unmarshal(env.Result, &out)
	return out, err
}

// In this plugin ManagementAPI is the only advertised capability. This is the
// corresponding subset of the host's validPlugin check, after its RPC adapter
// maps the management_api boolean to a non-nil ManagementAPI implementation.
func hostAcceptsManagementRegistration(r hostRegistration) bool {
	return strings.TrimSpace(r.Metadata.Name) != "" &&
		strings.TrimSpace(r.Metadata.Version) != "" &&
		strings.TrimSpace(r.Metadata.Author) != "" &&
		strings.TrimSpace(r.Metadata.GitHubRepository) != "" &&
		r.Capabilities.ManagementAPI
}

func TestReferenceHostRegistrationAndManagementWireContract(t *testing.T) {
	p, err := New(func(string, []byte) (json.RawMessage, error) {
		return nil, fmt.Errorf("unexpected host callback")
	})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Shutdown()

	for _, method := range []string{"plugin.register", "plugin.reconfigure"} {
		raw := p.Handle(method, []byte(`{"config_yaml":null,"schema_version":10,"multi_auth_providers":true}`))
		reg, err := decodeHostResult[hostRegistration](raw)
		if err != nil {
			t.Fatalf("%s envelope/result: %v", method, err)
		}
		if reg.SchemaVersion != 10 || !hostAcceptsManagementRegistration(reg) {
			t.Fatalf("%s rejected by reference host: %+v", method, reg)
		}
		// The unpublished URN meets the host's nonempty check, but is not the
		// source/support repository URL specified by the SDK.
		if reg.Metadata.GitHubRepository != "urn:local:model-inspector:unpublished" {
			t.Fatalf("unexpected repository marker: %q", reg.Metadata.GitHubRepository)
		}
		// Reproduce the observed pre-fix failure independently of the fix.
		reg.Metadata.GitHubRepository = ""
		if hostAcceptsManagementRegistration(reg) {
			t.Fatal("missing repository accepted")
		}
		reg.Metadata.GitHubRepository = "urn:local:model-inspector:unpublished"
		reg.Capabilities.ManagementAPI = false
		if hostAcceptsManagementRegistration(reg) {
			t.Fatal("missing capability accepted")
		}
	}

	regRequest := []byte(`{"Plugin":{"Name":"model-inspector"},"BasePath":"/v0/management","ResourceBasePath":"/v0/resource/plugins/model-inspector"}`)
	routes, err := decodeHostResult[hostManagementRegistration](p.Handle("management.register", regRequest))
	if err != nil {
		t.Fatalf("management.register envelope/result: %v", err)
	}
	want := map[string]bool{"GET " + StatusPath: false, "GET " + InventoryPath: false, "POST " + ReferencePath: false, "GET " + MatchesPath: false, "POST " + PlanPath: false}
	for _, route := range routes.Routes {
		key := route.Method + " " + route.Path
		if _, ok := want[key]; !ok || want[key] || route.Menu != "" {
			t.Fatalf("unexpected management route: %+v", route)
		}
		want[key] = true
	}
	for route, found := range want {
		if !found {
			t.Errorf("missing route %s", route)
		}
	}
	if len(routes.Resources) != 1 || routes.Resources[0].Path != "/index" || routes.Resources[0].Menu == "" {
		t.Fatalf("unexpected resources: %+v", routes.Resources)
	}

	response, err := decodeHostResult[hostManagementResponse](p.Handle("management.handle", []byte(`{"Method":"GET","Path":"/v0/management/model-inspector/status","Headers":{},"Query":{},"Body":null,"host_callback_id":"synthetic"}`)))
	if err != nil {
		t.Fatalf("management.handle envelope/result: %v", err)
	}
	var body struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(response.Body, &body); err != nil || response.StatusCode != 200 || body.Status != "ready" || !strings.HasPrefix(response.Headers.Get("Content-Type"), "application/json") {
		t.Fatalf("unexpected decoded management response: %+v, body %q, error %v", response, response.Body, err)
	}
}
