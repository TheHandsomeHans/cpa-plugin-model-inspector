package hostplugin

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// The reference host at 38fe929502f19f7cce03c69c19aacddf30f1ef5e
// exposes config-synthesized auths through models, but its list callback omits
// entries without a path unless runtime_only. OpenAI-compatible entries can
// have an API key or no key at all, so neither provider nor ID proves kind.
func TestInventoryModelsOnlyAuthKindIsUnknown(t *testing.T) {
	modelIDs := func(count int) []string {
		ids := make([]string, count)
		for i := range ids {
			ids[i] = fmt.Sprintf("model-%02d", i)
		}
		return ids
	}
	models, err := json.Marshal(map[string]any{"credentials": []authModel{
		{ID: "oauth-one", Index: "idx-one", Provider: "codex", Models: modelIDs(13)},
		{ID: "oauth-two", Index: "idx-two", Provider: "codex", Models: modelIDs(20)},
		{ID: "openai-compatibility:fixture:opaque", Index: "idx-three", Provider: "openai-compatible-fixture-provider", Models: modelIDs(2)},
	}})
	if err != nil {
		t.Fatal(err)
	}
	files := json.RawMessage(`{"files":[{"id":"oauth-one","auth_index":"idx-one","account_type":"oauth"},{"id":"oauth-two","auth_index":"idx-two","account_type":"oauth"}]}`)
	p, err := New(func(method string, _ []byte) (json.RawMessage, error) {
		switch method {
		case "host.auth.models":
			return models, nil
		case "host.auth.list":
			return files, nil
		default:
			t.Fatalf("unexpected callback %s", method)
			return nil, nil
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Shutdown()
	r := request(t, p, InventoryPath)
	if r.StatusCode != 200 {
		t.Fatalf("inventory status: %d", r.StatusCode)
	}
	var got inventory
	if err := json.Unmarshal(r.Body, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Credentials) != 3 {
		t.Fatalf("got %d credentials", len(got.Credentials))
	}
	want := map[string]struct {
		kind  string
		count int
	}{
		p.pseudonym("index", "idx-one"):   {"oauth", 13},
		p.pseudonym("index", "idx-two"):   {"oauth", 20},
		p.pseudonym("index", "idx-three"): {"unknown", 2},
	}
	for _, c := range got.Credentials {
		w, ok := want[c.ID]
		if !ok || c.AuthKind != w.kind || c.ModelsState != "known" || len(c.Models) != w.count {
			t.Fatalf("unexpected credential: %+v", c)
		}
		delete(want, c.ID)
	}
	if len(want) != 0 {
		t.Fatal("missing credentials")
	}
	for _, private := range []string{"oauth-one", "oauth-two", "idx-one", "idx-two", "idx-three", "openai-compatibility:fixture:opaque"} {
		if strings.Contains(string(r.Body), private) {
			t.Fatalf("private identifier leaked: %q", private)
		}
	}
}

func TestInventoryHostModelsAuthKind(t *testing.T) {
	for _, tc := range []struct {
		name, modelField, files, want string
		conflict                      bool
	}{
		{"old host without list entry", "", `{"files":[]}`, "unknown", false},
		{"old host with list entry", "", `{"files":[{"id":"id","auth_index":"idx","account_type":"oauth"}]}`, "oauth", false},
		{"models oauth", `,"auth_kind":"oauth"`, `{"files":[]}`, "oauth", false},
		{"models api key", `,"auth_kind":"api_key"`, `{"files":[]}`, "api_key", false},
		{"native host api key", `,"auth_kind":"apikey"`, `{"files":[]}`, "api_key", false},
		{"unknown host value", `,"auth_kind":"password"`, `{"files":[]}`, "unknown", false},
		{"case not normalized", `,"auth_kind":"OAuth"`, `{"files":[]}`, "unknown", false},
		{"invalid models with valid list", `,"auth_kind":"bogus"`, `{"files":[{"id":"id","auth_index":"idx","account_type":"oauth"}]}`, "oauth", false},
		{"invalid list with valid models", `,"auth_kind":"api_key"`, `{"files":[{"id":"id","auth_index":"idx","account_type":"bogus"}]}`, "api_key", false},
		{"matching evidence", `,"auth_kind":"oauth"`, `{"files":[{"id":"id","auth_index":"idx","account_type":"oauth"}]}`, "oauth", false},
		{"native and list key evidence agree", `,"auth_kind":"apikey"`, `{"files":[{"id":"id","auth_index":"idx","account_type":"api_key"}]}`, "api_key", false},
		{"conflicting evidence", `,"auth_kind":"api_key"`, `{"files":[{"id":"id","auth_index":"idx","account_type":"oauth"}]}`, "unknown", true},
		{"reverse conflict", `,"auth_kind":"oauth"`, `{"files":[{"id":"id","auth_index":"idx","account_type":"api_key"}]}`, "unknown", true},
		{"different id no conflict", `,"auth_kind":"oauth"`, `{"files":[{"id":"other","auth_index":"idx","account_type":"api_key"}]}`, "oauth", false},
		{"duplicate index no conflict", `,"auth_kind":"oauth"`, `{"files":[{"id":"id","auth_index":"idx","account_type":"api_key"},{"id":"id","auth_index":"idx","account_type":"oauth"}]}`, "oauth", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := New(func(method string, _ []byte) (json.RawMessage, error) {
				switch method {
				case "host.auth.models":
					return json.RawMessage(`{"credentials":[{"id":"id","auth_index":"idx","provider":"provider","models":[]` + tc.modelField + `}]}`), nil
				case "host.auth.list":
					return json.RawMessage(tc.files), nil
				default:
					t.Fatalf("unexpected callback %s", method)
					return nil, nil
				}
			})
			if err != nil {
				t.Fatal(err)
			}
			defer p.Shutdown()
			r := request(t, p, InventoryPath)
			var got inventory
			if err := json.Unmarshal(r.Body, &got); err != nil {
				t.Fatal(err)
			}
			if r.StatusCode != 200 || len(got.Credentials) != 1 || got.Credentials[0].AuthKind != tc.want || got.Credentials[0].AuthKindConflict != tc.conflict {
				t.Fatalf("unexpected response: status=%d inventory=%+v", r.StatusCode, got)
			}
			if strings.Contains(string(r.Body), `"auth_kind_conflict":true`) != tc.conflict {
				t.Fatalf("conflict field not represented as expected: %s", r.Body)
			}
		})
	}
}

func TestInventoryAuthKindRequiresMatchingExplicitHostEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, files, want string
	}{
		{"absent", `{"files":[]}`, "unknown"},
		{"empty kind", `{"files":[{"id":"synthetic-id","auth_index":"idx"}]}`, "unknown"},
		{"different id", `{"files":[{"id":"other-id","auth_index":"idx","account_type":"api_key"}]}`, "unknown"},
		{"duplicate index", `{"files":[{"id":"synthetic-id","auth_index":"idx","account_type":"api_key"},{"id":"synthetic-id","auth_index":"idx","account_type":"oauth"}]}`, "unknown"},
		{"explicit api key", `{"files":[{"id":"synthetic-id","auth_index":"idx","account_type":"api_key","account":"synthetic-secret"}]}`, "api_key"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := New(func(method string, _ []byte) (json.RawMessage, error) {
				if method == "host.auth.models" {
					return json.RawMessage(`{"credentials":[{"id":"synthetic-id","auth_index":"idx","provider":"openai-compatible-fixture-provider","models":["model"]}]}`), nil
				}
				if method == "host.auth.list" {
					return json.RawMessage(tc.files), nil
				}
				t.Fatalf("unexpected callback %s", method)
				return nil, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			defer p.Shutdown()
			r := request(t, p, InventoryPath)
			var got inventory
			if err := json.Unmarshal(r.Body, &got); err != nil {
				t.Fatal(err)
			}
			if r.StatusCode != 200 || len(got.Credentials) != 1 || got.Credentials[0].AuthKind != tc.want {
				t.Fatalf("unexpected response: status=%d inventory=%+v", r.StatusCode, got)
			}
			if strings.Contains(string(r.Body), "synthetic-secret") {
				t.Fatal("account leaked")
			}
		})
	}
}
