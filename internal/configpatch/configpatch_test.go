package configpatch

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// Shaped like GET /v8/management/config/api-keys/openai-compatibility; all
// values are synthetic. SENTINEL marks secrets that must never change.
const openAISection = `[
 {"name": "Fixture-Provider", "prefix": "fixture", "base-url": "https://example.invalid/v1",
  "api-key-entries": [{"api-key": "SENTINEL-KEY-1", "auth-index": "a1"}],
  "headers": {"User-Agent": "EasyCLIProxyAPI/1.0"},
  "models": [
   {"name": "m-upstream", "alias": "m1", "max-context-length": 1000, "unknown-field": {"x": [1, 2]}},
   {"name": "m2"},
   {"name": "m3", "thinking": {"min": 1, "levels": ["low"]}},
   {"name": "big", "max-context-length": 12345678901234567}
  ]},
 {"name": "other", "api-key-entries": [{"api-key": "SENTINEL-KEY-2"}], "models": [{"name": "m1"}]}
]`

const oauthSection = `{
 "codex": [{"name": "gpt-x", "max-context-length": 1}, {"name": "aliased", "alias": "al", "max-context-length": 5}],
 "claude": []
}`

func decode(t *testing.T, s string) any {
	t.Helper()
	v, err := Decode([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func openai(model string) Target {
	return Target{Provider: "openai-compatible-fixture-provider", ModelID: model}
}

func TestResolveOpenAI(t *testing.T) {
	s := decode(t, openAISection)
	for _, tc := range []struct {
		target       Target
		model        int
		wantErr      error
		wantPathPart string
	}{
		{openai("m1"), 0, nil, "alias=m1"},
		{openai("fixture/m1"), 0, nil, "alias=m1"},
		{openai("m2"), 1, nil, "name=m2"},
		{openai("m-upstream"), 0, ErrNotFound, ""}, // exposed under its alias only
		{openai("M1"), 0, ErrNotFound, ""},         // no case folding of model IDs
		{Target{Provider: "openai-compatible-missing", ModelID: "m1"}, 0, ErrNotFound, ""},
		{Target{Provider: "codex", ModelID: "m1"}, 0, ErrNotFound, ""},
		{Target{Provider: "openai-compatible-other", ModelID: "m1"}, 0, nil, "name=other"},
	} {
		loc, err := Resolve(KindOpenAI, s, tc.target)
		if tc.wantErr != nil {
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("%v: got %v", tc.target, err)
			}
			continue
		}
		if err != nil || loc.Model != tc.model || !strings.Contains(loc.Path, tc.wantPathPart) {
			t.Fatalf("%v: %+v %v", tc.target, loc, err)
		}
	}
	dup := decode(t, `[{"name":"A","models":[{"name":"m"}]},{"name":"a ","models":[{"name":"m"}]}]`)
	if _, err := Resolve(KindOpenAI, dup, Target{Provider: "openai-compatible-a", ModelID: "m"}); !errors.Is(err, ErrAmbiguous) {
		t.Fatalf("case-colliding groups: %v", err)
	}
	dupModel := decode(t, `[{"name":"a","models":[{"name":"x","alias":"m"},{"name":"m"}]}]`)
	if _, err := Resolve(KindOpenAI, dupModel, Target{Provider: "openai-compatible-a", ModelID: "m"}); !errors.Is(err, ErrAmbiguous) {
		t.Fatalf("duplicate exposed model: %v", err)
	}
}

func TestApplyOpenAIOnlyTouchesSelectedField(t *testing.T) {
	s := decode(t, openAISection)
	before := clone(s)
	cand, diff, err := Apply(KindOpenAI, s, []Change{
		{Target: openai("m1"), Field: FieldContext, Value: json.Number("2000")},
		{Target: openai("fixture/m2"), Field: FieldThinkingLevels, Value: []any{"low", "high"}},
		{Target: openai("m3"), Field: FieldThinkingLevels, Value: []any{"medium"}},
		{Target: openai("m2"), Field: FieldDisplayName, Value: "Model Two"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(s, before) {
		t.Fatal("input section was modified")
	}
	if len(diff) != 4 || diff[0].Old.(json.Number) != "1000" || diff[1].Old != nil {
		t.Fatalf("diff: %+v", diff)
	}
	raw, _ := json.Marshal(cand)
	out := string(raw)
	for _, want := range []string{`"SENTINEL-KEY-1"`, `"SENTINEL-KEY-2"`, `"auth-index":"a1"`, `"unknown-field":{"x":[1,2]}`, `"max-context-length":2000`, `"thinking":{"levels":["low","high"]}`, `"thinking":{"levels":["medium"],"min":1}`, `12345678901234567`, `"User-Agent":"EasyCLIProxyAPI/1.0"`} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %s in %s", want, out)
		}
	}
	// Re-applying the same values is a no-op.
	_, again, err := Apply(KindOpenAI, cand, []Change{{Target: openai("m1"), Field: FieldContext, Value: 2000.0}})
	if err != nil || len(again) != 0 {
		t.Fatalf("idempotency: %+v %v", again, err)
	}
	// Undo restores the original exactly.
	undone, _, err := Apply(KindOpenAI, cand, []Change{
		{Target: openai("m1"), Field: FieldContext, Value: json.Number("1000"), Expect: json.Number("2000")},
		{Target: openai("m2"), Field: FieldThinkingLevels, Delete: true, Expect: []any{"low", "high"}},
		{Target: openai("m3"), Field: FieldThinkingLevels, Value: []any{"low"}, Expect: []any{"medium"}},
		{Target: openai("m2"), Field: FieldDisplayName, Delete: true, Expect: "Model Two"},
	})
	if err != nil || !reflect.DeepEqual(undone, before) {
		t.Fatalf("undo: %v", err)
	}
	if _, _, err := Apply(KindOpenAI, cand, []Change{{Target: openai("m1"), Field: FieldContext, Value: 1000, Expect: 9}}); !errors.Is(err, ErrPrecondition) {
		t.Fatalf("stale undo: %v", err)
	}
	if _, _, err := Apply(KindOpenAI, s, []Change{{Target: openai("m1"), Field: FieldContext, Value: 5, ExpectAbsent: true}}); !errors.Is(err, ErrPrecondition) {
		t.Fatalf("expect absent: %v", err)
	}
}

func TestApplyRejectsInvalid(t *testing.T) {
	s := decode(t, openAISection)
	for _, c := range []Change{
		{Target: openai("m1"), Field: "max-output-tokens", Value: 5},
		{Target: openai("m1"), Field: FieldContext, Value: 0},
		{Target: openai("m1"), Field: FieldContext, Value: -5},
		{Target: openai("m1"), Field: FieldContext, Value: 1.5},
		{Target: openai("m1"), Field: FieldContext, Value: "100"},
		{Target: openai("m1"), Field: FieldContext, Value: 100_000_001},
		{Target: openai("m1"), Field: FieldDisplayName, Value: "bad\nname"},
		{Target: openai("m1"), Field: FieldDisplayName, Value: "  "},
		{Target: openai("m1"), Field: FieldInputModalities, Value: []any{"Text"}},
		{Target: openai("m1"), Field: FieldInputModalities, Value: []any{"text", "text"}},
		{Target: openai("m1"), Field: FieldInputModalities, Value: []any{}},
		{Target: openai("m1"), Field: FieldThinkingLevels, Value: "high"},
		{Target: openai("m1"), Field: FieldContext, Delete: true, Value: 5},
	} {
		if _, _, err := Apply(KindOpenAI, s, []Change{c}); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%+v accepted: %v", c, err)
		}
	}
	dup := []Change{{Target: openai("m1"), Field: FieldContext, Value: 5}, {Target: openai("fixture/m1"), Field: FieldContext, Value: 6}}
	if _, _, err := Apply(KindOpenAI, s, dup); !errors.Is(err, ErrInvalid) {
		t.Fatalf("duplicate target accepted: %v", err)
	}
	if _, _, err := Apply(KindOpenAI, s, nil); !errors.Is(err, ErrInvalid) {
		t.Fatal("empty change list accepted")
	}
	if _, _, err := Apply(KindOAuth, decode(t, oauthSection), []Change{{Target: Target{Provider: "codex", ModelID: "gpt-x"}, Field: FieldDisplayName, Value: "x"}}); !errors.Is(err, ErrInvalid) {
		t.Fatal("OAuth display name accepted")
	}
}

func TestApplyOAuth(t *testing.T) {
	s := decode(t, oauthSection)
	before := clone(s)
	cand, diff, err := Apply(KindOAuth, s, []Change{
		{Target: Target{Provider: "codex", ModelID: "gpt-x"}, Field: FieldContext, Value: 400000},
		{Target: Target{Provider: "codex", ModelID: "gpt-new"}, Field: FieldContext, Value: 128000},
		{Target: Target{Provider: "Gemini-CLI", ModelID: "gem"}, Field: FieldContext, Value: 1048576},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(diff) != 3 || diff[1].Old != nil {
		t.Fatalf("diff %+v", diff)
	}
	raw, _ := json.Marshal(cand)
	want := `{"claude":[],"codex":[{"max-context-length":400000,"name":"gpt-x"},{"alias":"al","max-context-length":5,"name":"aliased"},{"max-context-length":128000,"name":"gpt-new"}],"gemini-cli":[{"max-context-length":1048576,"name":"gem"}]}`
	if string(raw) != want {
		t.Fatalf("got  %s\nwant %s", raw, want)
	}
	undone, _, err := Apply(KindOAuth, cand, []Change{
		{Target: Target{Provider: "codex", ModelID: "gpt-x"}, Field: FieldContext, Value: 1, Expect: 400000},
		{Target: Target{Provider: "codex", ModelID: "gpt-new"}, Field: FieldContext, Delete: true, Expect: 128000},
		{Target: Target{Provider: "gemini-cli", ModelID: "gem"}, Field: FieldContext, Delete: true, Expect: 1048576},
	})
	if err != nil || !reflect.DeepEqual(undone, before) {
		raw, _ := json.Marshal(undone)
		t.Fatalf("undo: %v %s", err, raw)
	}
	if _, _, err := Apply(KindOAuth, s, []Change{{Target: Target{Provider: "codex", ModelID: "al"}, Field: FieldContext, Value: 9}}); !errors.Is(err, ErrAmbiguous) {
		t.Fatalf("alias override must block: %v", err)
	}
	dup := decode(t, `{"codex":[{"name":"m"},{"name":"m","max-context-length":2}]}`)
	if _, _, err := Apply(KindOAuth, dup, []Change{{Target: Target{Provider: "codex", ModelID: "m"}, Field: FieldContext, Value: 9}}); !errors.Is(err, ErrAmbiguous) {
		t.Fatalf("duplicate entries must block: %v", err)
	}
	if _, _, err := Apply(KindOAuth, s, []Change{{Target: Target{Provider: "openai-compatible-x", ModelID: "m"}, Field: FieldContext, Value: 9}}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("openai provider in oauth section: %v", err)
	}
}

func TestVerifyDetectsOtherChanges(t *testing.T) {
	s := decode(t, openAISection)
	changes := []Change{{Target: openai("m1"), Field: FieldContext, Value: 5}}
	cand, _, err := Apply(KindOpenAI, s, changes)
	if err != nil {
		t.Fatal(err)
	}
	tampered := clone(cand)
	tampered.([]any)[1].(map[string]any)["api-key-entries"].([]any)[0].(map[string]any)["api-key"] = "changed"
	if err := verify(KindOpenAI, s, tampered, changes); !errors.Is(err, ErrUnexpectedDif) {
		t.Fatal("changed key not detected")
	}
	extraModel := clone(cand)
	g := extraModel.([]any)[0].(map[string]any)
	g["models"] = append(g["models"].([]any), map[string]any{"name": "new"})
	if err := verify(KindOpenAI, s, extraModel, changes); !errors.Is(err, ErrUnexpectedDif) {
		t.Fatal("added model not detected")
	}
	otherField := clone(cand)
	otherField.([]any)[0].(map[string]any)["models"].([]any)[0].(map[string]any)["display-name"] = "x"
	if err := verify(KindOpenAI, s, otherField, changes); !errors.Is(err, ErrUnexpectedDif) {
		t.Fatal("unselected field change not detected")
	}
}

func TestDecodeLimits(t *testing.T) {
	for _, raw := range []string{"", `[] []`, `[`, strings.Repeat(" ", MaxSectionBytes+1)} {
		if _, err := Decode([]byte(raw)); !errors.Is(err, ErrInvalid) {
			t.Fatalf("accepted %.20q", raw)
		}
	}
	if _, err := Resolve(KindOpenAI, decode(t, `{}`), openai("m")); !errors.Is(err, ErrInvalid) {
		t.Fatal("object accepted as openai list")
	}
	if _, err := Resolve(KindOAuth, decode(t, `[]`), Target{Provider: "codex", ModelID: "m"}); !errors.Is(err, ErrInvalid) {
		t.Fatal("list accepted as oauth map")
	}
}

func i64(v int64) *int64    { return &v }
func strp(v string) *string { return &v }
func boolp(v bool) *bool    { return &v }

func TestPropose(t *testing.T) {
	s := decode(t, openAISection)
	loc, _ := Resolve(KindOpenAI, s, openai("m1"))
	ref := Reference{ContextLimit: i64(1000), Name: strp(" Model One "), InputModalities: []string{"Text", "image"}, OutputModalities: []string{"text", "embedding"}, Reasoning: boolp(true), ReasoningKinds: []string{"effort"}, EffortValues: []string{"low", "HIGH"}}
	got := map[Field]Proposal{}
	for _, p := range Propose(KindOpenAI, s, loc, ref) {
		got[p.Field] = p
	}
	if p := got[FieldContext]; p.Status != StatusEqual {
		t.Fatalf("context: %+v", p)
	}
	if p := got[FieldDisplayName]; p.Status != StatusMissing || p.Proposed != "Model One" {
		t.Fatalf("name: %+v", p)
	}
	if p := got[FieldInputModalities]; p.Status != StatusMissing || !reflect.DeepEqual(p.Proposed, []any{"text", "image"}) {
		t.Fatalf("input: %+v", p)
	}
	if p := got[FieldOutputModalities]; p.Status != StatusUnavailable || !strings.Contains(p.Reason, "embedding") {
		t.Fatalf("output: %+v", p)
	}
	if p := got[FieldThinkingLevels]; p.Status != StatusMissing || !reflect.DeepEqual(p.Proposed, []any{"low", "high"}) {
		t.Fatalf("levels: %+v", p)
	}
	ref.ContextLimit = i64(2000)
	if p := Propose(KindOpenAI, s, loc, ref)[0]; p.Status != StatusDiffers || p.Current.(json.Number) != "1000" {
		t.Fatalf("differs: %+v", p)
	}
	for _, r := range []Reference{
		{Reasoning: boolp(false), ReasoningKinds: []string{"effort"}, EffortValues: []string{"low"}},
		{Reasoning: boolp(true), ReasoningKinds: []string{"budget_tokens"}},
		{Reasoning: boolp(true), ReasoningKinds: []string{"effort", "toggle"}, EffortValues: []string{"low"}},
		{Reasoning: boolp(true), ReasoningKinds: []string{"effort"}, EffortValues: []string{"ultra"}},
		{},
	} {
		for _, p := range Propose(KindOpenAI, s, loc, r) {
			if p.Field == FieldThinkingLevels && p.Status != StatusUnavailable {
				t.Fatalf("levels from %+v: %+v", r, p)
			}
			if p.Status != StatusUnavailable && p.Field != FieldThinkingLevels {
				t.Fatalf("invented %s from empty reference", p.Field)
			}
		}
	}
	oauth := decode(t, oauthSection)
	oloc, _ := Resolve(KindOAuth, oauth, Target{Provider: "codex", ModelID: "new"})
	ps := Propose(KindOAuth, oauth, oloc, Reference{ContextLimit: i64(5)})
	if len(ps) != 1 || ps[0].Status != StatusMissing {
		t.Fatalf("oauth: %+v", ps)
	}
}
