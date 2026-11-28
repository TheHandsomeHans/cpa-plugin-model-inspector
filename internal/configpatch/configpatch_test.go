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

// Shaped like GET /v8/management/config/api-keys/claude; values are synthetic.
const claudeSection = `[
 {"api-key": "SENTINEL-CLAUDE-1", "base-url": "https://example.invalid", "prefix": "team",
  "models": [{"name": "c-up", "alias": "c1", "x-unknown": true, "thinking": {"levels": ["low"]}}, {"name": "c2"}]},
 {"api-key": "SENTINEL-CLAUDE-2", "models": [{"name": "shared"}, {"name": "c3"}]},
 {"api-key": "SENTINEL-CLAUDE-3", "models": [{"name": "shared"}, {"name": "dup"}, {"name": "x", "alias": "dup"}]}
]`

func claude(model string) Target { return Target{Provider: "Claude", ModelID: model} }

func TestResolveAPIKeyFamily(t *testing.T) {
	s := decode(t, claudeSection)
	for _, tc := range []struct {
		target  Target
		wantErr error
		path    string
		errPart string
	}{
		{claude("c1"), nil, "api-keys.claude[0].models[alias=c1]", ""},
		{claude("team/c1"), nil, "api-keys.claude[0].models[alias=c1]", ""},
		{claude("c3"), nil, "api-keys.claude[1].models[name=c3]", ""},
		{claude("c-up"), ErrNotFound, "", "adding one would change routing"},
		{claude("team/c3"), ErrNotFound, "", ""}, // prefix belongs to group 0 only
		{claude("shared"), ErrAmbiguous, "", "several groups"},
		{claude("dup"), ErrAmbiguous, "", "several models"},
		{Target{Provider: "codex", ModelID: "c1"}, ErrNotFound, "", ""},
	} {
		loc, err := Resolve(KindClaude, s, tc.target)
		if tc.wantErr != nil {
			if !errors.Is(err, tc.wantErr) || !strings.Contains(err.Error(), tc.errPart) {
				t.Fatalf("%v: got %v", tc.target, err)
			}
			continue
		}
		if err != nil || loc.Path != tc.path || loc.Kind != KindClaude {
			t.Fatalf("%v: %+v %v", tc.target, loc, err)
		}
	}
	loc, _ := Resolve(KindClaude, s, claude("c1"))
	if name, alias := ModelNames(s, loc); name != "c-up" || alias != "c1" {
		t.Fatalf("model names: %q %q", name, alias)
	}
	if _, err := Resolve(KindXAI, decode(t, `{}`), Target{Provider: "xai", ModelID: "m"}); !errors.Is(err, ErrInvalid) {
		t.Fatal("object accepted as family list")
	}
	if _, err := Resolve(KindGemini, decode(t, `[{"models":[{"name":"g"}]}]`), Target{Provider: "gemini", ModelID: "g"}); err != nil {
		t.Fatalf("gemini: %v", err)
	}
}

