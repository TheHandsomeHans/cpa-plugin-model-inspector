// Package hostplugin implements the read-only RPC side of the CLIProxyAPI plugin.
package hostplugin

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"sync"
)

const (
	Name          = "model-inspector"
	StatusPath    = "/v0/management/model-inspector/status"
	InventoryPath = "/v0/management/model-inspector/inventory"
	ReferencePath = "/v0/management/model-inspector/reference"
	ResourcePath  = "/v0/resource/plugins/model-inspector/index"
)

// Callback returns the host RPC result, not the surrounding envelope.
type Callback func(method string, request []byte) (json.RawMessage, error)

type Plugin struct {
	mu           sync.Mutex // Serializes shutdown against in-flight callbacks.
	call         Callback
	key          [32]byte
	stopped      bool
	resourcePath string
	references   referenceState
}

func New(call Callback) (*Plugin, error) {
	if call == nil {
		return nil, errors.New("host callback unavailable")
	}
	p := &Plugin{call: call, resourcePath: ResourcePath}
	if _, err := rand.Read(p.key[:]); err != nil {
		return nil, errors.New("pseudonym initialization failed")
	}
	return p, nil
}

func (p *Plugin) Shutdown() {
	p.CancelReference()
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stopped = true
	p.references.wait()
	p.call = nil
	clear(p.key[:])
}

type envelope struct {
	OK     bool      `json:"ok"`
	Result any       `json:"result,omitempty"`
	Error  *rpcError `json:"error,omitempty"`
}
type rpcError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func success(v any) []byte { b, _ := json.Marshal(envelope{OK: true, Result: v}); return b }
func failure(code, message string) []byte {
	b, _ := json.Marshal(envelope{Error: &rpcError{Code: code, Message: message}})
	return b
}

type route struct {
	Method string `json:"Method"`
	Path   string `json:"Path"`
}
type resource struct {
	Path        string `json:"Path"`
	Menu        string `json:"Menu"`
	Description string `json:"Description"`
}
type managementRequest struct {
	Method         string
	Path           string
	HostCallbackID string `json:"host_callback_id"`
	Headers        http.Header
	Body           []byte
}
type managementResponse struct {
	StatusCode int
	Headers    http.Header
	Body       []byte
}

func response(code int, contentType string, body []byte) managementResponse {
	return managementResponse{code, http.Header{"Content-Type": {contentType}, "Cache-Control": {"no-store"}, "X-Content-Type-Options": {"nosniff"}, "Content-Security-Policy": {"default-src 'none'; frame-ancestors 'none'"}}, body}
}
func jsonResponse(code int, v any) managementResponse {
	b, _ := json.Marshal(v)
	return response(code, "application/json; charset=utf-8", b)
}

