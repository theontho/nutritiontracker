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

	"github.com/parquet-go/parquet-go"

	"github.com/theontho/nutritiontracker/internal/db"
)

func openFileTestDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	conn, err := db.Open(path)
	if err != nil {
		t.Fatalf("open db %s: %v", path, err)
	}
	if err := db.InitSchema(context.Background(), conn, 1); err != nil {
		conn.Close()
		t.Fatalf("init schema %s: %v", path, err)
	}
	return conn
}

func TestMergeFoodNutrients(t *testing.T) {
	ctx := context.Background()
	conn := openTestDB(t)

	res, err := conn.Exec(
		"INSERT INTO foods (source, name, calories_kcal, vitamin_a_ug, biotin_ug) VALUES ('custom', 'Enriched carrots', 41.0, 835.0, 5.0)",
	)
	if err != nil {
		t.Fatalf("insert target: %v", err)
	}
	targetID, _ := res.LastInsertId()

	res, err = conn.Exec(
		"INSERT INTO foods (source, name, calories_kcal, vitamin_a_ug, beta_carotene_ug, alpha_carotene_ug) VALUES ('usda_sr_legacy', 'Carrots, raw', 41.0, 835.0, 8280.0, 3480.0)",
	)
	if err != nil {
		t.Fatalf("insert reference: %v", err)
	}
	refID, _ := res.LastInsertId()

	res, err = conn.Exec(`
		INSERT INTO diary_entries
			(date, meal_type, food_id, food_snapshot, food_name, amount, unit, grams, nutrients_total)
		VALUES ('2026-08-03', 'snack', ?, '{}', 'Carrots', 220.0, 'g', 220.0, '{}')
	`, targetID)
	if err != nil {
		t.Fatalf("insert entry: %v", err)
	}
	entryID, _ := res.LastInsertId()

	merged, err := MergeFoodNutrients(ctx, conn, targetID, refID)
	if err != nil {
		t.Fatalf("MergeFoodNutrients: %v", err)
	}
	if !slices.Equal(merged.MergedFields, []string{"beta_carotene_ug", "alpha_carotene_ug"}) {
		t.Fatalf("unexpected merged fields: %v", merged.MergedFields)
	}
	if merged.SharedNutrients != 2 || merged.DiaryEntriesRefreshed != 1 {
		t.Fatalf("unexpected merge result: %+v", merged)
	}

	var biotin, betaCarotene float64
	conn.QueryRow("SELECT biotin_ug, beta_carotene_ug FROM foods WHERE id = ?", targetID).Scan(&biotin, &betaCarotene)
	if biotin != 5.0 || betaCarotene != 8280.0 {
		t.Fatalf("unexpected food values: biotin=%v beta=%v", biotin, betaCarotene)
	}

	var foodName, snapRaw, totRaw string
	conn.QueryRow("SELECT food_name, food_snapshot, nutrients_total FROM diary_entries WHERE id = ?", entryID).Scan(&foodName, &snapRaw, &totRaw)
	if foodName != "Enriched carrots" {
		t.Fatalf("expected refreshed food_name, got %q", foodName)
	}
	var snap, tot map[string]any
	json.Unmarshal([]byte(snapRaw), &snap)
	json.Unmarshal([]byte(totRaw), &tot)
	if snap["beta_carotene_ug"] != 8280.0 {
		t.Fatalf("snapshot beta_carotene_ug = %v", snap["beta_carotene_ug"])
	}
	if tot["beta_carotene_ug"] != 18216.0 {
		t.Fatalf("nutrients_total beta_carotene_ug = %v, want 18216", tot["beta_carotene_ug"])
	}

	// Conflicting overlapping nutrients rejected atomically.
	res, _ = conn.Exec("INSERT INTO foods (source, name, calories_kcal, beta_carotene_ug) VALUES ('custom', 'Conflicting', 44.0, 9999.0)")
	conflictID, _ := res.LastInsertId()
	if _, err := MergeFoodNutrients(ctx, conn, targetID, conflictID); err == nil || !strings.Contains(err.Error(), "calories_kcal") {
		t.Fatalf("expected conflict error mentioning calories_kcal, got %v", err)
	}
}

