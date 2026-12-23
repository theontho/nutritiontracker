package provider

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/theontho/nutritiontracker/internal/sources"
)

func int64Ptr(v int64) *int64 { return &v }

func sampleAcaiDoc() CronometerFoodDocument {
	return CronometerFoodDocument{
		ID:               int64Ptr(4894931),
		Name:             "Acai Berry",
		Source:           "NCCDB:118907",
		DefaultMeasureID: int64Ptr(12467452),
		Measures: []CronometerMeasure{
			{ID: 12467449, Amount: 1, Name: "cup", Value: 230.0},
			{ID: 12467452, Amount: 1, Name: "g", Value: 1},
		},
		Nutrients: []CronometerNutrientEntry{
			{ID: IntPtr(208), Amount: FloatPtr(61), Type: "PRIMARY"},
			{ID: IntPtr(203), Amount: FloatPtr(0.82), Type: "PRIMARY"},
			{ID: IntPtr(323), Amount: FloatPtr(14.8), Type: "PRIMARY"},
			{ID: IntPtr(324), Amount: FloatPtr(80), Type: "PRIMARY"},
			{ID: IntPtr(401), Amount: FloatPtr(0), Type: "PRIMARY"},
			{ID: IntPtr(319), Amount: FloatPtr(2.5), Type: "PRIMARY"},
			{ID: IntPtr(321), Amount: FloatPtr(42), Type: "PRIMARY"},
			{ID: IntPtr(342), Amount: FloatPtr(0.7), Type: "PRIMARY"},
			{ID: IntPtr(255), Amount: FloatPtr(85.1), Type: "PRIMARY"},
			{ID: IntPtr(209), Amount: FloatPtr(3.2), Type: "PRIMARY"},
			{ID: IntPtr(313), Amount: FloatPtr(4.5), Type: "PRIMARY"},
			{ID: IntPtr(501), Amount: FloatPtr(0.01), Type: "PRIMARY"},
			{ID: IntPtr(851), Amount: FloatPtr(0.06), Type: "PRIMARY"},
		},
	}
}

func writeCronometerExport(
	t *testing.T,
	dir string,
	docs []CronometerFoodDocument,
	units map[int]string,
	referenced [][2]any,
) {
	t.Helper()
	detailsDir := filepath.Join(dir, "raw", "mobile", "food_details", "objects", "ab")
	if err := os.MkdirAll(detailsDir, 0o750); err != nil {
		t.Fatalf("mkdir details: %v", err)
	}
	for i, doc := range docs {
		b, err := json.Marshal(doc)
		if err != nil {
			t.Fatalf("marshal doc: %v", err)
		}
		if err := os.WriteFile(filepath.Join(detailsDir, filepath.Base(string(rune('a'+i))+".json")), b, 0o600); err != nil {
			t.Fatalf("write doc: %v", err)
		}
	}

	crawlDBPath := filepath.Join(dir, "cronometer.sqlite3")
	conn, err := sql.Open("sqlite", crawlDBPath)
	if err != nil {
		t.Fatalf("open crawl db: %v", err)
	}
	defer conn.Close()

	if _, err := conn.Exec("CREATE TABLE referenced_items (name TEXT, enriched INTEGER, enriched_json TEXT)"); err != nil {
		t.Fatalf("create referenced_items: %v", err)
	}

	if units == nil {
		units = CronometerPublishedUnits
	}
	if referenced == nil {
		for _, doc := range docs {
			var nutList []map[string]any
			for _, n := range doc.Nutrients {
				nutList = append(nutList, map[string]any{
					"nutrient_id": *n.ID,
					"unit":        units[*n.ID],
					"value":       *n.Amount,
				})
			}
			referenced = append(referenced, [2]any{
				doc.Name,
				map[string]any{
					"food_id":   *doc.ID,
					"nutrients": nutList,
				},
			})
		}
	}
	for _, row := range referenced {
		b, _ := json.Marshal(row[1])
		if _, err := conn.Exec("INSERT INTO referenced_items VALUES (?, 1, ?)", row[0], string(b)); err != nil {
			t.Fatalf("insert referenced_item: %v", err)
		}
	}
}

