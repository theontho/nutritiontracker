package provider

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"testing"

	"github.com/theontho/nutritiontracker/internal/db"
	"github.com/theontho/nutritiontracker/internal/model"
)

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	conn, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := db.InitSchema(context.Background(), conn, 1); err != nil {
		t.Fatalf("init schema: %v", err)
	}
	if err := db.EnsureFTS(context.Background(), conn); err != nil {
		t.Fatalf("ensure fts: %v", err)
	}
	return conn
}

func assertFloatPtrApprox(t *testing.T, label string, got *float64, want, tol float64) {
	t.Helper()
	if got == nil {
		t.Fatalf("%s: got nil, want %v", label, want)
	}
	if math.Abs(*got-want) > tol {
		t.Fatalf("%s: got %v, want %v (tol %v)", label, *got, want, tol)
	}
}

func TestParseNumeric(t *testing.T) {
	tests := []struct {
		name    string
		input   any
		wantNil bool
		want    float64
	}{
		{"nil", nil, true, 0},
		{"empty", "", true, 0},
		{"spaces", "   ", true, 0},
		{"unknown_N", "N", true, 0},
		{"dash", "-", true, 0},
		{"null_str", "NULL", true, 0},
		{"na", "n/a", true, 0},
		{"trace_Tr", "Tr", false, 0},
		{"trace_lower", "trace", false, 0},
		{"below_limit", "<0.1", false, 0},
		{"below_limit_comma", "< 0,5", false, 0},
		{"below_limit_invalid", "<abc", true, 0},
		{"paren_estimate", "(0.07)", false, 0.07},
		{"comma_decimal", "12,5", false, 12.5},
		{"thousands_comma", "1,234.5", false, 1234.5},
		{"int", 42, false, 42},
		{"float64", 3.14, false, 3.14},
		{"json_number", json.Number("9.25"), false, 9.25},
		{"nan", math.NaN(), true, 0},
		{"pos_inf", math.Inf(1), true, 0},
		{"neg_inf", math.Inf(-1), true, 0},
		{"str_nan", "NaN", true, 0},
		{"str_inf", "Inf", true, 0},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseNumeric(tc.input)
			if tc.wantNil {
				if got != nil {
					t.Fatalf("ParseNumeric(%v) = %v, want nil", tc.input, *got)
				}
				return
			}
			assertFloatPtrApprox(t, tc.name, got, tc.want, 1e-9)
		})
	}
}

func TestConvertMassUnit(t *testing.T) {
	got, err := ConvertMassUnit(0.041, "g", "mg")
	if err != nil || math.Abs(got-41.0) > 1e-9 {
		t.Fatalf("0.041 g -> mg = %v, %v", got, err)
	}
	got, err = ConvertMassUnit(0.0000025, "g", "ug")
	if err != nil || math.Abs(got-2.5) > 1e-9 {
		t.Fatalf("0.0000025 g -> ug = %v, %v", got, err)
	}
	got, err = ConvertMassUnit(15, "\u00b5g", "ug")
	if err != nil || math.Abs(got-15.0) > 1e-9 {
		t.Fatalf("15 µg -> ug = %v, %v", got, err)
	}
	got, err = ConvertMassUnit(539, "kcal", "kcal")
	if err != nil || got != 539 {
		t.Fatalf("539 kcal -> kcal = %v, %v", got, err)
	}
	if _, err := ConvertMassUnit(100, "kcal", "g"); err == nil {
		t.Fatal("expected error converting kcal to g")
	}
	if _, err := ConvertMassUnit(100, "oz", "g"); err == nil {
		t.Fatal("expected error for unsupported mass unit")
	}
}

