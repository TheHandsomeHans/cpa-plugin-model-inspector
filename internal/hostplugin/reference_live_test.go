package hostplugin

import (
	"context"
	"os"
	"testing"
	"time"
)

// This opt-in check makes one public request and must not use real credentials.
func TestLiveReferenceCatalog(t *testing.T) {
	if os.Getenv("INSPECTOR_LIVE_REFERENCE") != "1" {
		t.Skip("live reference test not requested")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	result, err := fetchReference(ctx, "anthropic", "claude-opus-5-5")
	if err != nil {
		t.Fatalf("public reference lookup failed: %v", err)
	}
	if result.Source.Origin != "https://models.dev/api.json" || result.ProviderID != "anthropic" || result.ModelID != "claude-opus-5-5" || result.Source.Bytes == 0 {
		t.Fatal("unexpected reference identity or provenance")
	}
}
