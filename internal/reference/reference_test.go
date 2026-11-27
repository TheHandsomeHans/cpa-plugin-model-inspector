package reference

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var fixtureNow = time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)

const fixtureOrigin = "https://models.dev/api.json"

func loadFixture(t *testing.T) *Document {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", "api_fixture.json"))
	if err != nil {
		t.Fatalf("open fixture: %v", err)
	}
	defer f.Close()
	doc, err := Parse(f, ParseOptions{RetrievedAt: fixtureNow.Add(-time.Hour), Now: fixtureNow})
	if err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	return doc
}

func parseString(t *testing.T, body string) (*Document, error) {
	t.Helper()
	return Parse(strings.NewReader(body), ParseOptions{Now: fixtureNow})
}

func mustModel(t *testing.T, doc *Document, providerID, modelID string) Model {
	t.Helper()
	m, err := doc.Model(providerID, modelID)
	if err != nil {
		t.Fatalf("model %s/%s: %v", providerID, modelID, err)
	}
	return m
}

func TestParseFixtureSource(t *testing.T) {
	doc := loadFixture(t)
	src := doc.Source()
	if src.Origin != fixtureOrigin {
		t.Fatalf("origin = %q", src.Origin)
	}
	if src.Bytes == 0 || len(src.SHA256) != 64 {
		t.Fatalf("bytes=%d sha=%q", src.Bytes, src.SHA256)
	}
	if !src.RetrievedAt.Equal(fixtureNow.Add(-time.Hour)) {
		t.Fatalf("retrieved at = %v", src.RetrievedAt)
	}
	provs := doc.Providers()
	if len(provs) != 2 || provs[0].ID != "alpha" || provs[1].ID != "beta" {
		t.Fatalf("providers = %+v", provs)
	}
	if provs[0].Name.Value != "Alpha Fixture Gateway" || !provs[0].Name.Present {
		t.Fatalf("provider name = %+v", provs[0].Name)
	}
	if provs[0].ModelCount != 6 {
		t.Fatalf("alpha model count = %d", provs[0].ModelCount)
	}
	if _, ok := doc.Provider("Alpha"); ok {
		t.Fatal("provider lookup must be case sensitive")
	}
}

func TestModelFieldsAndSeparateLimits(t *testing.T) {
	doc := loadFixture(t)
	m := mustModel(t, doc, "alpha", "chat-mini")

	if m.ContextLimit.Value != 200000 || m.InputLimit.Value != 180000 || m.OutputLimit.Value != 8192 {
		t.Fatalf("limits not separated: %+v %+v %+v", m.ContextLimit, m.InputLimit, m.OutputLimit)
	}
	if !m.ContextLimit.Present || !m.InputLimit.Present || !m.OutputLimit.Present {
		t.Fatal("limits should be marked present")
	}
	if m.CanonicalModelID.Value != "vendor/chat-mini" {
		t.Fatalf("canonical = %+v", m.CanonicalModelID)
	}
	if !m.ToolCall.Present || !m.ToolCall.Value {
		t.Fatalf("tool_call = %+v", m.ToolCall)
	}
	if !m.StructuredOutput.Present || m.StructuredOutput.Value {
		t.Fatalf("structured_output false must be present and false: %+v", m.StructuredOutput)
	}
	if !m.Reasoning.Present || !m.Reasoning.Value {
		t.Fatalf("reasoning = %+v", m.Reasoning)
	}
	if got := m.InputModalities.Value; len(got) != 2 || got[0] != "text" || got[1] != "image" {
		t.Fatalf("input modalities = %v", got)
	}
	if got := m.OutputModalities.Value; len(got) != 1 || got[0] != "text" {
		t.Fatalf("output modalities = %v", got)
	}
	if m.Status.Value != "deprecated" || m.Type.Value != "chat" {
		t.Fatalf("status/type = %+v %+v", m.Status, m.Type)
	}
	if !m.ReasoningOptions.Present || len(m.ReasoningOptions.Value) != 1 {
		t.Fatalf("reasoning options = %+v", m.ReasoningOptions)
	}
	opt := m.ReasoningOptions.Value[0]
	if opt.Kind != "effort" || !opt.Values.Present || len(opt.Values.Value) != 2 || opt.Values.Value[1] != "high" {
		t.Fatalf("effort option = %+v", opt)
	}
	if opt.Min.Present || opt.Max.Present {
		t.Fatalf("effort option must not invent budget bounds: %+v", opt)
	}
	if !m.Attachment.Present || !m.Attachment.Value {
		t.Fatalf("attachment = %+v", m.Attachment)
	}
}