func TestMigratePersonalData(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	srcPath := filepath.Join(tmp, "source.db")
	dstPath := filepath.Join(tmp, "target.db")

	src := openFileTestDB(t, srcPath)
	src.Exec("DELETE FROM users")
	src.Exec("INSERT INTO users (id, name, token_hash) VALUES (1, 'Primary', NULL)")
	src.Exec("INSERT INTO users (id, name, token_hash) VALUES (2, 'Second', 'hashed')")

	r1, _ := src.Exec("INSERT INTO foods (source, source_code, name, calories_kcal) VALUES ('food_data_central', '170393', 'Carrots, raw', 41)")
	legacyFoodID, _ := r1.LastInsertId()
	r2, _ := src.Exec("INSERT INTO foods (source, source_code, name, calories_kcal) VALUES ('custom', NULL, 'Custom Soup', 100)")
	customFoodID, _ := r2.LastInsertId()

	src.Exec(`
		INSERT INTO diary_entries
			(user_id, date, meal_type, food_id, food_snapshot, food_name, amount, unit, grams, custom_quantity, custom_unit_name, nutrients_total)
		VALUES (2, '2026-08-01', 'breakfast', ?, '{"name":"Carrots, raw"}', 'Carrots, raw', 100, 'g', 100, 2, 'pieces', '{"calories_kcal":41}')
	`, legacyFoodID)
	src.Exec(`
		INSERT INTO diary_entries
			(user_id, date, meal_type, food_id, food_snapshot, food_name, amount, unit, grams, nutrients_total)
		VALUES (1, '2026-08-01', 'lunch', ?, '{"name":"Custom Soup"}', 'Custom Soup', 200, 'g', 200, '{"calories_kcal":200}')
	`, customFoodID)
	src.Exec("INSERT INTO journal_entries (date, body) VALUES ('2026-08-01', 'Preserve me')")
	etRes, _ := src.Exec("INSERT INTO event_types (name, unit) VALUES ('Walking', 'minutes')")
	etID, _ := etRes.LastInsertId()
	src.Exec("INSERT INTO events (event_type_id, date, at, value, unit) VALUES (?, '2026-08-01', '08:30', 20, 'minutes')", etID)
	src.Close()

	dst := openFileTestDB(t, dstPath)
	dst.Exec("INSERT INTO foods (source, source_code, name, calories_kcal) VALUES ('food_data_central', '170393', 'Legacy Carrots', 41)")
	mRes, _ := dst.Exec("INSERT INTO foods (source, source_code, name, calories_kcal) VALUES ('usda_sr_legacy', '170393', 'Carrots, raw', 41)")
	modernFoodID, _ := mRes.LastInsertId()
	dst.Close()

	copied, err := MigratePersonalData(ctx, srcPath, dstPath)
	if err != nil {
		t.Fatalf("MigratePersonalData: %v", err)
	}
	if copied["users"] != 2 || copied["diary_entries"] != 2 || copied["journal_entries"] != 1 || copied["events"] != 1 {
		t.Fatalf("unexpected copied counts: %+v", copied)
	}

	check, err := db.Open(dstPath)
	if err != nil {
		t.Fatalf("reopen target: %v", err)
	}
	defer check.Close()

	var remappedFoodID, entryUserID int64
	var customQty float64
	var customUnit string
	check.QueryRow("SELECT food_id, user_id, custom_quantity, custom_unit_name FROM diary_entries ORDER BY id LIMIT 1").
		Scan(&remappedFoodID, &entryUserID, &customQty, &customUnit)
	if remappedFoodID != modernFoodID || entryUserID != 2 || customQty != 2 || customUnit != "pieces" {
		t.Fatalf("unexpected remapped entry: food=%d (want %d) user=%d qty=%v unit=%q", remappedFoodID, modernFoodID, entryUserID, customQty, customUnit)
	}

	// Ambiguous modern USDA match fails loudly.
	ambigSrc := filepath.Join(tmp, "ambig_src.db")
	ambigDst := filepath.Join(tmp, "ambig_dst.db")
	as := openFileTestDB(t, ambigSrc)
	ar, _ := as.Exec("INSERT INTO foods (source, source_code, name) VALUES ('food_data_central', 'dup-1', 'Food')")
	afid, _ := ar.LastInsertId()
	as.Exec("INSERT INTO diary_entries (date, meal_type, food_id, food_snapshot, food_name, amount, unit, grams, nutrients_total) VALUES ('2026-08-01', 'snack', ?, '{}', 'Food', 100, 'g', 100, '{}')", afid)
	as.Close()

	ad := openFileTestDB(t, ambigDst)
	ad.Exec("INSERT INTO foods (source, source_code, name) VALUES ('usda_foundation', 'dup-1', 'Foundation')")
	ad.Exec("INSERT INTO foods (source, source_code, name) VALUES ('usda_sr_legacy', 'dup-1', 'SR')")
	ad.Close()

	if _, err := MigratePersonalData(ctx, ambigSrc, ambigDst); err == nil || !strings.Contains(err.Error(), "ambiguous modern USDA match") {
		t.Fatalf("expected ambiguous USDA match error, got %v", err)
	}
}

