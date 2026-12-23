package provider

import (
	"archive/zip"
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNormalizeUSDAFood(t *testing.T) {
	raw := USDAFoodRecord{
		FDCID:       12345,
		Description: "Banana, raw",
		FoodNutrients: []USDAFoodNutrient{
			{NutrientID: 1008, Value: FloatPtr(89)},
			{NutrientID: 1003, Value: FloatPtr(1.1)},
			{NutrientID: 1005, Value: FloatPtr(22.8)},
			{NutrientID: 1004, Value: FloatPtr(0.3)},
			{NutrientID: 1057, Value: FloatPtr(1.2)},
			{NutrientID: 1166, Value: FloatPtr(0.07)},
			{NutrientID: 1176, Value: FloatPtr(0.2)},
			{NutrientID: 1103, Value: FloatPtr(1.1)},
			{NutrientID: 1105, Value: FloatPtr(12.0)},
			{NutrientID: 1107, Value: FloatPtr(26.0)},
			{NutrientID: 1111, Value: FloatPtr(0.4)},
			{NutrientID: 1112, Value: FloatPtr(1.5)},
			{NutrientID: 1126, Value: FloatPtr(0.8)},
			{NutrientID: 1242, Value: FloatPtr(1.25)},
			{NutrientID: 1183, Value: FloatPtr(2.0)},
			{NutrientID: 1190, Value: FloatPtr(19.0)},
			{NutrientID: 1194, Value: FloatPtr(3.0)},
			{NutrientID: 1051, Value: FloatPtr(74.9)},
			{NutrientID: 1010, Value: FloatPtr(2.4)},
			{NutrientID: 1082, Value: FloatPtr(0.7)},
			{NutrientID: 1099, Value: FloatPtr(2.2)},
			{NutrientID: 1102, Value: FloatPtr(4.0)},
			{NutrientID: 1272, Value: FloatPtr(0.03)},
			{NutrientID: 1404, Value: FloatPtr(0.04)},
			{NutrientID: 1213, Value: FloatPtr(0.08)},
		},
	}

	food := NormalizeUSDAFood(&raw, "")
	if food.Name != "Banana, raw" || food.Source != "food_data_central" || *food.SourceCode != "12345" {
		t.Fatalf("unexpected metadata: %+v", food)
	}
	assertFloatPtrApprox(t, "calories", food.Nutrients.CaloriesKcal, 89, 1e-9)
	assertFloatPtrApprox(t, "protein", food.Nutrients.ProteinG, 1.1, 1e-9)
	assertFloatPtrApprox(t, "caffeine", food.Nutrients.CaffeineMg, 1.2, 1e-9)
	assertFloatPtrApprox(t, "leucine", food.Nutrients.LeucineG, 0.08, 1e-9)
	if food.Nutrients.Menaquinone7Ug != nil {
		t.Fatalf("expected menaquinone_7_ug nil, got %v", *food.Nutrients.Menaquinone7Ug)
	}
}

func TestNormalizeUSDAEnergyPrecedenceAndSources(t *testing.T) {
	// 1008 beats 2048 beats 2047 regardless of order.
	raw := USDAFoodRecord{
		FDCID:       100,
		Description: "Foundation food",
		FoodNutrients: []USDAFoodNutrient{
			{Nutrient: &USDANutrientMeta{ID: 1008}, Amount: FloatPtr(90)},
			{Nutrient: &USDANutrientMeta{ID: 2047}, Amount: FloatPtr(80)},
			{Nutrient: &USDANutrientMeta{ID: 2048}, Amount: FloatPtr(85)},
		},
	}
	food := NormalizeUSDAFood(&raw, "")
	assertFloatPtrApprox(t, "calories_kcal", food.Nutrients.CaloriesKcal, 90, 1e-9)

	cases := map[string]string{
		"Survey (FNDDS)": "usda_fndds",
		"Foundation":     "usda_foundation",
		"SR Legacy":      "usda_sr_legacy",
		"Branded":        "usda_branded",
		"":               "food_data_central",
	}
	for dt, want := range cases {
		rec := USDAFoodRecord{FDCID: 1, DataType: dt, Description: "x"}
		if got := NormalizeUSDAFood(&rec, "").Source; got != want {
			t.Fatalf("dataType %q -> %q, want %q", dt, got, want)
		}
	}

	// Explicit override wins over dataType.
	rec := USDAFoodRecord{FDCID: 1, DataType: "Foundation", Description: "x"}
	if got := NormalizeUSDAFood(&rec, "usda_fndds").Source; got != "usda_fndds" {
		t.Fatalf("override failed: got %q", got)
	}
}

func TestNormalizeUSDAPortions(t *testing.T) {
	// Skips unusable portion and uses second portion.
	raw := USDAFoodRecord{
		FDCID:       7,
		Description: "Something",
		FoodPortions: []USDAFoodPortion{
			{PortionDescription: "Quantity not specified", GramWeight: FloatPtr(100)},
			{PortionDescription: "1 tbsp", GramWeight: FloatPtr(14)},
		},
	}
	food := NormalizeUSDAFood(&raw, "")
	assertFloatPtrApprox(t, "serving_quantity", food.ServingQuantity, 14, 1e-9)
	if food.ServingUnit == nil || *food.ServingUnit != "g" {
		t.Fatalf("expected serving_unit=g, got %v", food.ServingUnit)
	}
	if food.ServingSizeText == nil || *food.ServingSizeText != "1 tbsp" {
		t.Fatalf("expected serving_size_text='1 tbsp', got %v", food.ServingSizeText)
	}

	// SR Legacy amount + modifier.
	sr := USDAFoodRecord{
		FDCID:       6,
		DataType:    "SR Legacy",
		Description: "Banana, raw",
		FoodPortions: []USDAFoodPortion{
			{Amount: FloatPtr(1), GramWeight: FloatPtr(118), Modifier: "cup, sliced"},
		},
	}
	srFood := NormalizeUSDAFood(&sr, "")
	assertFloatPtrApprox(t, "sr serving_quantity", srFood.ServingQuantity, 118, 1e-9)
	if srFood.ServingSizeText == nil || *srFood.ServingSizeText != "1 cup, sliced" {
		t.Fatalf("unexpected sr serving_size_text: %v", srFood.ServingSizeText)
	}
}

func TestImportUSDAJSONAndCSVFallback(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()

	jsonPath := filepath.Join(tmp, "foundation.json")
	payload := map[string]any{
		"FoundationFoods": []any{
			nil,
			map[string]any{"fdcId": 123, "description": "JSON Food", "foodNutrients": []any{}},
		},
	}
	data, _ := json.Marshal(payload)
	os.WriteFile(jsonPath, data, 0o600)

	csvDir := filepath.Join(tmp, "csv")
	os.MkdirAll(csvDir, 0o750)
	os.WriteFile(filepath.Join(csvDir, "foundation_food.csv"), []byte("fdc_id\n123\n456\n"), 0o600)
	os.WriteFile(filepath.Join(csvDir, "food.csv"), []byte(
		"fdc_id,data_type,description,food_category_id,publication_date\n"+
			"123,foundation_food,JSON Food,,2026-04-30\n"+
			"456,foundation_food,CSV Fallback Food,,2026-04-30\n",
	), 0o600)
	os.WriteFile(filepath.Join(csvDir, "food_nutrient.csv"), []byte(
		"id,fdc_id,nutrient_id,amount\n1,456,2047,42.5\n2,456,1003,2.25\n",
	), 0o600)

	conn := openTestDB(t)
	stats, err := ImportUSDA(ctx, conn, jsonPath, USDAImportOptions{CSVDir: csvDir})
	if err != nil {
		t.Fatalf("ImportUSDA: %v", err)
	}
	if stats.Imported != 2 || stats.Skipped != 1 || stats.FallbackAdded != 1 {
		t.Fatalf("unexpected stats: %+v", stats)
	}

	type row struct {
		source   string
		code     string
		name     string
		calories sql.NullFloat64
		protein  sql.NullFloat64
	}
	rows, err := conn.Query(
		"SELECT source, source_code, name, calories_kcal, protein_g FROM foods ORDER BY source_code",
	)
	if err != nil {
		t.Fatalf("query foods: %v", err)
	}
	defer rows.Close()
	var got []row
	for rows.Next() {
		var r row
		rows.Scan(&r.source, &r.code, &r.name, &r.calories, &r.protein)
		got = append(got, r)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 rows, got %d", len(got))
	}
	if got[0].source != "usda_foundation" || got[0].code != "123" || got[0].calories.Valid {
		t.Fatalf("unexpected row 0: %+v", got[0])
	}
	if got[1].source != "usda_foundation" || got[1].code != "456" || got[1].calories.Float64 != 42.5 || got[1].protein.Float64 != 2.25 {
		t.Fatalf("unexpected row 1: %+v", got[1])
	}
}

func TestImportUSDAZipAndDirectoryAndMissingCSV(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()

	// Create a .zip containing an FNDDS JSON file.
	zipPath := filepath.Join(tmp, "fndds.zip")
	zf, err := os.Create(zipPath)
	if err != nil {
		t.Fatalf("create zip: %v", err)
	}
	zw := zip.NewWriter(zf)
	w, err := zw.Create("surveyDownload.json")
	if err != nil {
		t.Fatalf("create zip entry: %v", err)
	}
	w.Write([]byte(`{
		"SurveyFoods": [{
			"fdcId": 1001,
			"dataType": "Survey (FNDDS)",
			"description": "Milk, whole",
			"foodNutrients": [
				{"nutrient": {"id": 1008}, "amount": 61},
				{"nutrient": {"id": 1003}, "amount": 3.27},
				{"nutrient": {"id": 1185}, "amount": 0.3}
			],
			"foodPortions": [{"portionDescription": "1 cup", "gramWeight": 244}]
		}]
	}`))
	zw.Close()
	zf.Close()

	conn := openTestDB(t)
	stats, err := ImportUSDA(ctx, conn, zipPath, USDAImportOptions{})
	if err != nil {
		t.Fatalf("ImportUSDA zip: %v", err)
	}
	if stats.Imported != 1 {
		t.Fatalf("expected 1 imported from zip, got %+v", stats)
	}

	var src, code, name string
	var kcal, vitK, servingQty float64
	var caff sql.NullFloat64
	var servingText string
	if err := conn.QueryRow(
		"SELECT source, source_code, name, calories_kcal, vitamin_k_ug, caffeine_mg, serving_quantity, serving_size_text FROM foods",
	).Scan(&src, &code, &name, &kcal, &vitK, &caff, &servingQty, &servingText); err != nil {
		t.Fatalf("query zip food: %v", err)
	}
	if src != "usda_fndds" || code != "1001" || name != "Milk, whole" || kcal != 61 || vitK != 0.3 || caff.Valid || servingQty != 244 || servingText != "1 cup" {
		t.Fatalf("unexpected row: src=%s code=%s name=%s kcal=%v vitK=%v caff=%v sq=%v st=%s", src, code, name, kcal, vitK, caff, servingQty, servingText)
	}

	// Verify incomplete CSV fallback fails loudly.
	emptyCSVDir := filepath.Join(tmp, "empty_csv")
	os.MkdirAll(emptyCSVDir, 0o750)
	jsonPath := filepath.Join(tmp, "empty.json")
	os.WriteFile(jsonPath, []byte(`{"FoundationFoods": []}`), 0o600)
	_, err = ImportUSDA(ctx, conn, jsonPath, USDAImportOptions{CSVDir: emptyCSVDir})
	if err == nil || !strings.Contains(err.Error(), "foundation_food.csv") {
		t.Fatalf("expected missing foundation_food.csv error, got %v", err)
	}
}