func TestCronometerMetadataAndUnits(t *testing.T) {
	if len(CronometerFieldNutrients) != 95 {
		t.Fatalf("expected 95 mapped Cronometer nutrients, got %d", len(CronometerFieldNutrients))
	}
	for field, nid := range CronometerFieldNutrients {
		if _, ok := CronometerPublishedUnits[nid]; !ok {
			t.Fatalf("nutrient %d (%s) missing from CronometerPublishedUnits", nid, field)
		}
	}
	for _, code := range CronometerSourcePrefixes {
		if !sources.IsValidSource(code) {
			t.Fatalf("Cronometer source %q is not registered", code)
		}
	}
	if !sources.IsValidSource(CronometerSource) {
		t.Fatalf("CronometerSource %q is not registered", CronometerSource)
	}

	// Micro sign units accepted; vitamin D in ug rejected loudly.
	if err := CheckCronometerNutrientUnits(map[int]string{317: "\u00b5g", 430: "\u00b5g"}); err != nil {
		t.Fatalf("unexpected error for micro sign: %v", err)
	}
	if err := CheckCronometerNutrientUnits(map[int]string{324: "\u00b5g"}); err == nil || !strings.Contains(err.Error(), "nutrient 324") {
		t.Fatalf("expected vitamin D unit error, got %v", err)
	}
}

func TestNormalizeCronometerFoodAndParseSource(t *testing.T) {
	doc := sampleAcaiDoc()
	doc.Name = "Acai Berry,"
	food := NormalizeCronometerFood(&doc)

	if food.Name != "Acai Berry" {
		t.Fatalf("expected trailing comma stripped, got %q", food.Name)
	}
	if food.Source != "nccdb" || *food.SourceCode != "118907" {
		t.Fatalf("unexpected source: %s %v", food.Source, food.SourceCode)
	}
	assertFloatPtrApprox(t, "calories_kcal", food.Nutrients.CaloriesKcal, 61, 1e-9)
	assertFloatPtrApprox(t, "vitamin_e_mg", food.Nutrients.VitaminEMg, 14.8, 1e-9)
	assertFloatPtrApprox(t, "vitamin_d_ug", food.Nutrients.VitaminDUg, 2.0, 1e-9) // 80 IU / 40
	assertFloatPtrApprox(t, "vitamin_c_mg", food.Nutrients.VitaminCMg, 0, 1e-9)
	if food.Nutrients.CholineMg != nil || food.Nutrients.IodineUg != nil {
		t.Fatal("unmeasured nutrients should remain nil")
	}
	assertFloatPtrApprox(t, "serving_quantity", food.ServingQuantity, 230.0, 1e-9)
	if food.ServingSizeText == nil || *food.ServingSizeText != "1 cup" {
		t.Fatalf("unexpected serving text: %v", food.ServingSizeText)
	}
	if !slices.Contains(food.CategoriesTags, "cronometer:4894931") || !slices.Contains(food.CategoriesTags, "cronometer-source:NCCDB:118907") {
		t.Fatalf("missing provenance tags: %v", food.CategoriesTags)
	}

	sourceCases := []struct {
		raw      string
		wantSrc  string
		wantCode string
	}{
		{"NCCDB:118907", "nccdb", "118907"},
		{"CRDB:12345", "crdb", "12345"},
		{"Nutritionix:abc", "nutritionix", "abc"},
		{"NUTTAB:31103002", "nuttab", "31103002"},
		{"Custom", "cronometer_custom", "777"},
		{"NCCDB", "nccdb", "777"},
		{"FDC:Branded:1902975", "cronometer", "777"},
		{"CoFID:19-599", "cronometer", "777"},
		{"CNF2015:4400", "cronometer", "777"},
		{"USDAsr:06180", "cronometer", "777"},
		{"", "cronometer", "777"},
	}
	for _, tc := range sourceCases {
		gotSrc, gotCode := ParseCronometerSource(tc.raw, "777")
		if gotSrc != tc.wantSrc || gotCode != tc.wantCode {
			t.Fatalf("ParseCronometerSource(%q) = (%q, %q), want (%q, %q)", tc.raw, gotSrc, gotCode, tc.wantSrc, tc.wantCode)
		}
	}
}

func TestPickCronometerServing(t *testing.T) {
	// Default measure wins when it is a real portion.
	g, txt := PickCronometerServing([]CronometerMeasure{
		{ID: 1, Amount: 1, Name: "cup", Value: 230},
		{ID: 2, Amount: 1, Name: "tbsp", Value: 14},
	}, int64Ptr(2))
	assertFloatPtrApprox(t, "tbsp grams", g, 14, 1e-9)
	if txt == nil || *txt != "1 tbsp" {
		t.Fatalf("expected '1 tbsp', got %v", txt)
	}

	// Hidden and zero-value measures ignored.
	g, txt = PickCronometerServing([]CronometerMeasure{
		{ID: 1, Amount: 1, Name: "cup", Value: 230, Hidden: true},
		{ID: 2, Amount: 1, Name: "slice", Value: 0},
		{ID: 3, Amount: 2, Name: "wedge", Value: 40},
	}, int64Ptr(1))
	assertFloatPtrApprox(t, "wedge grams", g, 40, 1e-9)
	if txt == nil || *txt != "2 wedge" {
		t.Fatalf("expected '2 wedge', got %v", txt)
	}

	// Only bare units returns nil.
	g, txt = PickCronometerServing([]CronometerMeasure{
		{ID: 1, Amount: 1, Name: "g", Value: 1},
	}, int64Ptr(1))
	if g != nil || txt != nil {
		t.Fatalf("expected nil serving for bare gram measure, got %v %v", g, txt)
	}
}