func TestRecomputeNutrientSnapshots(t *testing.T) {
	ctx := context.Background()
	conn := openTestDB(t)

	r1, _ := conn.Exec("INSERT INTO foods (source, name, categories_tags, calories_kcal, beta_carotene_ug) VALUES ('usda_sr_legacy', 'Carrots, raw', '[]', 100, 8280.0)")
	foodID, _ := r1.LastInsertId()
	r2, _ := conn.Exec("INSERT INTO foods (source, name, categories_tags, calories_kcal, beta_carotene_ug) VALUES ('custom', 'Carotene supplement', '[\"supplement\"]', 100, 2500.0)")
	suppID, _ := r2.LastInsertId()

	conn.Exec("INSERT INTO diary_entries (date, meal_type, food_id, food_snapshot, food_name, amount, unit, grams, nutrients_total) VALUES ('2026-08-03', 'snack', ?, '{}', 'Stale', 220, 'g', 220, '{}')", foodID)
	conn.Exec("INSERT INTO diary_entries (date, meal_type, food_id, food_snapshot, food_name, amount, unit, grams, nutrients_total) VALUES ('2026-08-03', 'snack', ?, '{}', 'Stale', 2, 'g', 2, '{}')", suppID)

	ingJSON, _ := json.Marshal([]map[string]any{{
		"food_id":       foodID,
		"amount":        220.0,
		"unit":          "g",
		"grams":         220.0,
		"food_snapshot": map[string]any{},
	}})
	conn.Exec("INSERT INTO recipes (name, servings, total_weight_g, ingredients, nutrients_per_100, nutrients_per_serving) VALUES ('Carrot dish', 2, 220, ?, '{}', '{}')", string(ingJSON))

	first, err := RecomputeNutrientSnapshots(ctx, conn)
	if err != nil {
		t.Fatalf("RecomputeNutrientSnapshots first: %v", err)
	}
	if first.DiaryEntries != 2 || first.Recipes != 1 {
		t.Fatalf("expected (2, 1), got %+v", first)
	}

	var recipePerServingRaw string
	conn.QueryRow("SELECT nutrients_per_serving FROM recipes").Scan(&recipePerServingRaw)
	var perServing map[string]any
	json.Unmarshal([]byte(recipePerServingRaw), &perServing)
	if perServing["beta_carotene_ug"] != 9108.0 {
		t.Fatalf("recipe per_serving beta_carotene_ug = %v, want 9108", perServing["beta_carotene_ug"])
	}

	// Second pass is a no-op because _catalog_version matches.
	second, err := RecomputeNutrientSnapshots(ctx, conn)
	if err != nil || second.DiaryEntries != 0 || second.Recipes != 0 {
		t.Fatalf("expected (0, 0) on idempotent recompute, got %+v err=%v", second, err)
	}

	// Mutating supplement only refreshes that single diary entry.
	conn.Exec("UPDATE foods SET beta_carotene_ug = 3000 WHERE id = ?", suppID)
	third, err := RecomputeNutrientSnapshots(ctx, conn)
	if err != nil || third.DiaryEntries != 1 || third.Recipes != 0 {
		t.Fatalf("expected (1, 0) after supplement update, got %+v err=%v", third, err)
	}

	// Mutating recipe ingredient refreshes both its diary entry and recipe.
	conn.Exec("UPDATE foods SET beta_carotene_ug = 8000 WHERE id = ?", foodID)
	fourth, err := RecomputeNutrientSnapshots(ctx, conn)
	if err != nil || fourth.DiaryEntries != 1 || fourth.Recipes != 1 {
		t.Fatalf("expected (1, 1) after carrot update, got %+v err=%v", fourth, err)
	}
}

func TestRepointDiaryEntry(t *testing.T) {
	ctx := context.Background()
	conn := openTestDB(t)

	r1, _ := conn.Exec("INSERT INTO foods (source, source_code, name, calories_kcal, vitamin_e_mg) VALUES ('open_food_facts', '0001', 'Acai Puree Packets', 80.0, 0.0)")
	labelID, _ := r1.LastInsertId()
	r2, _ := conn.Exec("INSERT INTO foods (source, source_code, name, calories_kcal, vitamin_e_mg) VALUES ('nccdb', '118907', 'Acai Berry', 61.0, 14.8)")
	refID, _ := r2.LastInsertId()

	e1Res, _ := conn.Exec(`
		INSERT INTO diary_entries
			(date, meal_type, food_id, food_snapshot, food_name, amount, unit, grams, nutrients_total)
		VALUES ('2026-08-01', 'snack', ?, '{"name":"Acai Puree Packets"}', 'Acai Puree Packets', 250, 'g', 250, '{}')
	`, labelID)
	entryID, _ := e1Res.LastInsertId()

	rep, err := RepointDiaryEntry(ctx, conn, entryID, refID)
	if err != nil {
		t.Fatalf("RepointDiaryEntry: %v", err)
	}
	if rep.To.Source != "nccdb" || rep.Nutrients["calories_kcal"] != 152.5 || rep.Nutrients["vitamin_e_mg"] != 37.0 {
		t.Fatalf("unexpected repoint result: %+v", rep)
	}

	// Rejects non-gram entries.
	e2Res, _ := conn.Exec(`
		INSERT INTO diary_entries
			(date, meal_type, food_id, food_snapshot, food_name, amount, unit, grams, nutrients_total)
		VALUES ('2026-08-01', 'snack', ?, '{}', 'Packet', 1, 'packet', 100, '{}')
	`, labelID)
	packetEntryID, _ := e2Res.LastInsertId()
	if _, err := RepointDiaryEntry(ctx, conn, packetEntryID, refID); err == nil || !strings.Contains(err.Error(), "unit conversion") {
		t.Fatalf("expected unit conversion rejection, got %v", err)
	}

	// Rejects missing IDs.
	if _, err := RepointDiaryEntry(ctx, conn, 9999, refID); err == nil || !strings.Contains(err.Error(), "no diary entry") {
		t.Fatalf("expected missing entry error, got %v", err)
	}
	if _, err := RepointDiaryEntry(ctx, conn, entryID, 9999); err == nil || !strings.Contains(err.Error(), "no food") {
		t.Fatalf("expected missing food error, got %v", err)
	}
}

