package catalog

import (
	"reflect"
	"testing"
	"time"
)

var now = time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)

func identity() Identity {
	return Identity{Provider: "fixture", Channel: "test", AuthKind: "oauth", CredentialID: "account-1", UpstreamModelID: "model-v1", RouteAlias: "alias", RoutingTarget: "route", Protocol: "responses"}
}
func provenance(source SourceKind, scope Scope) Provenance {
	return Provenance{Source: source, Origin: "https://example.test/models", RetrievedAt: now.Add(-time.Hour), ModelIdentity: identity(), Scope: scope, Confidence: ConfidenceHigh, NormalizationRule: "fixture mapping"}
}
func val[T any](v T, source SourceKind, scope Scope) Value[T] {
	return Value[T]{Value: v, State: Known, Provenance: provenance(source, scope)}
}
func write(field Field) Writeability {
	return Writeability{Field: field, Channel: "test", CoreVersion: "v1", Writable: true, Verified: true, Method: "fixture"}
}
func options() Options {
	return Options{Now: now, CoreVersion: "v1", LocalAbsentVerified: true, SemanticMappingVerified: true}
}
func base() Metadata {
	return Metadata{Identity: identity(), Writeability: map[Field]Writeability{FieldContext: write(FieldContext), FieldMaxInput: write(FieldMaxInput), FieldMaxOutput: write(FieldMaxOutput), FieldReasoning: write(FieldReasoning), FieldEffortLevels: write(FieldEffortLevels), FieldInputModalities: write(FieldInputModalities), FieldOutputModalities: write(FieldOutputModalities)}}
}

func TestIdentityExact(t *testing.T) {
	id := identity()
	if !ExactMatch(id, id) {
		t.Fatal("same complete identity must match")
	}
	variants := []Identity{id, id, id, id, id, id, id, id, id, id}
	variants[0].CredentialID = "account-2"
	variants[1].UpstreamModelID = "MODEL-v1"
	variants[2].UpstreamModelID = "model-latest"
	variants[3].RouteAlias = "other"
	variants[4].Protocol = "chat"
	variants[5].Prefix = "p"
	variants[6].RoutingTarget = "other"
	variants[7].Channel = "other"
	variants[8].AuthKind = "api"
	variants[9].CredentialID = ""
	for _, v := range variants {
		if ExactMatch(id, v) {
			t.Errorf("unexpected match: %+v", v)
		}
	}
	m := ManufacturerMatch{Access: id, ManufacturerID: "vendor/model-v1", Verified: true, Versioned: true}
	if !m.Matches(id, "vendor/model-v1") || m.Matches(id, "vendor/model-latest") {
		t.Fatal("manufacturer matching must be exact")
	}
	m.Verified = false
	if m.Matches(id, "vendor/model-v1") {
		t.Fatal("unverified association matched")
	}
}

func TestSeparateLimitsAndPriority(t *testing.T) {
	m := base()
	m.ContextWindow.ProviderAccount = []Value[int64]{val(int64(100), SourceAccess, ScopeAccount)}
	manufacturer := val(int64(200), SourceManufacturer, ScopeModel)
	manufacturer.Provenance.ManufacturerID = "vendor/model-v1"
	m.ContextWindow.Manufacturer = []Value[int64]{manufacturer}
	m.MaxInputTokens.ProviderAccount = []Value[int64]{val(int64(80), SourceAccess, ScopeAccount)}
	m.MaxOutputTokens.ProviderAccount = []Value[int64]{val(int64(20), SourceAccess, ScopeAccount)}
	o := options()
	o.ManufacturerMatch = ManufacturerMatch{Access: identity(), ManufacturerID: "vendor/model-v1", Verified: true, Versioned: true}
	for f, want := range map[Field]int64{FieldContext: 100, FieldMaxInput: 80, FieldMaxOutput: 20} {
		r := RecommendLimit(m, f, o)
		if !r.AutoApplicable || !r.HasValue || r.Value != want {
			t.Errorf("%s: %+v", f, r)
		}
	}
	m.ContextWindow.Local = val(int64(150), SourceLocal, ScopeRoute)
	r := RecommendLimit(m, FieldContext, o)
	if r.State != Conflict || r.AutoApplicable || len(r.Warnings) == 0 || r.Value != 100 {
		t.Fatalf("higher gateway limit: %+v", r)
	}
	m.ContextWindow.Local = val(int64(50), SourceLocal, ScopeRoute)
	if r = RecommendLimit(m, FieldContext, o); !r.AutoApplicable || r.Value != 100 {
		t.Fatalf("supported increase: %+v", r)
	}
}