func TestApplyAPIKeyFamily(t *testing.T) {
	s := decode(t, claudeSection)
	before := clone(s)
	cand, diff, err := Apply(KindClaude, s, []Change{
		{Target: claude("c1"), Field: FieldThinkingMin, Value: json.Number("0")},
		{Target: claude("c1"), Field: FieldThinkingDynamic, Value: true},
		{Target: claude("c2"), Field: FieldThinkingMax, Value: json.Number("32000")},
		{Target: claude("c3"), Field: FieldContext, Value: 200000},
	})
	if err != nil || len(diff) != 4 {
		t.Fatalf("%+v %v", diff, err)
	}
	raw, _ := json.Marshal(cand)
	out := string(raw)
	for _, want := range []string{`"SENTINEL-CLAUDE-1"`, `"SENTINEL-CLAUDE-2"`, `"SENTINEL-CLAUDE-3"`, `"x-unknown":true`, `"thinking":{"dynamic-allowed":true,"levels":["low"],"min":0}`, `"thinking":{"max":32000}`, `"max-context-length":200000`} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %s in %s", want, out)
		}
	}
	// Deleting the only thinking key removes the empty thinking object.
	undone, _, err := Apply(KindClaude, cand, []Change{
		{Target: claude("c1"), Field: FieldThinkingMin, Delete: true, Expect: 0},
		{Target: claude("c1"), Field: FieldThinkingDynamic, Delete: true, Expect: true},
		{Target: claude("c2"), Field: FieldThinkingMax, Delete: true, Expect: 32000},
		{Target: claude("c3"), Field: FieldContext, Delete: true},
	})
	if err != nil || !reflect.DeepEqual(undone, before) {
		raw, _ := json.Marshal(undone)
		t.Fatalf("undo: %v %s", err, raw)
	}
	if _, _, err := Apply(KindClaude, s, []Change{{Target: claude("c1"), Field: FieldInputModalities, Value: []any{"text"}}}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("modalities accepted for family: %v", err)
	}
	tampered := clone(cand)
	tampered.([]any)[0].(map[string]any)["api-key"] = "changed"
	if err := verify(KindClaude, s, tampered, []Change{{Target: claude("c1"), Field: FieldThinkingMin}}); !errors.Is(err, ErrUnexpectedDif) {
		t.Fatal("changed key not detected")
	}
}

func TestThinkingBudgetMinNotAboveMax(t *testing.T) {
	s := decode(t, openAISection)
	bad := []Change{{Target: openai("m1"), Field: FieldThinkingMin, Value: 32000}, {Target: openai("m1"), Field: FieldThinkingMax, Value: 10}}
	if _, _, err := Apply(KindOpenAI, s, bad); !errors.Is(err, ErrInvalid) {
		t.Fatalf("min > max accepted: %v", err)
	}
	good := []Change{{Target: openai("m1"), Field: FieldThinkingMin, Value: 10}, {Target: openai("m1"), Field: FieldThinkingMax, Value: 32000}}
	if _, _, err := Apply(KindOpenAI, s, good); err != nil {
		t.Fatalf("valid budget rejected: %v", err)
	}
	// A configured thinking object replaces the catalog profile in the core, so a
	// lone flag or a zero maximum would leave the model with a 0..0 budget.
	for _, partial := range [][]Change{
		{{Target: openai("m1"), Field: FieldThinkingZero, Value: true}},
		{{Target: openai("m1"), Field: FieldThinkingMin, Value: 10}},
		{{Target: openai("m1"), Field: FieldThinkingMax, Value: 0}},
	} {
		if _, _, err := Apply(KindOpenAI, s, partial); !errors.Is(err, ErrInvalid) {
			t.Fatalf("unusable thinking object accepted: %+v (%v)", partial, err)
		}
	}
	withLevels := []Change{{Target: openai("m1"), Field: FieldThinkingLevels, Value: []any{"low", "high"}}, {Target: openai("m1"), Field: FieldThinkingZero, Value: true}}
	if _, _, err := Apply(KindOpenAI, s, withLevels); err != nil {
		t.Fatalf("levels with a flag rejected: %v", err)
	}
}

func TestThinkingValueValidation(t *testing.T) {
	s := decode(t, openAISection)
	for _, c := range []Change{
		{Target: openai("m1"), Field: FieldThinkingMin, Value: -1},
		{Target: openai("m1"), Field: FieldThinkingMax, Value: 10_000_001},
		{Target: openai("m1"), Field: FieldThinkingMax, Value: 1.5},
		{Target: openai("m1"), Field: FieldThinkingMax, Value: "100"},
		{Target: openai("m1"), Field: FieldThinkingZero, Value: "true"},
		{Target: openai("m1"), Field: FieldThinkingZero, Value: 1},
		{Target: openai("m1"), Field: FieldThinkingDynamic, Value: nil},
	} {
		if _, _, err := Apply(KindOpenAI, s, []Change{c}); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%+v accepted: %v", c, err)
		}
	}
	// m3 already has thinking.min = 1; equal ints are a no-op.
	_, diff, err := Apply(KindOpenAI, s, []Change{{Target: openai("m3"), Field: FieldThinkingMin, Value: 1.0}, {Target: openai("m3"), Field: FieldThinkingZero, Value: false}})
	if err != nil || len(diff) != 1 || diff[0].Field != FieldThinkingZero {
		t.Fatalf("%+v %v", diff, err)
	}
	if n := len(Fields(KindOpenAI)); n != 9 {
		t.Fatalf("openai fields: %d", n)
	}
	for _, k := range APIKeyKinds {
		if n := len(Fields(k)); n != 7 {
			t.Fatalf("%s fields: %d", k, n)
		}
	}
}

