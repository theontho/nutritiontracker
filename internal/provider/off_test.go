package provider

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/parquet-go/parquet-go"
)

func TestNormalizeOFFFood(t *testing.T) {
	raw := map[string]any{
		"code":                      "3017620422003",
		"product_name":              "Nutella",
		"brands":                    "Ferrero",
		"image_url":                 "https://example.com/nutella.jpg",
		"serving_quantity":          "15",
		"serving_size":              "15 g",
		"ingredients_text":          "Sugar, hazelnuts",
		"allergens_tags":            []any{"en:milk", "en:nuts"},
		"ingredients_analysis_tags": []any{"en:vegetarian"},
		"categories_tags":           []any{"en:spreads"},
		"labels_tags":               []any{"en:gluten-free"},
		"countries_tags":            []any{"en:united-states"},
		"nutriscore_grade":          "e",
		"nova_group":                4,
		"product_quantity":          "350",
		"product_quantity_unit":     "g",
		"nutriments": map[string]any{
			"energy-kcal_100g":   539.0,
			"proteins_100g":      6.3,
			"carbohydrates_100g": 57.5,
			"fat_100g":           30.9,
			"sugars_100g":        56.3,
			"saturated-fat_100g": 10.6,
			"fiber_100g":         3.4,
			"sodium_100g":        0.041,
			"calcium_100g":       120.0,
			"calcium_unit":       "mg",
			"caffeine_100g":      0.056338,
			"caffeine_unit":      "g",
			"vitamin-pp_100g":    5.6338,
			"vitamin-pp_unit":    "mg",
			"vitamin-c_100g":     16.9,
			"vitamin-c_unit":     "mg",
			"vitamin-k_100g":     0.00012,
			"menaquinone-7_100g": 0.000045,
		},
	}

	food := NormalizeOFFFood(raw)
	if food.Name != "Nutella" || *food.Brand != "Ferrero" || food.Source != "open_food_facts" || *food.Barcode != "3017620422003" {
		t.Fatalf("unexpected metadata: %+v", food)
	}
	assertFloatPtrApprox(t, "calories_kcal", food.Nutrients.CaloriesKcal, 539, 1e-9)
	assertFloatPtrApprox(t, "protein_g", food.Nutrients.ProteinG, 6.3, 1e-9)
	assertFloatPtrApprox(t, "sodium_mg", food.Nutrients.SodiumMg, 41, 1e-9)
	assertFloatPtrApprox(t, "calcium_mg", food.Nutrients.CalciumMg, 120, 1e-9)
	assertFloatPtrApprox(t, "caffeine_mg", food.Nutrients.CaffeineMg, 56.338, 1e-6)
	assertFloatPtrApprox(t, "niacin_mg", food.Nutrients.NiacinMg, 5.6338, 1e-6)
	assertFloatPtrApprox(t, "vitamin_c_mg", food.Nutrients.VitaminCMg, 16.9, 1e-9)
	assertFloatPtrApprox(t, "vitamin_k_ug", food.Nutrients.VitaminKUg, 120, 1e-6)
	assertFloatPtrApprox(t, "menaquinone_7_ug", food.Nutrients.Menaquinone7Ug, 45, 1e-6)
	if food.NovaGroup == nil || *food.NovaGroup != 4 {
		t.Fatalf("expected nova_group=4, got %v", food.NovaGroup)
	}
	assertFloatPtrApprox(t, "product_quantity", food.ProductQuantity, 350, 1e-9)

	// Missing unit falls back to OFF per-100g grams, declared zero stays 0.
	bare := NormalizeOFFFood(map[string]any{
		"code":         "000",
		"product_name": "Bare",
		"nutriments": map[string]any{
			"energy-kcal_100g": 0.0,
			"calcium_100g":     0.0140845,
			"vitamin-d_100g":   0.0000025,
			"sodium_100g":      0.041,
			"sodium_unit":      "",
		},
	})
	assertFloatPtrApprox(t, "zero kcal", bare.Nutrients.CaloriesKcal, 0, 1e-9)
	assertFloatPtrApprox(t, "calcium_mg", bare.Nutrients.CalciumMg, 14.0845, 1e-6)
	assertFloatPtrApprox(t, "vitamin_d_ug", bare.Nutrients.VitaminDUg, 2.5, 1e-6)
	assertFloatPtrApprox(t, "sodium_mg", bare.Nutrients.SodiumMg, 41, 1e-6)
	if bare.Nutrients.FiberG != nil {
		t.Fatalf("expected nil fiber_g, got %v", *bare.Nutrients.FiberG)
	}
}