func TestFoodUpserterPreservesOwnershipAndRebuildsFTS(t *testing.T) {
	ctx := context.Background()
	conn := openTestDB(t)

	// Insert an existing owned private food with source_code.
	ownerID := int64(1)
	existing := model.FoodCreate{
		Source:     "cronometer_custom",
		SourceCode: StrPtr("c-1"),
		IsPrivate:  true,
		Name:       "My Protein Shake",
		BaseUnit:   "g",
		Nutrients: model.NutrientsPer100{
			CaloriesKcal: FloatPtr(120),
			ProteinG:     FloatPtr(20),
		},
	}
	id1, updated1, err := UpsertFood(ctx, conn, &existing, &ownerID)
	if err != nil {
		t.Fatalf("initial upsert: %v", err)
	}
	if updated1 {
		t.Fatal("expected first upsert to report updated=false")
	}

	// Re-import the same (source, source_code) with DisableFTS=true and no owner/private flag.
	upserter, err := NewFoodUpserter(ctx, conn, ImportOptions{
		BatchSize:  2,
		DisableFTS: true,
	})
	if err != nil {
		t.Fatalf("NewFoodUpserter: %v", err)
	}

	refreshed := model.FoodCreate{
		Source:         "cronometer_custom",
		SourceCode:     StrPtr("c-1"),
		IsPrivate:      false, // should NOT overwrite existing is_private=1
		Name:           "My Protein Shake v2",
		CategoriesTags: []string{"shakes"},
		BaseUnit:       "g",
		Nutrients: model.NutrientsPer100{
			CaloriesKcal: FloatPtr(130),
			ProteinG:     FloatPtr(24),
		},
	}
	id2, updated2, err := upserter.Upsert(ctx, &refreshed)
	if err != nil {
		t.Fatalf("second upsert: %v", err)
	}
	if !updated2 || id2 != id1 {
		t.Fatalf("expected conflict update on id %d, got id=%d updated=%v", id1, id2, updated2)
	}

	secondFood := model.FoodCreate{
		Source:     "cofid",
		SourceCode: StrPtr("13-145"),
		Name:       "Ackee Canned",
		BaseUnit:   "g",
		Nutrients: model.NutrientsPer100{
			CaloriesKcal: FloatPtr(151),
		},
	}
	if _, updated, err := upserter.Upsert(ctx, &secondFood); err != nil || updated {
		t.Fatalf("insert second food: updated=%v err=%v", updated, err)
	}

	if err := upserter.Close(ctx); err != nil {
		t.Fatalf("Close upserter: %v", err)
	}

	// Verify ownership & privacy preserved, nutrients updated.
	var (
		gotOwner   sql.NullInt64
		gotPrivate int
		gotName    string
		gotProt    float64
		gotTags    string
	)
	if err := conn.QueryRow(
		"SELECT owner_user_id, is_private, name, protein_g, categories_tags FROM foods WHERE id = ?",
		id1,
	).Scan(&gotOwner, &gotPrivate, &gotName, &gotProt, &gotTags); err != nil {
		t.Fatalf("query updated food: %v", err)
	}
	if !gotOwner.Valid || gotOwner.Int64 != 1 {
		t.Fatalf("expected owner_user_id=1 preserved, got %+v", gotOwner)
	}
	if gotPrivate != 1 {
		t.Fatalf("expected is_private=1 preserved, got %d", gotPrivate)
	}
	if gotName != "My Protein Shake v2" || gotProt != 24 || gotTags != `["shakes"]` {
		t.Fatalf("unexpected updated fields: name=%q prot=%v tags=%s", gotName, gotProt, gotTags)
	}

	// Verify FTS was rebuilt cleanly after DisableFTS bulk import.
	var ftsCount int
	if err := conn.QueryRow(
		"SELECT COUNT(*) FROM foods_fts WHERE foods_fts MATCH '\"ackee\"*'",
	).Scan(&ftsCount); err != nil {
		t.Fatalf("query foods_fts: %v", err)
	}
	if ftsCount != 1 {
		t.Fatalf("expected 1 FTS match for 'ackee', got %d", ftsCount)
	}
}

func TestAllProviderNutrientFieldMapsMatchModelSchema(t *testing.T) {
	for id, field := range USDANutrientMap {
		if _, ok := model.NutrientFieldIndex[field]; !ok {
			t.Errorf("USDANutrientMap[%d] references unknown field %q", id, field)
		}
	}
	for field := range OFFNutrientMap {
		if _, ok := model.NutrientFieldIndex[field]; !ok {
			t.Errorf("OFFNutrientMap references unknown field %q", field)
		}
	}
	for field := range CronometerFieldNutrients {
		if _, ok := model.NutrientFieldIndex[field]; !ok {
			t.Errorf("CronometerFieldNutrients references unknown field %q", field)
		}
	}
	for field := range CoFIDFieldCodes {
		if _, ok := model.NutrientFieldIndex[field]; !ok {
			t.Errorf("CoFIDFieldCodes references unknown field %q", field)
		}
	}
	for field := range AFCDFieldHeaders {
		if _, ok := model.NutrientFieldIndex[field]; !ok {
			t.Errorf("AFCDFieldHeaders references unknown field %q", field)
		}
	}
	for field := range CNFFieldNutrients {
		if _, ok := model.NutrientFieldIndex[field]; !ok {
			t.Errorf("CNFFieldNutrients references unknown field %q", field)
		}
	}
	for field := range FridaFieldParameters {
		if _, ok := model.NutrientFieldIndex[field]; !ok {
			t.Errorf("FridaFieldParameters references unknown field %q", field)
		}
	}
}
