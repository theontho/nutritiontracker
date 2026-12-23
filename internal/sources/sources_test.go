package sources

import (
	"slices"
	"testing"
)

func TestSourceRegistry(t *testing.T) {
	if len(FoodSources) != 18 {
		t.Fatalf("expected 18 food sources, got %d", len(FoodSources))
	}
	if Tier("custom") != 0 {
		t.Fatalf("expected custom tier 0, got %d", Tier("custom"))
	}
	if Tier("usda_fndds") != 1 {
		t.Fatalf("expected usda_fndds tier 1, got %d", Tier("usda_fndds"))
	}
	if Tier("nonexistent") != UnknownTier {
		t.Fatalf("expected unknown tier %d, got %d", UnknownTier, Tier("nonexistent"))
	}
	if ResolveFilter("") != nil || ResolveFilter("all") != nil {
		t.Fatal("empty and all should resolve to nil")
	}
	usda := ResolveFilter("usda")
	if !slices.Contains(usda, "usda_fndds") || !slices.Contains(usda, "usda_branded") || len(usda) != 5 {
		t.Fatalf("unexpected usda expansion: %v", usda)
	}
	single := ResolveFilter("cofid")
	if len(single) != 1 || single[0] != "cofid" {
		t.Fatalf("unexpected cofid expansion: %v", single)
	}
}