func TestImportOFFJSONLGzip(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	gzPath := filepath.Join(tmp, "products.jsonl.gz")

	f, err := os.Create(gzPath)
	if err != nil {
		t.Fatalf("create gz: %v", err)
	}
	gw := gzip.NewWriter(f)
	lines := []string{
		`{"code":"111","product_name":"US Oat Milk","countries_tags":["en:united-states"],"nutriments":{"energy-kcal_100g":45,"proteins_100g":1.0}}`,
		`{"code":"222","product_name":"DE Oat Milk","countries_tags":["en:germany"],"nutriments":{"energy-kcal_100g":48}}`,
		`{"code":"333","product_name":"   ","countries_tags":["en:united-states"]}`,
		`{not valid json`,
	}
	for _, l := range lines {
		gw.Write([]byte(l + "\n"))
	}
	gw.Close()
	f.Close()

	conn := openTestDB(t)
	stats, err := ImportOFF(ctx, conn, gzPath, OFFImportOptions{Country: "en:united-states"})
	if err != nil {
		t.Fatalf("ImportOFF jsonl.gz: %v", err)
	}
	if stats.Imported != 1 || stats.Skipped != 3 {
		t.Fatalf("unexpected stats: %+v", stats)
	}

	var name string
	var kcal float64
	if err := conn.QueryRow("SELECT name, calories_kcal FROM foods WHERE source_code = '111'").Scan(&name, &kcal); err != nil {
		t.Fatalf("query imported food: %v", err)
	}
	if name != "US Oat Milk" || kcal != 45 {
		t.Fatalf("unexpected food: %q %v", name, kcal)
	}
}

type testParquetLangText struct {
	Lang string `parquet:"lang"`
	Text string `parquet:"text"`
}

type testParquetNutriment struct {
	Name   string   `parquet:"name"`
	Per100 *float64 `parquet:"100g,optional"`
	Unit   *string  `parquet:"unit,optional"`
}

type testOFFParquetRow struct {
	Code                    string                 `parquet:"code"`
	ProductName             []testParquetLangText  `parquet:"product_name"`
	Brands                  *string                `parquet:"brands,optional"`
	AllergensTags           []string               `parquet:"allergens_tags"`
	IngredientsAnalysisTags []string               `parquet:"ingredients_analysis_tags"`
	CategoriesTags          []string               `parquet:"categories_tags"`
	LabelsTags              []string               `parquet:"labels_tags"`
	CountriesTags           []string               `parquet:"countries_tags"`
	IngredientsText         []testParquetLangText  `parquet:"ingredients_text"`
	NutriscoreGrade         *string                `parquet:"nutriscore_grade,optional"`
	NovaGroup               *int32                 `parquet:"nova_group,optional"`
	ProductQuantity         *string                `parquet:"product_quantity,optional"`
	ProductQuantityUnit     *string                `parquet:"product_quantity_unit,optional"`
	ServingQuantity         *string                `parquet:"serving_quantity,optional"`
	ServingSize             *string                `parquet:"serving_size,optional"`
	Nutriments              []testParquetNutriment `parquet:"nutriments"`
}

