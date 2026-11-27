package hostplugin

import (
	"context"
	"os"
	"testing"
	"time"

	"cpa-model-inspector/internal/matching"
)

// This opt-in check makes one public request and must not use real credentials.
func TestLiveReferenceCatalog(t *testing.T) {
	if os.Getenv("INSPECTOR_LIVE_REFERENCE") != "1" {
		t.Skip("live reference test not requested")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	doc, err := fetchDocument(ctx)
	if err != nil {
		t.Fatalf("public catalog download failed: %v", err)
	}
	result, err := lookupReference(doc, "anthropic", "claude-opus-5-5")
	if err != nil {
		t.Fatalf("public reference lookup failed: %v", err)
	}
	if result.Source.Origin != "https://models.dev/api.json" || result.ProviderID != "anthropic" || result.ModelID != "claude-opus-5-5" || result.Source.Bytes == 0 {
		t.Fatal("unexpected reference identity or provenance")
	}
	// The first-party table must only name providers that exist in the catalog.
	for _, id := range matching.DefaultOptions().FirstParty {
		if _, ok := doc.Provider(id); !ok {
			t.Errorf("first-party provider %q missing from live catalog", id)
		}
	}
	if got := matching.Match(doc, "claude", "claude-opus-5-5", matching.DefaultOptions()); got.Status != matching.Exact || got.Match.ProviderID != "anthropic" {
		t.Errorf("live match: %+v", got)
	}
}