// Handle returns an ABI RPC envelope. Host authentication is enforced by the
// core's management router, not by this function or the public resource router.
func (p *Plugin) Handle(method string, request []byte) []byte {
	if method == "plugin.quiesce" || method == "plugin.shutdown" {
		p.CancelReference()
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopped {
		if method == "plugin.quiesce" || method == "plugin.shutdown" {
			return success(map[string]any{})
		}
		return failure("unavailable", "plugin stopped")
	}
	switch method {
	case "plugin.register", "plugin.reconfigure":
		// Experimental compatibility: the host requires a nonempty field, but
		// no plugin repository has been published. This URN is not the source/
		// support URL specified by the SDK; release needs a real repository URL.
		return success(map[string]any{"schema_version": 10, "metadata": map[string]any{"Name": Name, "Version": "0.1.0", "Author": "Model Inspector", "GitHubRepository": "urn:local:model-inspector:unpublished", "ConfigFields": []any{}}, "capabilities": map[string]bool{"management_api": true}})
	case "plugin.quiesce", "plugin.shutdown":
		p.stopped = true
		p.references.wait()
		return success(map[string]any{})
	case "management.register":
		var registration struct{ ResourceBasePath string }
		if len(request) > 0 && json.Unmarshal(request, &registration) != nil {
			return failure("invalid_request", "invalid registration request")
		}
		if base := registration.ResourceBasePath; base != "" {
			id := strings.TrimPrefix(base, "/v0/resource/plugins/")
			if id == base || id == "" || strings.ContainsAny(id, "/\\") || identifier(id) != id {
				return failure("invalid_request", "invalid resource base")
			}
			p.resourcePath = base + "/index"
		}
		return success(map[string]any{"routes": []route{{"GET", StatusPath}, {"GET", InventoryPath}, {"POST", ReferencePath}}, "resources": []resource{{"/index", "Model Inspector", "Read-only model inventory"}}})
	case "management.handle":
		var req managementRequest
		if json.Unmarshal(request, &req) != nil {
			return failure("invalid_request", "invalid management request")
		}
		if req.Path == ReferencePath && req.Method == "POST" {
			return success(p.referenceRequest(req))
		}
		if req.Method != "GET" {
			return success(jsonResponse(405, map[string]string{"error": "method not allowed"}))
		}
		switch req.Path {
		case p.resourcePath:
			return success(resourceResponse())
		case StatusPath:
			return success(jsonResponse(200, map[string]any{"status": "ready", "mode": "read_only", "apply": "disabled", "inventory_source": "host_registry", "provider_catalog": "unknown", "pseudonym_scope": "plugin_lifetime"}))
		case InventoryPath:
			inventory, err := p.inventory(req.HostCallbackID)
			if err != nil {
				return success(jsonResponse(502, map[string]string{"error": "inventory unavailable"}))
			}
			return success(jsonResponse(200, inventory))
		default:
			return success(jsonResponse(404, map[string]string{"error": "not found"}))
		}
	default:
		return failure("unknown_method", "unknown method")
	}
}

type authModel struct {
	ID       string   `json:"id"`
	Index    string   `json:"auth_index"`
	Provider string   `json:"provider"`
	AuthKind string   `json:"auth_kind"`
	Models   []string `json:"models"`
}
type authFile struct {
	ID          string `json:"id"`
	Index       string `json:"auth_index"`
	Name        string `json:"name"`
	AccountType string `json:"account_type"`
	Provider    string `json:"provider"`
}
type credential struct {
	ID               string   `json:"credential_id"`
	Provider         string   `json:"provider"`
	AuthKind         string   `json:"auth_kind"`
	AuthKindConflict bool     `json:"auth_kind_conflict,omitempty"`
	Models           []string `json:"models"`
	ModelsState      string   `json:"models_state"`
}
type inventory struct {
	Mode               string       `json:"mode"`
	Source             string       `json:"source"`
	Completeness       string       `json:"completeness"`
	AccessCapabilities string       `json:"access_capabilities"`
	PseudonymScope     string       `json:"pseudonym_scope"`
	Credentials        []credential `json:"credentials"`
}

func (p *Plugin) pseudonym(kind, id string) string {
	h := hmac.New(sha256.New, p.key[:])
	h.Write([]byte(kind))
	h.Write([]byte{0})
	h.Write([]byte(id))
	return hex.EncodeToString(h.Sum(nil))
}

// These strings are routing identifiers, not display names or arbitrary host
// metadata. Reject userinfo, query strings, whitespace and other unsafe syntax.
func identifier(s string) string {
	if len(s) == 0 || len(s) > 256 {
		return "unknown"
	}
	for _, c := range s {
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || strings.ContainsRune("-_.:/", c)) {
			return "unknown"
		}
	}
	if strings.Contains(s, "://") || strings.Contains(s, "..") {
		return "unknown"
	}
	return s
}
func authKind(s string) string {
	switch s {
	case "oauth":
		return "oauth"
	case "api_key", "apikey":
		return "api_key"
	default:
		return "unknown"
	}
}
func (p *Plugin) inventory(callbackID string) (inventory, error) {
	result := inventory{Mode: "read_only", Source: "host.auth.models + host.auth.list", Completeness: "unknown", AccessCapabilities: "unknown", PseudonymScope: "plugin_lifetime", Credentials: []credential{}}
	modelsRequest, _ := json.Marshal(map[string]any{"host_callback_id": callbackID, "include_auth_kind": true})
	mr, err := p.call("host.auth.models", modelsRequest)
	if err != nil {
		return result, err
	}
	listRequest, _ := json.Marshal(map[string]string{"host_callback_id": callbackID})
	lr, err := p.call("host.auth.list", listRequest)
	if err != nil {
		return result, err
	}
	var models struct {
		Credentials *[]authModel `json:"credentials"`
	}
	var files struct {
		Files *[]authFile `json:"files"`
	}
	if json.Unmarshal(mr, &models) != nil || json.Unmarshal(lr, &files) != nil || models.Credentials == nil || files.Files == nil {
		return result, errors.New("invalid host result")
	}
	// Never join ambiguous indices; a snapshot may race a host configuration change.
	fileByIndex := map[string]authFile{}
	duplicates := map[string]bool{}
	for _, f := range *files.Files {
		if f.Index != "" {
			if _, ok := fileByIndex[f.Index]; ok {
				duplicates[f.Index] = true
			}
			fileByIndex[f.Index] = f
		}
	}
	seen := map[string]bool{}
	for _, m := range *models.Credentials {
		if m.Index == "" || seen[m.Index] {
			return result, errors.New("ambiguous host index")
		}
		seen[m.Index] = true
		// A future host may supply auth_kind directly with models. Only compare
		// list evidence when the index and ID unambiguously identify the same auth.
		c := credential{ID: p.pseudonym("index", m.Index), Provider: identifier(m.Provider), AuthKind: authKind(m.AuthKind), Models: []string{}, ModelsState: "known"}
		if f, ok := fileByIndex[m.Index]; ok && !duplicates[m.Index] && f.ID != "" && m.ID != "" && f.ID == m.ID {
			fileKind := authKind(f.AccountType)
			if c.AuthKind == "unknown" {
				c.AuthKind = fileKind
			} else if fileKind != "unknown" && fileKind != c.AuthKind {
				c.AuthKind = "unknown"
				c.AuthKindConflict = true
			}
		}
		if m.Models == nil {
			c.ModelsState = "unknown"
		} else {
			for _, id := range m.Models {
				safe := identifier(id)
				if safe == "unknown" {
					c.ModelsState = "partial"
					continue
				}
				c.Models = append(c.Models, safe)
			}
		}
		sort.Strings(c.Models)
		result.Credentials = append(result.Credentials, c)
	}
	// File-only entries are not evidence of a registry model list.
	for _, f := range *files.Files {
		if f.Index != "" && seen[f.Index] {
			continue
		}
		key, kind := f.Index, "index"
		if key == "" {
			key, kind = f.ID, "id"
		}
		if key == "" {
			key, kind = f.Name, "name"
		}
		if key == "" {
			continue
		}
		if seen[kind+"\x00"+key] {
			continue
		}
		seen[kind+"\x00"+key] = true
		result.Credentials = append(result.Credentials, credential{ID: p.pseudonym(kind, key), Provider: identifier(f.Provider), AuthKind: authKind(f.AccountType), Models: []string{}, ModelsState: "unknown"})
	}
	sort.Slice(result.Credentials, func(i, j int) bool { return result.Credentials[i].ID < result.Credentials[j].ID })
	return result, nil
}