func TestImportCronometerEndToEndAndStandaloneFormats(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	doc := sampleAcaiDoc()

	exportDir := filepath.Join(tmp, "export")
	writeCronometerExport(t, exportDir, []CronometerFoodDocument{doc}, nil, [][2]any{
		{"Acai Berry", map[string]any{"food_id": 4894931, "nutrients": []any{}}},
		{"Eggs, Cooked", map[string]any{"food_id": 69011855, "nutrients": []any{}}},
	})

	conn := openTestDB(t)
	stats, err := ImportCronometer(ctx, conn, exportDir, ImportOptions{})
	if err != nil {
		t.Fatalf("ImportCronometer dir: %v", err)
	}
	if stats.Imported != 1 || stats.Updated != 0 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	if len(stats.Unresolved) != 1 || stats.Unresolved[0] != "Eggs, Cooked" {
		t.Fatalf("expected unresolved ['Eggs, Cooked'], got %v", stats.Unresolved)
	}

	// Re-importing updates rather than duplicates.
	stats2, err := ImportCronometer(ctx, conn, exportDir, ImportOptions{})
	if err != nil {
		t.Fatalf("second ImportCronometer: %v", err)
	}
	if stats2.Imported != 0 || stats2.Updated != 1 {
		t.Fatalf("expected re-import update, got %+v", stats2)
	}
	var count int
	conn.QueryRow("SELECT COUNT(*) FROM foods").Scan(&count)
	if count != 1 {
		t.Fatalf("expected 1 row after re-import, got %d", count)
	}

	// Unit mismatch in crawl DB fails loudly.
	badDir := filepath.Join(tmp, "bad_export")
	badUnits := make(map[int]string, len(CronometerPublishedUnits))
	for k, v := range CronometerPublishedUnits {
		badUnits[k] = v
	}
	badUnits[323] = "g"
	writeCronometerExport(t, badDir, []CronometerFoodDocument{doc}, badUnits, nil)
	if _, err := ImportCronometer(ctx, conn, badDir, ImportOptions{}); err == nil || !strings.Contains(err.Error(), "nutrient 323") {
		t.Fatalf("expected unit verification error, got %v", err)
	}

	// Standalone JSON file export.
	jsonPath := filepath.Join(tmp, "custom.json")
	customDoc := CronometerFoodDocument{
		ID:     int64Ptr(999),
		Name:   "Homemade Granola",
		Source: "Custom",
		Nutrients: []CronometerNutrientEntry{
			{ID: IntPtr(208), Amount: FloatPtr(450)},
		},
	}
	b, _ := json.Marshal([]CronometerFoodDocument{customDoc})
	os.WriteFile(jsonPath, b, 0o600)
	jStats, err := ImportCronometer(ctx, conn, jsonPath, ImportOptions{})
	if err != nil || jStats.Imported != 1 {
		t.Fatalf("ImportCronometer JSON: stats=%+v err=%v", jStats, err)
	}

	// Standalone SQLite .db export with food_details table.
	standaloneDB := filepath.Join(tmp, "standalone.db")
	sdb, err := sql.Open("sqlite", standaloneDB)
	if err != nil {
		t.Fatalf("open standalone db: %v", err)
	}
	sdb.Exec("CREATE TABLE food_details (raw_json TEXT)")
	singleJSON, _ := json.Marshal(CronometerFoodDocument{
		ID:     int64Ptr(1000),
		Name:   "CRDB Burger",
		Source: "CRDB:555",
		Nutrients: []CronometerNutrientEntry{
			{ID: IntPtr(208), Amount: FloatPtr(310)},
		},
	})
	sdb.Exec("INSERT INTO food_details VALUES (?)", string(singleJSON))
	sdb.Close()

	dbStats, err := ImportCronometer(ctx, conn, standaloneDB, ImportOptions{})
	if err != nil || dbStats.Imported != 1 {
		t.Fatalf("ImportCronometer standalone db: stats=%+v err=%v", dbStats, err)
	}
}