func TestRebuildFoodDatabasePreservesPersonalData(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()

	// Create existing DB with personal diary entry referencing a legacy USDA food.
	existingPath := filepath.Join(tmp, "existing.db")
	existing := openFileTestDB(t, existingPath)
	r, _ := existing.Exec("INSERT INTO foods (source, source_code, name, calories_kcal) VALUES ('food_data_central', '1001', 'Old Milk', 50)")
	oldFoodID, _ := r.LastInsertId()
	existing.Exec("INSERT INTO diary_entries (date, meal_type, food_id, food_snapshot, food_name, amount, unit, grams, nutrients_total) VALUES ('2026-08-01', 'breakfast', ?, '{}', 'Old Milk', 200, 'g', 200, '{}')", oldFoodID)
	existing.Close()

	// Write synthetic FNDDS JSON with updated calories (61 kcal) for FDC 1001.
	fnddsPath := filepath.Join(tmp, "fndds.json")
	os.WriteFile(fnddsPath, []byte(`{
		"SurveyFoods": [{
			"fdcId": 1001,
			"dataType": "Survey (FNDDS)",
			"description": "Milk, whole",
			"foodNutrients": [{"nutrient": {"id": 1008}, "amount": 61}]
		}]
	}`), 0o600)

	// Write synthetic OFF Parquet file.
	pqPath := filepath.Join(tmp, "off.parquet")
	pf, _ := os.Create(pqPath)
	pw := parquet.NewGenericWriter[testOFFParquetRow](pf)
	pw.Write([]testOFFParquetRow{{
		Code:          "555555",
		ProductName:   []testParquetLangText{{Lang: "en", Text: "Granola Bar"}},
		CountriesTags: []string{"en:united-states"},
		Nutriments:    []testParquetNutriment{{Name: "energy-kcal", Per100: FloatPtr(400)}},
	}})
	pw.Close()
	pf.Close()

	outPath := filepath.Join(tmp, "rebuilt.db")
	res, err := RebuildFoodDatabase(ctx, RebuildOptions{
		OutputPath:     outPath,
		ExistingDBPath: existingPath,
		FNDDSJSONPath:  fnddsPath,
		OFFParquetPath: pqPath,
		OFFCountry:     "en:united-states",
		DisableFTS:     true,
	})
	if err != nil {
		t.Fatalf("RebuildFoodDatabase: %v", err)
	}
	if res.TotalImported != 2 || res.Migrated["diary_entries"] != 1 || res.Recomputed.DiaryEntries != 1 {
		t.Fatalf("unexpected rebuild result: %+v", res)
	}

	// Refuses to overwrite existing DB unless Overwrite=true.
	if _, err := RebuildFoodDatabase(ctx, RebuildOptions{OutputPath: outPath}); err == nil || !strings.Contains(err.Error(), "refusing to overwrite") {
		t.Fatalf("expected overwrite refusal, got %v", err)
	}

	check, err := db.Open(outPath)
	if err != nil {
		t.Fatalf("open rebuilt db: %v", err)
	}
	defer check.Close()

	var foodName, totRaw string
	check.QueryRow("SELECT food_name, nutrients_total FROM diary_entries").Scan(&foodName, &totRaw)
	var tot map[string]any
	json.Unmarshal([]byte(totRaw), &tot)
	if foodName != "Milk, whole" || tot["calories_kcal"] != 122.0 {
		t.Fatalf("expected migrated & recomputed diary entry (Milk, whole, 122 kcal), got %q %v", foodName, tot["calories_kcal"])
	}
}