func TestImportOFFParquet(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	pqPath := filepath.Join(tmp, "food.parquet")

	nova4 := int32(4)
	rows := []testOFFParquetRow{
		{
			Code: "0889392000863",
			ProductName: []testParquetLangText{
				{Lang: "de", Text: "Celsius"},
				{Lang: "en", Text: "Celsius Energy"},
			},
			Brands:                  StrPtr("Celsius"),
			AllergensTags:           []string{"en:milk"},
			IngredientsAnalysisTags: []string{"en:vegan"},
			CategoriesTags:          []string{"en:energy-drinks"},
			LabelsTags:              []string{"en:gluten-free"},
			CountriesTags:           []string{"en:united-states"},
			IngredientsText:         []testParquetLangText{{Lang: "en", Text: "Water, caffeine"}},
			NutriscoreGrade:         StrPtr("c"),
			NovaGroup:               &nova4,
			ProductQuantity:         StrPtr("355"),
			ProductQuantityUnit:     StrPtr("ml"),
			ServingQuantity:         StrPtr("355"),
			ServingSize:             StrPtr("355 ml"),
			Nutriments: []testParquetNutriment{
				{Name: "caffeine", Per100: FloatPtr(0.056338), Unit: StrPtr("g")},
				// Even though unit says "mg", 100g is always in grams and must NOT be overridden.
				{Name: "vitamin-pp", Per100: FloatPtr(0.0056338), Unit: StrPtr("mg")},
				// Null unit must not fail.
				{Name: "calcium", Per100: FloatPtr(0.012), Unit: nil},
			},
		},
		{
			Code:          "0000000000000",
			ProductName:   []testParquetLangText{{Lang: "en", Text: "German product"}},
			Brands:        StrPtr("Example"),
			CountriesTags: []string{"en:germany"},
		},
	}

	f, err := os.Create(pqPath)
	if err != nil {
		t.Fatalf("create parquet: %v", err)
	}
	w := parquet.NewGenericWriter[testOFFParquetRow](f)
	if _, err := w.Write(rows); err != nil {
		t.Fatalf("write parquet: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close parquet writer: %v", err)
	}
	f.Close()

	conn := openTestDB(t)
	stats, err := ImportOFF(ctx, conn, pqPath, OFFImportOptions{Country: "en:united-states"})
	if err != nil {
		t.Fatalf("ImportOFFParquet: %v", err)
	}
	if stats.Imported != 1 || stats.Skipped != 1 {
		t.Fatalf("unexpected stats: %+v", stats)
	}

	var (
		name, ingredients, allergens, dietary, nutriscore string
		caffeine, niacin, calcium, prodQty                float64
		nova                                              int
	)
	if err := conn.QueryRow(`
		SELECT name, caffeine_mg, niacin_mg, calcium_mg, ingredients_text,
		       allergens_tags, dietary_tags, nutriscore_grade, nova_group, product_quantity
		FROM foods
	`).Scan(&name, &caffeine, &niacin, &calcium, &ingredients, &allergens, &dietary, &nutriscore, &nova, &prodQty); err != nil {
		t.Fatalf("query parquet food: %v", err)
	}
	if name != "Celsius Energy" || ingredients != "Water, caffeine" || allergens != `["en:milk"]` || dietary != `["en:vegan"]` || nutriscore != "c" || nova != 4 || prodQty != 355 {
		t.Fatalf("unexpected fields: name=%q ing=%q alg=%s diet=%s ns=%s nova=%d qty=%v", name, ingredients, allergens, dietary, nutriscore, nova, prodQty)
	}
	assertFloatPtrApprox(t, "caffeine_mg", &caffeine, 56.338, 1e-6)
	assertFloatPtrApprox(t, "niacin_mg", &niacin, 5.6338, 1e-6)
	assertFloatPtrApprox(t, "calcium_mg", &calcium, 12.0, 1e-6)
}

func TestFetchOFFByBarcode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/12345.json":
			json.NewEncoder(w).Encode(map[string]any{
				"status": 1,
				"product": map[string]any{
					"code":         "12345",
					"product_name": "Sparkling Water",
					"nutriments":   map[string]any{"energy-kcal_100g": 5},
				},
			})
		case "/empty.json":
			json.NewEncoder(w).Encode(map[string]any{
				"status": 1,
				"product": map[string]any{
					"code":         "empty",
					"product_name": "No Nutrients",
					"nutriments":   map[string]any{},
				},
			})
		default:
			json.NewEncoder(w).Encode(map[string]any{"status": 0})
		}
	}))
	defer srv.Close()

	ctx := context.Background()
	food, err := fetchOFFByBarcodeFromURL(ctx, srv.Client(), srv.URL, "12345")
	if err != nil || food == nil || food.Name != "Sparkling Water" {
		t.Fatalf("expected Sparkling Water, got %+v err=%v", food, err)
	}
	missing, err := fetchOFFByBarcodeFromURL(ctx, srv.Client(), srv.URL, "99999")
	if err != nil || missing != nil {
		t.Fatalf("expected nil for missing barcode, got %+v err=%v", missing, err)
	}
	noNutr, err := fetchOFFByBarcodeFromURL(ctx, srv.Client(), srv.URL, "empty")
	if err != nil || noNutr != nil {
		t.Fatalf("expected nil when product lacks kcal/protein, got %+v err=%v", noNutr, err)
	}
}