func TestEvidenceAndWriteSafety(t *testing.T) {
	cases := []struct {
		name   string
		change func(*Metadata, *Options)
	}{
		{"unknown", func(m *Metadata, o *Options) { m.ContextWindow.ProviderAccount[0].State = Unknown }},
		{"stale", func(m *Metadata, o *Options) { m.ContextWindow.ProviderAccount[0].State = Stale }},
		{"expired", func(m *Metadata, o *Options) { m.ContextWindow.ProviderAccount[0].Provenance.ExpiresAt = now }},
		{"future", func(m *Metadata, o *Options) {
			m.ContextWindow.ProviderAccount[0].Provenance.RetrievedAt = now.Add(time.Second)
		}},
		{"low confidence", func(m *Metadata, o *Options) {
			m.ContextWindow.ProviderAccount[0].Provenance.Confidence = ConfidenceLow
		}},
		{"wrong account", func(m *Metadata, o *Options) {
			m.ContextWindow.ProviderAccount[0].Provenance.ModelIdentity.CredentialID = "other"
		}},
		{"wrong scope", func(m *Metadata, o *Options) { m.ContextWindow.ProviderAccount[0].Provenance.Scope = ScopeProvider }},
		{"local as proof", func(m *Metadata, o *Options) { m.ContextWindow.ProviderAccount[0].Provenance.Source = SourceLocal }},
		{"zero limit", func(m *Metadata, o *Options) { m.ContextWindow.ProviderAccount[0].Value = 0 }},
		{"locked", func(m *Metadata, o *Options) { o.Locked = true }},
		{"unknown local", func(m *Metadata, o *Options) { o.LocalAbsentVerified = false }},
		{"wrong version", func(m *Metadata, o *Options) { o.CoreVersion = "v2" }},
		{"wrong field", func(m *Metadata, o *Options) { m.Writeability[FieldContext] = write(FieldMaxOutput) }},
		{"read only", func(m *Metadata, o *Options) {
			w := m.Writeability[FieldContext]
			w.Writable = false
			m.Writeability[FieldContext] = w
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := base()
			m.ContextWindow.ProviderAccount = []Value[int64]{val(int64(100), SourceAccess, ScopeAccount)}
			o := options()
			tc.change(&m, &o)
			if r := RecommendLimit(m, FieldContext, o); r.AutoApplicable {
				t.Fatalf("unsafe: %+v", r)
			}
		})
	}
}

func TestConflictAndZeroValues(t *testing.T) {
	m := base()
	m.ReasoningSupported.ProviderAccount = []Value[bool]{val(false, SourceAccess, ScopeAccount)}
	r := RecommendCapability(m, FieldReasoning, options())
	if !r.HasValue || r.Value || r.AutoApplicable {
		t.Fatalf("false must be known but not automatically writable without negative semantics: %+v", r)
	}
	o := options()
	o.NegativeReasoningVerified = true
	if r = RecommendCapability(m, FieldReasoning, o); !r.AutoApplicable {
		t.Fatalf("verified negative semantics: %+v", r)
	}
	m.ReasoningSupported.ProviderAccount = append(m.ReasoningSupported.ProviderAccount, val(true, SourceAccess, ScopeAccount))
	r = RecommendCapability(m, FieldReasoning, options())
	if r.State != Conflict || r.AutoApplicable {
		t.Fatalf("conflict: %+v", r)
	}
	z := val(int64(0), SourceAccess, ScopeAccount)
	if z.State != Known || z.Value != 0 {
		t.Fatal("known zero lost")
	}
}

func TestEffortsAndModalities(t *testing.T) {
	m := base()
	o := options()
	m.EffortLevels.ProviderAccount = []Value[[]string]{val([]string{"low", "high"}, SourceAccess, ScopeAccount)}
	if r := RecommendList(m, FieldEffortLevels, o); r.AutoApplicable {
		t.Fatal("efforts without explicit reasoning proof")
	}
	m.ReasoningSupported.ProviderAccount = []Value[bool]{val(true, SourceAccess, ScopeAccount), val(false, SourceAccess, ScopeAccount)}
	if r := RecommendList(m, FieldEffortLevels, o); r.AutoApplicable {
		t.Fatal("contradictory reasoning evidence")
	}
	m.ReasoningSupported.ProviderAccount = m.ReasoningSupported.ProviderAccount[:1]
	m.EffortLevels.Local = val([]string{"low", "medium", "high"}, SourceLocal, ScopeRoute)
	r := RecommendList(m, FieldEffortLevels, o)
	if !r.AutoApplicable || len(r.Warnings) == 0 {
		t.Fatalf("effort reduction: %+v", r)
	}
	r.Value[0] = "changed"
	if m.EffortLevels.ProviderAccount[0].Value[0] != "low" {
		t.Fatal("shared recommendation slice")
	}
	m.InputModalities.ProviderAccount = []Value[[]string]{val([]string{"text", "image"}, SourceAccess, ScopeAccount)}
	m.OutputModalities.ProviderAccount = []Value[[]string]{val([]string{"text"}, SourceAccess, ScopeAccount)}
	in, out := RecommendList(m, FieldInputModalities, o), RecommendList(m, FieldOutputModalities, o)
	if !in.AutoApplicable || !out.AutoApplicable || !reflect.DeepEqual(out.Value, []string{"text"}) {
		t.Fatalf("modalities: %+v %+v", in, out)
	}
	o.SemanticMappingVerified = false
	if RecommendList(m, FieldInputModalities, o).AutoApplicable {
		t.Fatal("unmapped list")
	}
}

func TestSafeOrigins(t *testing.T) {
	for _, origin := range []string{"https://user:pass@example.test/model", "https://example.test/model?token=secret", "https://example.test/#token", "local@secret", "file:///secret", "https://example.test/?"} {
		p := provenance(SourceAccess, ScopeAccount)
		p.Origin = origin
		if p.validate(now) == nil {
			t.Errorf("accepted %q", origin)
		}
	}
	for _, origin := range []string{"https://example.test/model", "registry-models"} {
		p := provenance(SourceAccess, ScopeAccount)
		p.Origin = origin
		if err := p.validate(now); err != nil {
			t.Errorf("%q: %v", origin, err)
		}
	}
}
