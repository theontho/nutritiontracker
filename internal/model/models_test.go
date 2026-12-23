package model

import (
	"encoding/json"
	"testing"
)

func TestNutrientsPer100RoundTripAndFlatFoodOut(t *testing.T) {
	if len(NutrientFields) != 174 {
		t.Fatalf("expected 174 nutrient fields, got %d", len(NutrientFields))
	}
	var n NutrientsPer100
	if len(n.FieldPtrs()) != len(NutrientFields) {
		t.Fatalf("FieldPtrs length %d != NutrientFields length %d", len(n.FieldPtrs()), len(NutrientFields))
	}

	for i, name := range NutrientFields {
		v := float64(i + 1)
		if !n.SetFloat(name, v) {
			t.Fatalf("SetFloat failed for %s", name)
		}
		got := n.Get(name)
		if got == nil || *got != v {
			t.Fatalf("Get(%s) = %v, want %v", name, got, v)
		}
	}
	if n.CountPopulated() != 174 {
		t.Fatalf("expected 174 populated, got %d", n.CountPopulated())
	}

	food := FoodOut{
		ID:              42,
		Source:          "custom",
		Name:            "Test Chicken",
		BaseQuantity:    100,
		BaseUnit:        "g",
		AllergensTags:   []string{},
		DietaryTags:     []string{},
		CategoriesTags:  []string{},
		LabelsTags:      []string{},
		CountriesTags:   []string{},
		NutrientsPer100: n,
	}
	raw, err := json.Marshal(food)
	if err != nil {
		t.Fatal(err)
	}
	var flat map[string]any
	if err := json.Unmarshal(raw, &flat); err != nil {
		t.Fatal(err)
	}
	for _, name := range NutrientFields {
		if _, ok := flat[name]; !ok {
			t.Fatalf("FoodOut JSON missing flattened nutrient key %q", name)
		}
	}
	if _, hasNested := flat["NutrientsPer100"]; hasNested {
		t.Fatal("FoodOut JSON should not have nested NutrientsPer100 key")
	}
}

func TestMoodStateLegacyUpgradeAndValidation(t *testing.T) {
	var legacy MoodState
	if err := json.Unmarshal([]byte(`{"primary":"happy","secondary":"calm","intensity":3}`), &legacy); err != nil {
		t.Fatalf("legacy unmarshal failed: %v", err)
	}
	if legacy.Version != 2 || legacy.Pleasantness != 2 || legacy.Energy != 1 || legacy.DimensionSource != "legacy_inferred" {
		t.Fatalf("unexpected legacy upgrade: %+v", legacy)
	}
	if len(legacy.Labels) != 2 || legacy.Labels[0].Category != "happy" || legacy.Labels[1].Category != "calm" {
		t.Fatalf("unexpected legacy labels: %+v", legacy.Labels)
	}

	var dup MoodState
	if err := json.Unmarshal([]byte(`{"pleasantness":1,"energy":0,"context_tags":["Work","work"]}`), &dup); err == nil {
		t.Fatal("expected duplicate case-insensitive context_tags error")
	}
}

func TestDiaryEntryUpdateOptionalValidation(t *testing.T) {
	var partial DiaryEntryUpdate
	if err := json.Unmarshal([]byte(`{"custom_quantity":2}`), &partial); err != nil {
		t.Fatal(err)
	}
	if _, err := partial.Validate(); err == nil {
		t.Fatal("expected error when only custom_quantity is provided")
	}

	var clearBoth DiaryEntryUpdate
	if err := json.Unmarshal([]byte(`{"custom_quantity":null,"custom_unit_name":null}`), &clearBoth); err != nil {
		t.Fatal(err)
	}
	if !clearBoth.CustomQuantity.Set || clearBoth.CustomQuantity.Valid {
		t.Fatal("expected explicit null on custom_quantity")
	}
	if _, err := clearBoth.Validate(); err != nil {
		t.Fatalf("clearing both custom unit fields should be valid: %v", err)
	}

	var mismatch DiaryEntryUpdate
	if err := json.Unmarshal([]byte(`{"date":"2026-08-15","eaten_at":"2026-08-16T08:00:00-07:00"}`), &mismatch); err != nil {
		t.Fatal(err)
	}
	if _, err := mismatch.Validate(); err == nil {
		t.Fatal("expected error when date does not match eaten_at local date")
	}
}