func TestProposeBudget(t *testing.T) {
	s := decode(t, claudeSection)
	loc, _ := Resolve(KindClaude, s, claude("c2"))
	got := func(ref Reference) map[Field]Proposal {
		out := map[Field]Proposal{}
		for _, p := range Propose(KindClaude, s, loc, ref) {
			out[p.Field] = p
		}
		return out
	}
	ps := got(Reference{Reasoning: boolp(true), ReasoningKinds: []string{"budget_tokens"}, BudgetMin: i64(1024), BudgetMax: i64(32000)})
	if p := ps[FieldThinkingMin]; p.Status != StatusMissing || p.Proposed != int64(1024) {
		t.Fatalf("min: %+v", p)
	}
	if p := ps[FieldThinkingMax]; p.Status != StatusMissing || p.Proposed != int64(32000) {
		t.Fatalf("max: %+v", p)
	}
	for _, f := range []Field{FieldThinkingZero, FieldThinkingDynamic} {
		if p := ps[f]; p.Status != StatusUnavailable || p.Reason != "not stated by models.dev" {
			t.Fatalf("%s: %+v", f, p)
		}
	}
	if _, ok := ps[FieldInputModalities]; ok || len(ps) != 7 {
		t.Fatalf("family fields: %+v", ps)
	}
	for _, r := range []Reference{
		{ReasoningKinds: []string{"effort"}, BudgetMin: i64(1), BudgetMax: i64(2)},
		{ReasoningKinds: []string{"budget_tokens", "toggle"}, BudgetMin: i64(1), BudgetMax: i64(2)},
		{ReasoningKinds: []string{"budget"}, BudgetMin: i64(5), BudgetMax: i64(2)},
		{ReasoningKinds: []string{"budget"}, BudgetMin: i64(1), BudgetMax: i64(10_000_001)},
		{ReasoningKinds: []string{"budget"}},
	} {
		ps := got(r)
		if ps[FieldThinkingMax].Status != StatusUnavailable {
			t.Fatalf("max from %+v: %+v", r, ps[FieldThinkingMax])
		}
		if r.BudgetMin == nil || *r.BudgetMin != 1 || r.ReasoningKinds[0] != "budget" {
			if ps[FieldThinkingMin].Status != StatusUnavailable {
				t.Fatalf("min from %+v: %+v", r, ps[FieldThinkingMin])
			}
		}
	}
}

func groupIndex(i int) *int { return &i }

func pin(model string, group int, names ...any) Change {
	return Change{Target: claude(model), Field: FieldModels, Value: names, Group: groupIndex(group)}
}

func TestPinModels(t *testing.T) {
	s := decode(t, `[{"api-key":"SENTINEL-KEY-9","base-url":"https://example.invalid"},{"api-key":"SENTINEL-KEY-8","models":[{"name":"x"}]}]`)
	before := clone(s)
	cand, diff, err := Apply(KindClaude, s, []Change{pin("c1", 0, "c1", "c2")})
	if err != nil {
		t.Fatal(err)
	}
	if len(diff) != 1 || diff[0].Path != "api-keys.claude[0].models" || diff[0].Field != FieldModels || diff[0].Old != nil || diff[0].New != 2 {
		t.Fatalf("diff: %+v", diff)
	}
	raw, _ := json.Marshal(cand)
	if out := string(raw); !strings.Contains(out, `"models":[{"name":"c1"},{"name":"c2"}]`) || !strings.Contains(out, "SENTINEL-KEY-9") || !strings.Contains(out, "SENTINEL-KEY-8") {
		t.Fatalf("candidate: %s", out)
	}
	if !reflect.DeepEqual(s, before) {
		t.Fatal("input section was modified")
	}
	undone, udiff, err := Apply(KindClaude, cand, []Change{{Target: claude("c1"), Field: FieldModels, Delete: true, Expect: []any{"c1", "c2"}, Group: groupIndex(0)}})
	if err != nil || !reflect.DeepEqual(undone, before) || len(udiff) != 1 || udiff[0].Old != 2 || udiff[0].New != nil {
		t.Fatalf("undo: %v %+v", err, udiff)
	}
	// Pinning an empty list is allowed too: it is the same state as no list.
	if _, _, err := Apply(KindClaude, s, []Change{pin("c1", 0, "c1")}); err != nil {
		t.Fatal(err)
	}
	s2 := decode(t, `[{"api-key":"K","models":[]}]`)
	if _, _, err := Apply(KindClaude, s2, []Change{pin("c1", 0, "c1")}); err != nil {
		t.Fatalf("empty list: %v", err)
	}
}

