package catalog

import "testing"

func TestManufacturerMappingAndNoInventedDefaults(t *testing.T) {
	m := base()
	m.ContextWindow.Default = val(int64(900), SourceDefault, ScopeModel)
	m.ContextWindow.Import = val(int64(800), SourceImport, ScopeModel)
	if r := RecommendLimit(m, FieldContext, options()); r.HasValue || r.AutoApplicable {
		t.Fatalf("defaults cannot prove upstream capability: %+v", r)
	}
	manufacturer := val(int64(500), SourceManufacturer, ScopeModel)
	manufacturer.Provenance.ManufacturerID = "vendor/model-v1"
	m.ContextWindow.Manufacturer = []Value[int64]{manufacturer}
	o := options()
	if r := RecommendLimit(m, FieldContext, o); r.AutoApplicable || r.HasValue {
		t.Fatalf("unverified mapping: %+v", r)
	}
	o.ManufacturerMatch = ManufacturerMatch{Access: identity(), ManufacturerID: "vendor/model-v1", Verified: true, Versioned: true}
	if r := RecommendLimit(m, FieldContext, o); !r.AutoApplicable || r.Value != 500 {
		t.Fatalf("verified mapping: %+v", r)
	}
	o.ManufacturerMatch.ManufacturerID = "vendor/model-v2"
	if r := RecommendLimit(m, FieldContext, o); r.AutoApplicable || r.HasValue {
		t.Fatalf("wrong version: %+v", r)
	}
}

func TestAdverseEvidenceCannotBeIgnored(t *testing.T) {
	m := base()
	valid := val(int64(100), SourceAccess, ScopeAccount)
	invalid := val(int64(100), SourceProvider, ScopeProvider)
	invalid.State = Stale
	m.ContextWindow.ProviderAccount = []Value[int64]{valid, invalid}
	if r := RecommendLimit(m, FieldContext, options()); r.AutoApplicable || r.State != Stale {
		t.Fatalf("stale evidence: %+v", r)
	}
	invalid.State = Conflict
	m.ContextWindow.ProviderAccount[1] = invalid
	if r := RecommendLimit(m, FieldContext, options()); r.AutoApplicable || r.State != Conflict {
		t.Fatalf("conflicting evidence: %+v", r)
	}
}