func TestAbsentFieldsStayAbsent(t *testing.T) {
	doc := loadFixture(t)
	m := mustModel(t, doc, "alpha", "plain")

	if m.InputLimit.Present {
		t.Fatal("limit.input must stay absent, not zero")
	}
	if m.Reasoning.Present || m.ToolCall.Present || m.StructuredOutput.Present || m.Temperature.Present {
		t.Fatal("absent booleans must stay absent")
	}
	if m.Family.Present || m.Status.Present || m.Type.Present || m.CanonicalModelID.Present {
		t.Fatal("absent strings must stay absent")
	}
	if m.ReasoningOptions.Present {
		t.Fatal("absent reasoning_options must stay absent")
	}
	// False and 0 remain distinguishable from absent.
	shared := mustModel(t, doc, "alpha", "shared-id")
	if !shared.Reasoning.Present || shared.Reasoning.Value {
		t.Fatalf("explicit false reasoning = %+v", shared.Reasoning)
	}
	if !shared.ToolCall.Present || shared.ToolCall.Value {
		t.Fatalf("explicit false tool_call = %+v", shared.ToolCall)
	}
	zero := mustModel(t, doc, "alpha", "zero-limit")
	if !zero.ContextLimit.Present || zero.ContextLimit.Value != 0 {
		t.Fatalf("explicit zero context = %+v", zero.ContextLimit)
	}
	if !zero.InputModalities.Present || len(zero.InputModalities.Value) != 0 {
		t.Fatalf("explicit empty list = %+v", zero.InputModalities)
	}
}

func TestBudgetReasoningKeepsNativeSemantics(t *testing.T) {
	doc := loadFixture(t)
	m := mustModel(t, doc, "alpha", "budget-model")
	if len(m.ReasoningOptions.Value) != 1 {
		t.Fatalf("options = %+v", m.ReasoningOptions.Value)
	}
	opt := m.ReasoningOptions.Value[0]
	if opt.Kind != "budget_tokens" {
		t.Fatalf("kind = %q", opt.Kind)
	}
	if !opt.Min.Present || opt.Min.Value != 1024 || !opt.Max.Present || opt.Max.Value != 63999 {
		t.Fatalf("budget bounds = %+v", opt)
	}
	if opt.Values.Present {
		t.Fatal("budget option must not invent effort levels")
	}
}

func TestUnmodeledFieldsAreIgnoredNotInvented(t *testing.T) {
	doc := loadFixture(t)
	m := mustModel(t, doc, "alpha", "ignored-fields")
	if !m.Attachment.Present || m.Attachment.Value {
		t.Fatalf("attachment = %+v", m.Attachment)
	}
	if m.ContextLimit.Value != 64000 || m.OutputLimit.Value != 2048 {
		t.Fatalf("limits = %+v %+v", m.ContextLimit, m.OutputLimit)
	}
}

func TestProviderBoundSelection(t *testing.T) {
	doc := loadFixture(t)

	if _, err := doc.Model("", "shared-id"); !errors.Is(err, ErrProviderRequired) {
		t.Fatalf("empty provider must be rejected, got %v", err)
	}
	alpha := mustModel(t, doc, "alpha", "shared-id")
	beta := mustModel(t, doc, "beta", "shared-id")
	if alpha.ContextLimit.Value != 32000 || beta.ContextLimit.Value != 200000 {
		t.Fatalf("provider binding lost: %d vs %d", alpha.ContextLimit.Value, beta.ContextLimit.Value)
	}
	if alpha.ProviderID != "alpha" || beta.ProviderID != "beta" {
		t.Fatalf("provider IDs = %q %q", alpha.ProviderID, beta.ProviderID)
	}

	occ := doc.Occurrences("shared-id")
	if len(occ) != 2 || occ[0].ID != "alpha" || occ[1].ID != "beta" {
		t.Fatalf("occurrences = %+v", occ)
	}
	if got := doc.Occurrences("beta-only-missing"); got != nil {
		t.Fatalf("unexpected occurrences: %+v", got)
	}
}

func TestNoAliasFuzzyOrLatestHeuristic(t *testing.T) {
	doc := loadFixture(t)
	cases := []struct{ provider, model string }{
		{"alpha", "chat-mini-latest"},
		{"alpha", "CHAT-MINI"},
		{"alpha", " chat-mini"},
		{"alpha", "chat-mini "},
		{"alpha", "chat-mini*"},
		{"alpha", "vendor/chat-mini"},
		{"alpha", "chat"},
		{"alpha", ""},
		{"Alpha", "chat-mini"},
		{"gamma", "chat-mini"},
	}
	for _, c := range cases {
		if _, err := doc.Model(c.provider, c.model); !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrProviderRequired) {
			t.Errorf("unexpected success for %q/%q: %v", c.provider, c.model, err)
		}
	}
	if got := doc.Occurrences("chat-mini"); len(got) != 1 || got[0].ID != "alpha" {
		t.Fatalf("canonical id must not create extra matches: %+v", got)
	}
}

func TestModelIsImmutableSnapshot(t *testing.T) {
	doc := loadFixture(t)
	first := mustModel(t, doc, "alpha", "chat-mini")
	first.InputModalities.Value[0] = "mutated"
	first.ReasoningOptions.Value[0].Values.Value[0] = "mutated"
	second := mustModel(t, doc, "alpha", "chat-mini")
	if second.InputModalities.Value[0] != "text" {
		t.Fatal("document exposed mutable modality slice")
	}
	if second.ReasoningOptions.Value[0].Values.Value[0] != "low" {
		t.Fatal("document exposed mutable reasoning option slice")
	}
}

func TestNilDocument(t *testing.T) {
	var doc *Document
	if _, err := doc.Model("alpha", "chat-mini"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("nil document model: %v", err)
	}
	if doc.Providers() != nil || doc.Occurrences("x") != nil {
		t.Fatal("nil document must return empty results")
	}
	if _, ok := doc.Provider("alpha"); ok {
		t.Fatal("nil document must not report providers")
	}
}