func TestPinModelsWithFieldChangeInSameBatch(t *testing.T) {
	s := decode(t, `[{"api-key":"K","base-url":"https://example.invalid"}]`)
	cand, diff, err := Apply(KindClaude, s, []Change{
		{Target: claude("c1"), Field: FieldDisplayName, Value: "C One"},
		pin("c1", 0, "c1"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(diff) != 2 {
		t.Fatalf("diff: %+v", diff)
	}
	raw, _ := json.Marshal(cand)
	if out := string(raw); !strings.Contains(out, `"models":[{"display-name":"C One","name":"c1"}]`) {
		t.Fatalf("candidate: %s", out)
	}
	// Model pins are processed first, so the model list is unpinned in a batch
	// of its own, after the display name on the entry is removed.
	named, _, err := Apply(KindClaude, cand, []Change{{Target: claude("c1"), Field: FieldDisplayName, Delete: true, Expect: "C One"}})
	if err != nil {
		t.Fatalf("undo display-name: %v", err)
	}
	undone, _, err := Apply(KindClaude, named, []Change{{Target: claude("c1"), Field: FieldModels, Delete: true, Expect: []any{"c1"}, Group: groupIndex(0)}})
	if err != nil || !reflect.DeepEqual(undone, s) {
		t.Fatalf("undo: %v", err)
	}
	if _, _, err := Apply(KindClaude, cand, []Change{{Target: claude("c1"), Field: FieldModels, Delete: true, Expect: []any{"c1"}, Group: groupIndex(0)}}); !errors.Is(err, ErrPrecondition) {
		t.Fatalf("unpin with a field left on the entry: %v", err)
	}
}

func TestPinModelsRefused(t *testing.T) {
	s := decode(t, `[{"api-key":"K1","models":[{"name":"x"}]},{"api-key":"K2"}]`)
	for _, tc := range []struct {
		name    string
		kind    Kind
		section any
		change  Change
		want    error
	}{
		{"models exist", KindClaude, s, pin("x", 0, "y"), ErrPrecondition},
		{"codex", KindCodex, decode(t, `[{"api-key":"K"}]`), Change{Target: Target{Provider: "codex", ModelID: "m"}, Field: FieldModels, Value: []any{"m"}, Group: groupIndex(0)}, ErrInvalid},
		{"openai", KindOpenAI, decode(t, openAISection), Change{Target: openai("m1"), Field: FieldModels, Value: []any{"m"}, Group: groupIndex(0)}, ErrInvalid},
		{"oauth", KindOAuth, decode(t, oauthSection), Change{Target: Target{Provider: "codex", ModelID: "gpt-x"}, Field: FieldModels, Value: []any{"m"}, Group: groupIndex(0)}, ErrInvalid},
		{"wrong provider", KindClaude, decode(t, `[{"api-key":"K"}]`), Change{Target: Target{Provider: "gemini", ModelID: "m"}, Field: FieldModels, Value: []any{"m"}, Group: groupIndex(0)}, ErrInvalid},
		{"no group", KindClaude, decode(t, `[{"api-key":"K"}]`), Change{Target: claude("m"), Field: FieldModels, Value: []any{"m"}}, ErrInvalid},
		{"group out of range", KindClaude, decode(t, `[{"api-key":"K"}]`), pin("m", 1, "m"), ErrInvalid},
		{"group not object", KindClaude, decode(t, `["K"]`), pin("m", 0, "m"), ErrInvalid},
		{"models not a list", KindClaude, decode(t, `[{"api-key":"K","models":"x"}]`), pin("m", 0, "m"), ErrPrecondition},
		{"empty list", KindClaude, decode(t, `[{"api-key":"K"}]`), pin("m", 0), ErrInvalid},
		{"duplicate", KindClaude, decode(t, `[{"api-key":"K"}]`), pin("m", 0, "a", "a"), ErrInvalid},
		{"non-string", KindClaude, decode(t, `[{"api-key":"K"}]`), pin("m", 0, "a", 1.0), ErrInvalid},
		{"empty name", KindClaude, decode(t, `[{"api-key":"K"}]`), pin("m", 0, " "), ErrInvalid},
		{"control char", KindClaude, decode(t, `[{"api-key":"K"}]`), pin("m", 0, "a\nb"), ErrInvalid},
		{"too long", KindClaude, decode(t, `[{"api-key":"K"}]`), pin("m", 0, strings.Repeat("a", 257)), ErrInvalid},
		{"delete with value", KindClaude, decode(t, `[{"api-key":"K","models":[{"name":"m"}]}]`), Change{Target: claude("m"), Field: FieldModels, Delete: true, Value: []any{"m"}, Expect: []any{"m"}, Group: groupIndex(0)}, ErrInvalid},
		{"delete without absent list", KindClaude, decode(t, `[{"api-key":"K"}]`), Change{Target: claude("m"), Field: FieldModels, Delete: true, Expect: []any{"m"}, Group: groupIndex(0)}, ErrPrecondition},
	} {
		if _, _, err := Apply(tc.kind, tc.section, []Change{tc.change}); !errors.Is(err, tc.want) {
			t.Fatalf("%s: got %v want %v", tc.name, err, tc.want)
		}
	}
	if _, _, err := Apply(KindClaude, s, []Change{pin("x", 0, "y")}); !errors.Is(err, ErrPrecondition) {
		t.Fatalf("existing list overwritten: %v", err)
	}
}

func TestUnpinRefusedWhenListEdited(t *testing.T) {
	s := decode(t, `[{"api-key":"K"}]`)
	cand, _, err := Apply(KindClaude, s, []Change{pin("c1", 0, "c1", "c2")})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := Apply(KindClaude, cand, []Change{{Target: claude("c1"), Field: FieldModels, Value: []any{"c1"}, Group: groupIndex(0)}}); !errors.Is(err, ErrPrecondition) {
		t.Fatalf("existing list overwritten: %v", err)
	}
	for _, expect := range []any{[]any{"c1"}, []any{"c2", "c1"}, []any{"c1", "c2", "c3"}, "c1"} {
		_, _, err := Apply(KindClaude, cand, []Change{{Target: claude("c1"), Field: FieldModels, Delete: true, Expect: expect, Group: groupIndex(0)}})
		if !errors.Is(err, ErrPrecondition) && !errors.Is(err, ErrInvalid) {
			t.Fatalf("expect %v: %v", expect, err)
		}
	}
	// A hand-edited entry with extra keys is not the list that was pinned.
	cand2 := decode(t, `[{"api-key":"K","models":[{"name":"c1","alias":"a"}]}]`)
	if _, _, err := Apply(KindClaude, cand2, []Change{{Target: claude("c1"), Field: FieldModels, Delete: true, Expect: []any{"c1"}, Group: groupIndex(0)}}); !errors.Is(err, ErrPrecondition) {
		t.Fatalf("extra key: %v", err)
	}
}

func TestPinModelsOncePerGroup(t *testing.T) {
	s := decode(t, `[{"api-key":"K"}]`)
	if _, _, err := Apply(KindClaude, s, []Change{pin("c1", 0, "c1"), pin("c2", 0, "c2")}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("two pins: %v", err)
	}
}
