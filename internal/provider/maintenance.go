package provider

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"

	"github.com/theontho/nutritiontracker/internal/db"
	"github.com/theontho/nutritiontracker/internal/model"
)

// SnapshotCatalogVersionKey is the hash key stored inside food_snapshot JSON
// to detect when a food's catalog values have changed since the snapshot was saved.
const SnapshotCatalogVersionKey = "_catalog_version"

var netCarbDeductions = []string{"fiber_g", "sugar_alcohol_g", "allulose_g"}

// PersonalTables is the FK-ordered list of user personal tables copied by MigratePersonalData.
var PersonalTables = []string{
	"diary_entries",
	"recipes",
	"weight_entries",
	"journal_entries",
	"event_types",
	"events",
	"step_observations",
	"daily_activity",
	"kitchen_inventory_items",
	"favorite_meals",
	"favorite_meal_ingredients",
	"shopping_list_items",
}

const legacyUSDASource = "food_data_central"

var modernUSDASources = []string{
	"usda_fndds",
	"usda_foundation",
	"usda_sr_legacy",
	"usda_branded",
}

// MergeResult reports the outcome of MergeFoodNutrients.
type MergeResult struct {
	TargetFoodID          int64
	ReferenceFoodID       int64
	SharedNutrients       int
	MergedFields          []string
	DiaryEntriesRefreshed int
}

// RecomputeResult reports how many diary entries and recipes were refreshed.
type RecomputeResult struct {
	DiaryEntries int
	Recipes      int
}

// RepointFoodRef summarizes the source or destination food in RepointResult.
type RepointFoodRef struct {
	FoodID     int64
	Name       string
	Source     string
	SourceCode *string
}

// RepointResult reports the outcome of RepointDiaryEntry.
type RepointResult struct {
	EntryID   int64
	Grams     float64
	From      RepointFoodRef
	To        RepointFoodRef
	Nutrients map[string]any
}

// RebuildOptions configures RebuildFoodDatabase.
type RebuildOptions struct {
	OutputPath         string
	ExistingDBPath     string
	Overwrite          bool
	SRLegacyJSONPath   string
	FoundationJSONPath string
	FoundationCSVDir   string
	FNDDSJSONPath      string
	BrandedJSONPath    string
	CoFIDPath          string
	AFCDPath           string
	CNFDir             string
	FridaPath          string
	CronometerPath     string
	OFFParquetPath     string
	OFFJSONLPath       string
	OFFCountry         string
	DisableFTS         bool
	DefaultUserID      int64
}

// RebuildResult summarizes a RebuildFoodDatabase run.
type RebuildResult struct {
	DatasetStats  map[string]ImportStats
	Migrated      map[string]int
	Recomputed    RecomputeResult
	TotalImported int
}

// --- Snapshot & nutrient calculation helpers ---

func marshalCompactJSON(v any) (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "", err
	}
	return strings.TrimSuffix(buf.String(), "\n"), nil
}

func numericFromMap(m map[string]any, key string) (float64, bool) {
	v, ok := m[key]
	if !ok || v == nil {
		return 0, false
	}
	f := ParseNumeric(v)
	if f == nil {
		return 0, false
	}
	return *f, true
}

func effectiveNutrientValue(values map[string]any, field string) (float64, bool) {
	if v, ok := numericFromMap(values, field); ok {
		return v, true
	}
	if field != "net_carbs_g" {
		return 0, false
	}
	carbs, ok := numericFromMap(values, "carbs_g")
	if !ok {
		return 0, false
	}
	var deductions float64
	for _, name := range netCarbDeductions {
		if d, has := numericFromMap(values, name); has {
			deductions += d
		}
	}
	net := carbs - deductions
	if net < 0 {
		net = 0
	}
	return net, true
}

// ScaleNutrients scales all 169 nutrient fields by factor, rounding to 2 decimals.
func ScaleNutrients(values map[string]any, factor float64) map[string]any {
	result := make(map[string]any, len(model.NutrientFields))
	for _, field := range model.NutrientFields {
		v, ok := effectiveNutrientValue(values, field)
		if !ok {
			result[field] = nil
		} else {
			result[field] = Round2(v * factor)
		}
	}
	return result
}

// SumNutrients sums nutrient maps across items, matching app/services/nutrients.py.
func SumNutrients(items []map[string]any, emptyIsZero bool) map[string]any {
	result := make(map[string]any, len(model.NutrientFields))
	for _, field := range model.NutrientFields {
		var sum float64
		count := 0
		for _, item := range items {
			if v, ok := numericFromMap(item, field); ok {
				sum += v
				count++
			}
		}
		switch {
		case count > 0:
			result[field] = Round2(sum)
		case len(items) == 0 && emptyIsZero:
			result[field] = 0.0
		default:
			result[field] = nil
		}
	}
	return result
}

// ComputeEntryNutrients computes total nutrients for a food at the given gram weight.
func ComputeEntryNutrients(food map[string]any, grams float64) map[string]any {
	return ScaleNutrients(food, grams/100.0)
}

// ComputeRecipeNutrients computes per-100g and per-serving recipe nutrients.
func ComputeRecipeNutrients(
	ingredients []map[string]any,
	totalWeightG, servings float64,
) (per100, perServing map[string]any) {
	scaled := make([]map[string]any, 0, len(ingredients))
	for _, ing := range ingredients {
		snap, _ := ing["food_snapshot"].(map[string]any)
		grams, _ := numericFromMap(ing, "grams")
		scaled = append(scaled, ScaleNutrients(snap, grams/100.0))
	}
	totals := SumNutrients(scaled, true)
	return ScaleNutrients(totals, 100.0/totalWeightG), ScaleNutrients(totals, 1.0/servings)
}

// BuildFoodSnapshot builds a food snapshot map with a deterministic SHA-256 _catalog_version.
func BuildFoodSnapshot(food map[string]any) (map[string]any, error) {
	snapshot := make(map[string]any, len(food))
	for k, v := range food {
		if k == "created_at" || k == "updated_at" {
			continue
		}
		snapshot[k] = v
	}
	serialized, err := marshalCompactJSON(snapshot)
	if err != nil {
		return nil, fmt.Errorf("marshal food snapshot: %w", err)
	}
	sum := sha256.Sum256([]byte(serialized))
	snapshot[SnapshotCatalogVersionKey] = "sha256:" + hex.EncodeToString(sum[:])
	return snapshot, nil
}

// --- Dynamic SQL row helpers ---

type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func loadFoodRow(ctx context.Context, q queryer, foodID int64) (map[string]any, error) {
	rows, err := q.QueryContext(ctx, "SELECT * FROM foods WHERE id = ?", foodID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return nil, sql.ErrNoRows
	}
	m, err := scanCurrentRow(rows, cols)
	if err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return m, nil
}

func scanAllRowMaps(ctx context.Context, q queryer, query string, args ...any) ([]map[string]any, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	var out []map[string]any
	for rows.Next() {
		m, err := scanCurrentRow(rows, cols)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func scanCurrentRow(rows *sql.Rows, cols []string) (map[string]any, error) {
	vals := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	if err := rows.Scan(ptrs...); err != nil {
		return nil, err
	}
	m := make(map[string]any, len(cols))
	for i, col := range cols {
		if b, ok := vals[i].([]byte); ok {
			m[col] = string(b)
		} else {
			m[col] = vals[i]
		}
	}
	return m, nil
}

func floatsClose(a, b float64) bool {
	const tol = 1e-9
	return math.Abs(a-b) <= math.Max(tol*math.Max(math.Abs(a), math.Abs(b)), tol)
}

type diaryEntryRef struct {
	id    int64
	grams float64
}

func loadDiaryEntryGrams(ctx context.Context, q queryer, foodID int64) ([]diaryEntryRef, error) {
	rows, err := q.QueryContext(
		ctx,
		"SELECT id, grams FROM diary_entries WHERE food_id = ? ORDER BY id",
		foodID,
	)
	if err != nil {
		return nil, fmt.Errorf("query diary entries for food %d: %w", foodID, err)
	}
	defer func() { _ = rows.Close() }()

	var entries []diaryEntryRef
	for rows.Next() {
		var e diaryEntryRef
		if err := rows.Scan(&e.id, &e.grams); err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return entries, nil
}

func queryInt64Column(ctx context.Context, q queryer, query string) ([]int64, error) {
	rows, err := q.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []int64
	for rows.Next() {
		var v int64
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

type recipeRecomputeRow struct {
	id           int64
	servings     float64
	totalWeightG float64
	ingredients  string
}

func loadRecipesForRecompute(ctx context.Context, q queryer) ([]recipeRecomputeRow, error) {
	rows, err := q.QueryContext(
		ctx,
		"SELECT id, servings, total_weight_g, ingredients FROM recipes ORDER BY id",
	)
	if err != nil {
		return nil, fmt.Errorf("query recipes for recompute: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var recipes []recipeRecomputeRow
	for rows.Next() {
		var r recipeRecomputeRow
		if err := rows.Scan(&r.id, &r.servings, &r.totalWeightG, &r.ingredients); err != nil {
			return nil, err
		}
		recipes = append(recipes, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return recipes, nil
}

// --- 1. MergeFoodNutrients ---

// MergeFoodNutrients fills missing nutrient columns on targetFoodID using values
// from referenceFoodID, only when every overlapping reported nutrient agrees.
// All diary entries referencing targetFoodID have their snapshots and totals refreshed.
func MergeFoodNutrients(
	ctx context.Context,
	conn *sql.DB,
	targetFoodID, referenceFoodID int64,
) (*MergeResult, error) {
	if targetFoodID == referenceFoodID {
		return nil, errors.New("target and reference food must differ")
	}

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin merge transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	target, err := loadFoodRow(ctx, tx, targetFoodID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("no target food %d", targetFoodID)
	}
	if err != nil {
		return nil, fmt.Errorf("load target food %d: %w", targetFoodID, err)
	}

	reference, err := loadFoodRow(ctx, tx, referenceFoodID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("no reference food %d", referenceFoodID)
	}
	if err != nil {
		return nil, fmt.Errorf("load reference food %d: %w", referenceFoodID, err)
	}

	var shared []string
	var mismatches []string
	var merged []string

	for _, field := range model.NutrientFields {
		tVal, tHas := numericFromMap(target, field)
		rVal, rHas := numericFromMap(reference, field)
		switch {
		case tHas && rHas:
			shared = append(shared, field)
			if !floatsClose(tVal, rVal) {
				mismatches = append(mismatches, field)
			}
		case !tHas && rHas:
			merged = append(merged, field)
		}
	}

	if len(shared) == 0 {
		return nil, errors.New("foods have no overlapping reported nutrients")
	}
	if len(mismatches) > 0 {
		return nil, fmt.Errorf("foods disagree on overlapping nutrients: %s", strings.Join(mismatches, ", "))
	}

	if len(merged) > 0 {
		sets := make([]string, len(merged))
		args := make([]any, 0, len(merged)+1)
		for i, field := range merged {
			sets[i] = field + " = ?"
			args = append(args, reference[field])
		}
		args = append(args, targetFoodID)
		if _, err := tx.ExecContext(
			ctx,
			fmt.Sprintf("UPDATE foods SET %s, updated_at = datetime('now') WHERE id = ?", strings.Join(sets, ", ")),
			args...,
		); err != nil {
			return nil, fmt.Errorf("update merged nutrients on food %d: %w", targetFoodID, err)
		}
	}

	updatedFood, err := loadFoodRow(ctx, tx, targetFoodID)
	if err != nil {
		return nil, fmt.Errorf("reload target food %d: %w", targetFoodID, err)
	}
	snapshot, err := BuildFoodSnapshot(updatedFood)
	if err != nil {
		return nil, err
	}
	snapshotJSON, err := marshalCompactJSON(snapshot)
	if err != nil {
		return nil, err
	}

	entries, err := loadDiaryEntryGrams(ctx, tx, targetFoodID)
	if err != nil {
		return nil, err
	}

	foodName := mapString(updatedFood, "name")
	for _, entry := range entries {
		nutrients := ComputeEntryNutrients(updatedFood, entry.grams)
		nutrientsJSON, err := marshalCompactJSON(nutrients)
		if err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(
			ctx,
			`UPDATE diary_entries
			 SET food_snapshot = ?, food_name = ?, nutrients_total = ?,
			     updated_at = datetime('now')
			 WHERE id = ?`,
			snapshotJSON, foodName, nutrientsJSON, entry.id,
		); err != nil {
			return nil, fmt.Errorf("refresh diary entry %d: %w", entry.id, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit merge: %w", err)
	}

	return &MergeResult{
		TargetFoodID:          targetFoodID,
		ReferenceFoodID:       referenceFoodID,
		SharedNutrients:       len(shared),
		MergedFields:          merged,
		DiaryEntriesRefreshed: len(entries),
	}, nil
}

// --- 2. MigratePersonalData ---

func tableColumns(ctx context.Context, q queryer, table string) ([]string, error) {
	rows, err := q.QueryContext(ctx, fmt.Sprintf("PRAGMA table_info(%s)", table))
	if err != nil {
		return nil, fmt.Errorf("pragma table_info(%s): %w", table, err)
	}
	defer func() { _ = rows.Close() }()

	var cols []string
	for rows.Next() {
		var cid int
		var name, colType string
		var notNull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			return nil, err
		}
		cols = append(cols, name)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return cols, nil
}

func tableNames(ctx context.Context, q queryer) (map[string]bool, error) {
	rows, err := q.QueryContext(ctx, "SELECT name FROM sqlite_master WHERE type = 'table'")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	names := make(map[string]bool)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names[name] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return names, nil
}

func commonColumns(src, dst []string) []string {
	dstSet := make(map[string]bool, len(dst))
	for _, c := range dst {
		dstSet[c] = true
	}
	var common []string
	for _, c := range src {
		if dstSet[c] {
			common = append(common, c)
		}
	}
	return common
}

func insertMapRow(
	ctx context.Context,
	tx *sql.Tx,
	table string,
	row map[string]any,
	cols []string,
	overrides map[string]any,
) (int64, error) {
	included := make([]string, 0, len(cols))
	placeholders := make([]string, 0, len(cols))
	args := make([]any, 0, len(cols))
	for _, col := range cols {
		if val, ok := overrides[col]; ok {
			included = append(included, col)
			placeholders = append(placeholders, "?")
			args = append(args, val)
			continue
		}
		if val, ok := row[col]; ok {
			included = append(included, col)
			placeholders = append(placeholders, "?")
			args = append(args, val)
		}
	}
	query := fmt.Sprintf(
		"INSERT INTO %s (%s) VALUES (%s)",
		table,
		strings.Join(included, ", "),
		strings.Join(placeholders, ", "),
	)
	res, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, fmt.Errorf("insert into %s: %w", table, err)
	}
	return res.LastInsertId()
}

func findOrCopyFood(
	ctx context.Context,
	source *sql.DB,
	targetTx *sql.Tx,
	sourceFoodID int64,
	foodCols []string,
	foodIDMap map[int64]int64,
) error {
	if _, ok := foodIDMap[sourceFoodID]; ok {
		return nil
	}

	food, err := loadFoodRow(ctx, source, sourceFoodID)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("diary entry references missing source food %d", sourceFoodID)
	}
	if err != nil {
		return fmt.Errorf("load source food %d: %w", sourceFoodID, err)
	}

	foodSource := mapString(food, "source")
	sourceCodeRaw, hasCode := food["source_code"]
	if hasCode && sourceCodeRaw != nil {
		sourceCode := mapString(food, "source_code")
		if foodSource == legacyUSDASource {
			placeholders := make([]string, len(modernUSDASources))
			args := make([]any, 0, len(modernUSDASources)+1)
			args = append(args, sourceCode)
			for i, s := range modernUSDASources {
				placeholders[i] = "?"
				args = append(args, s)
			}
			matches, err := scanAllRowMaps(
				ctx,
				targetTx,
				fmt.Sprintf(
					"SELECT id, source FROM foods WHERE source_code = ? AND source IN (%s) ORDER BY id",
					strings.Join(placeholders, ", "),
				),
				args...,
			)
			if err != nil {
				return err
			}
			if len(matches) > 1 {
				srcs := make([]string, len(matches))
				for i, m := range matches {
					srcs[i] = mapString(m, "source")
				}
				return fmt.Errorf(
					"ambiguous modern USDA match for FDC %s: %s",
					sourceCode, strings.Join(srcs, ", "),
				)
			}
			if len(matches) == 1 {
				matchedID, ok := matches[0]["id"].(int64)
				if !ok {
					return fmt.Errorf("unexpected id type %T", matches[0]["id"])
				}
				foodIDMap[sourceFoodID] = matchedID
				return nil
			}
		}

		var existingID int64
		err := targetTx.QueryRowContext(
			ctx,
			"SELECT id FROM foods WHERE source = ? AND source_code = ?",
			foodSource, sourceCode,
		).Scan(&existingID)
		if err == nil {
			foodIDMap[sourceFoodID] = existingID
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}

	insertCols := make([]string, 0, len(foodCols))
	for _, col := range foodCols {
		if col != "id" {
			insertCols = append(insertCols, col)
		}
	}
	newID, err := insertMapRow(ctx, targetTx, "foods", food, insertCols, nil)
	if err != nil {
		return err
	}
	foodIDMap[sourceFoodID] = newID
	return nil
}

func migrateUsers(ctx context.Context, source *sql.DB, targetTx *sql.Tx) (int, error) {
	srcTables, err := tableNames(ctx, source)
	if err != nil {
		return 0, err
	}
	dstTables, err := tableNames(ctx, targetTx)
	if err != nil {
		return 0, err
	}
	if !srcTables["users"] || !dstTables["users"] {
		return 0, nil
	}

	srcCols, err := tableColumns(ctx, source, "users")
	if err != nil {
		return 0, err
	}
	dstCols, err := tableColumns(ctx, targetTx, "users")
	if err != nil {
		return 0, err
	}
	common := commonColumns(srcCols, dstCols)
	if len(common) == 0 {
		return 0, nil
	}

	rows, err := scanAllRowMaps(ctx, source, "SELECT * FROM users ORDER BY id")
	if err != nil {
		return 0, err
	}
	placeholders := make([]string, len(common))
	for i := range placeholders {
		placeholders[i] = "?"
	}
	query := fmt.Sprintf(
		"INSERT OR REPLACE INTO users (%s) VALUES (%s)",
		strings.Join(common, ", "),
		strings.Join(placeholders, ", "),
	)
	for _, row := range rows {
		args := make([]any, len(common))
		for i, col := range common {
			args[i] = row[col]
		}
		if _, err := targetTx.ExecContext(ctx, query, args...); err != nil {
			return 0, fmt.Errorf("migrate user row: %w", err)
		}
	}
	return len(rows), nil
}

// MigratePersonalData copies users, custom/referenced foods, and all personal
// tracker tables from sourcePath into a freshly built targetPath database.
func MigratePersonalData(ctx context.Context, sourcePath, targetPath string) (map[string]int, error) {
	source, err := openSQLiteReadOnly(sourcePath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = source.Close() }()

	target, err := db.Open(targetPath) //nolint:contextcheck // db.Open has no context parameter
	if err != nil {
		return nil, err
	}
	defer func() { _ = target.Close() }()

	return MigratePersonalDataDB(ctx, source, target)
}

// MigratePersonalDataDB copies personal data between two open *sql.DB connections.
func MigratePersonalDataDB(ctx context.Context, source, target *sql.DB) (map[string]int, error) {
	targetTx, err := target.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin migrate transaction: %w", err)
	}
	defer func() { _ = targetTx.Rollback() }()

	for _, table := range PersonalTables {
		var count int
		if err := targetTx.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&count); err != nil {
			return nil, fmt.Errorf("check target table %s: %w", table, err)
		}
		if count > 0 {
			return nil, fmt.Errorf("target table %s is not empty", table)
		}
	}

	srcFoodCols, err := tableColumns(ctx, source, "foods")
	if err != nil {
		return nil, err
	}
	dstFoodCols, err := tableColumns(ctx, targetTx, "foods")
	if err != nil {
		return nil, err
	}
	commonFoodCols := commonColumns(srcFoodCols, dstFoodCols)
	foodIDMap := make(map[int64]int64)

	userCount, err := migrateUsers(ctx, source, targetTx)
	if err != nil {
		return nil, err
	}

	customIDs, err := queryInt64Column(ctx, source, "SELECT id FROM foods WHERE source = 'custom' ORDER BY id")
	if err != nil {
		return nil, fmt.Errorf("query custom foods: %w", err)
	}

	for _, id := range customIDs {
		if err := findOrCopyFood(ctx, source, targetTx, id, commonFoodCols, foodIDMap); err != nil {
			return nil, err
		}
	}

	diaryFoodIDs, err := queryInt64Column(ctx, source, "SELECT DISTINCT food_id FROM diary_entries")
	if err != nil {
		return nil, fmt.Errorf("query diary food ids: %w", err)
	}

	for _, id := range diaryFoodIDs {
		if err := findOrCopyFood(ctx, source, targetTx, id, commonFoodCols, foodIDMap); err != nil {
			return nil, err
		}
	}

	copied := map[string]int{"users": userCount}
	for _, table := range PersonalTables {
		srcCols, err := tableColumns(ctx, source, table)
		if err != nil {
			return nil, err
		}
		dstCols, err := tableColumns(ctx, targetTx, table)
		if err != nil {
			return nil, err
		}
		common := commonColumns(srcCols, dstCols)

		rows, err := scanAllRowMaps(ctx, source, "SELECT * FROM "+table+" ORDER BY id")
		if err != nil {
			return nil, fmt.Errorf("read source table %s: %w", table, err)
		}
		for _, row := range rows {
			var overrides map[string]any
			if table == "diary_entries" {
				origID, ok := row["food_id"].(int64)
				if !ok {
					return nil, fmt.Errorf("diary_entries row has invalid food_id %T", row["food_id"])
				}
				mappedID, ok := foodIDMap[origID]
				if !ok {
					return nil, fmt.Errorf("unmapped diary_entries food_id %d", origID)
				}
				overrides = map[string]any{"food_id": mappedID}
			}
			if _, err := insertMapRow(ctx, targetTx, table, row, common, overrides); err != nil {
				return nil, err
			}
		}
		copied[table] = len(rows)
	}

	if err := targetTx.Commit(); err != nil {
		return nil, fmt.Errorf("commit personal data migration: %w", err)
	}
	return copied, nil
}

// --- 3. RecomputeNutrientSnapshots ---

// RecomputeNutrientSnapshots refreshes diary_entries and recipes whose saved
// food_snapshot catalog version differs from the current foods table.
func RecomputeNutrientSnapshots(ctx context.Context, conn *sql.DB) (RecomputeResult, error) {
	var res RecomputeResult

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return res, fmt.Errorf("begin recompute transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	diaryRows, err := scanAllRowMaps(ctx, tx, `
		SELECT d.id AS entry_id, d.grams, d.food_snapshot AS saved_food_snapshot, f.*
		FROM diary_entries d
		JOIN foods f ON f.id = d.food_id
		ORDER BY d.id
	`)
	if err != nil {
		return res, fmt.Errorf("query diary entries for recompute: %w", err)
	}

	for _, row := range diaryRows {
		entryID, ok := row["entry_id"].(int64)
		if !ok {
			return res, fmt.Errorf("unexpected entry_id type %T", row["entry_id"])
		}
		grams, ok := numericFromMap(row, "grams")
		if !ok {
			return res, fmt.Errorf("diary entry %d has invalid grams", entryID)
		}
		savedRaw := mapString(row, "saved_food_snapshot")
		delete(row, "entry_id")
		delete(row, "grams")
		delete(row, "saved_food_snapshot")

		var savedSnapshot map[string]any
		if err := json.Unmarshal([]byte(savedRaw), &savedSnapshot); err != nil || savedSnapshot == nil {
			return res, fmt.Errorf("diary entry %d has a malformed food snapshot", entryID)
		}

		snapshot, err := BuildFoodSnapshot(row)
		if err != nil {
			return res, err
		}
		if mapString(savedSnapshot, SnapshotCatalogVersionKey) == mapString(snapshot, SnapshotCatalogVersionKey) {
			continue
		}

		nutrients := ComputeEntryNutrients(row, grams)
		snapshotJSON, err := marshalCompactJSON(snapshot)
		if err != nil {
			return res, err
		}
		nutrientsJSON, err := marshalCompactJSON(nutrients)
		if err != nil {
			return res, err
		}

		if _, err := tx.ExecContext(
			ctx,
			`UPDATE diary_entries
			 SET food_snapshot = ?, food_name = ?, nutrients_total = ?,
			     updated_at = datetime('now')
			 WHERE id = ?`,
			snapshotJSON, mapString(row, "name"), nutrientsJSON, entryID,
		); err != nil {
			return res, fmt.Errorf("update diary entry %d: %w", entryID, err)
		}
		res.DiaryEntries++
	}

	recipes, err := loadRecipesForRecompute(ctx, tx)
	if err != nil {
		return res, err
	}

	for _, rec := range recipes {
		var ingredients []map[string]any
		dec := json.NewDecoder(strings.NewReader(rec.ingredients))
		dec.UseNumber()
		if err := dec.Decode(&ingredients); err != nil {
			return res, fmt.Errorf("decode ingredients for recipe %d: %w", rec.id, err)
		}

		changed := false
		for _, ing := range ingredients {
			foodIDFloat, ok := numericFromMap(ing, "food_id")
			if !ok {
				return res, fmt.Errorf("recipe %d ingredient missing food_id", rec.id)
			}
			foodID := int64(foodIDFloat)
			foodRow, err := loadFoodRow(ctx, tx, foodID)
			if errors.Is(err, sql.ErrNoRows) {
				return res, fmt.Errorf("recipe %d references missing food %d", rec.id, foodID)
			}
			if err != nil {
				return res, err
			}
			snapshot, err := BuildFoodSnapshot(foodRow)
			if err != nil {
				return res, err
			}
			savedSnap, _ := ing["food_snapshot"].(map[string]any)
			if mapString(savedSnap, SnapshotCatalogVersionKey) != mapString(snapshot, SnapshotCatalogVersionKey) {
				ing["food_snapshot"] = snapshot
				changed = true
			}
		}
		if !changed {
			continue
		}

		per100, perServing := ComputeRecipeNutrients(ingredients, rec.totalWeightG, rec.servings)
		ingJSON, err := marshalCompactJSON(ingredients)
		if err != nil {
			return res, err
		}
		per100JSON, err := marshalCompactJSON(per100)
		if err != nil {
			return res, err
		}
		perServingJSON, err := marshalCompactJSON(perServing)
		if err != nil {
			return res, err
		}

		if _, err := tx.ExecContext(
			ctx,
			`UPDATE recipes
			 SET ingredients = ?, nutrients_per_100 = ?,
			     nutrients_per_serving = ?, updated_at = datetime('now')
			 WHERE id = ?`,
			ingJSON, per100JSON, perServingJSON, rec.id,
		); err != nil {
			return res, fmt.Errorf("update recipe %d: %w", rec.id, err)
		}
		res.Recipes++
	}

	if err := tx.Commit(); err != nil {
		return res, fmt.Errorf("commit recompute: %w", err)
	}
	return res, nil
}

// --- 4. RepointDiaryEntry ---

// RepointDiaryEntry relinks a gram-logged diary entry to a different food_id
// and recomputes its food_snapshot, food_name, and nutrients_total.
func RepointDiaryEntry(
	ctx context.Context,
	conn *sql.DB,
	entryID, foodID int64,
) (*RepointResult, error) {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin repoint transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var (
		unit         string
		grams        float64
		origFoodID   int64
		origFoodName string
	)
	err = tx.QueryRowContext(
		ctx,
		"SELECT unit, grams, food_id, food_name FROM diary_entries WHERE id = ?",
		entryID,
	).Scan(&unit, &grams, &origFoodID, &origFoodName)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("no diary entry %d", entryID)
	}
	if err != nil {
		return nil, fmt.Errorf("load diary entry %d: %w", entryID, err)
	}
	if unit != "g" {
		return nil, fmt.Errorf(
			"entry %d is logged in %q; only gram entries can be repointed without a unit conversion",
			entryID, unit,
		)
	}

	food, err := loadFoodRow(ctx, tx, foodID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("no food %d", foodID)
	}
	if err != nil {
		return nil, fmt.Errorf("load food %d: %w", foodID, err)
	}

	snapshot, err := BuildFoodSnapshot(food)
	if err != nil {
		return nil, err
	}
	nutrients := ComputeEntryNutrients(food, grams)
	snapshotJSON, err := marshalCompactJSON(snapshot)
	if err != nil {
		return nil, err
	}
	nutrientsJSON, err := marshalCompactJSON(nutrients)
	if err != nil {
		return nil, err
	}
	foodName := mapString(food, "name")

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE diary_entries
		 SET food_id = ?, food_snapshot = ?, food_name = ?, nutrients_total = ?,
		     updated_at = datetime('now')
		 WHERE id = ?`,
		foodID, snapshotJSON, foodName, nutrientsJSON, entryID,
	); err != nil {
		return nil, fmt.Errorf("update diary entry %d: %w", entryID, err)
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit repoint: %w", err)
	}

	var srcCode *string
	if rawCode, ok := food["source_code"]; ok && rawCode != nil {
		srcCode = StrPtr(mapString(food, "source_code"))
	}

	return &RepointResult{
		EntryID: entryID,
		Grams:   grams,
		From: RepointFoodRef{
			FoodID: origFoodID,
			Name:   origFoodName,
		},
		To: RepointFoodRef{
			FoodID:     foodID,
			Name:       foodName,
			Source:     mapString(food, "source"),
			SourceCode: srcCode,
		},
		Nutrients: nutrients,
	}, nil
}

// --- 5. RebuildFoodDatabase ---

// RebuildFoodDatabase builds a fresh food database from local dataset exports
// (imported worst-first so higher-priority datasets win on conflict) and,
// when ExistingDBPath is provided, migrates personal data and refreshes snapshots.
func RebuildFoodDatabase(ctx context.Context, opts RebuildOptions) (*RebuildResult, error) {
	if opts.OutputPath == "" {
		return nil, errors.New("output path is required")
	}
	if _, err := os.Stat(opts.OutputPath); err == nil {
		if !opts.Overwrite {
			return nil, fmt.Errorf("refusing to overwrite existing database: %s", opts.OutputPath)
		}
		if err := os.Remove(opts.OutputPath); err != nil {
			return nil, fmt.Errorf("remove existing database %s: %w", opts.OutputPath, err)
		}
	}

	defaultUserID := opts.DefaultUserID
	if defaultUserID <= 0 {
		defaultUserID = 1
	}

	conn, err := db.Open(opts.OutputPath) //nolint:contextcheck // db.Open has no context parameter
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()

	if err := db.InitSchema(ctx, conn, defaultUserID); err != nil {
		return nil, err
	}
	if err := db.EnsureFTS(ctx, conn); err != nil {
		return nil, err
	}

	res := &RebuildResult{
		DatasetStats: make(map[string]ImportStats),
	}
	baseOpts := ImportOptions{
		DisableFTS: opts.DisableFTS,
	}

	record := func(label string, s ImportStats) {
		res.DatasetStats[label] = s
		res.TotalImported += s.TotalWritten()
	}

	if opts.SRLegacyJSONPath != "" {
		s, err := ImportUSDA(ctx, conn, opts.SRLegacyJSONPath, USDAImportOptions{
			ImportOptions: baseOpts,
		})
		if err != nil {
			return res, fmt.Errorf("import USDA SR Legacy: %w", err)
		}
		record("usda_sr_legacy", s)
	}

	if opts.FoundationJSONPath != "" {
		s, err := ImportUSDA(ctx, conn, opts.FoundationJSONPath, USDAImportOptions{
			ImportOptions: baseOpts,
			CSVDir:        opts.FoundationCSVDir,
		})
		if err != nil {
			return res, fmt.Errorf("import USDA Foundation: %w", err)
		}
		record("usda_foundation", s)
	}

	if opts.FNDDSJSONPath != "" {
		s, err := ImportUSDA(ctx, conn, opts.FNDDSJSONPath, USDAImportOptions{
			ImportOptions: baseOpts,
		})
		if err != nil {
			return res, fmt.Errorf("import USDA FNDDS: %w", err)
		}
		record("usda_fndds", s)
	}

	if opts.BrandedJSONPath != "" {
		s, err := ImportUSDA(ctx, conn, opts.BrandedJSONPath, USDAImportOptions{
			ImportOptions: baseOpts,
		})
		if err != nil {
			return res, fmt.Errorf("import USDA Branded: %w", err)
		}
		record("usda_branded", s)
	}

	if opts.CoFIDPath != "" {
		s, err := ImportCoFID(ctx, conn, opts.CoFIDPath, baseOpts)
		if err != nil {
			return res, fmt.Errorf("import CoFID: %w", err)
		}
		record("cofid", s)
	}

	if opts.AFCDPath != "" {
		s, err := ImportAFCD(ctx, conn, opts.AFCDPath, baseOpts)
		if err != nil {
			return res, fmt.Errorf("import AFCD: %w", err)
		}
		record("afcd", s)
	}

	if opts.CNFDir != "" {
		s, err := ImportCNF(ctx, conn, opts.CNFDir, baseOpts)
		if err != nil {
			return res, fmt.Errorf("import CNF: %w", err)
		}
		record("cnf", s)
	}

	if opts.FridaPath != "" {
		s, err := ImportFrida(ctx, conn, opts.FridaPath, baseOpts)
		if err != nil {
			return res, fmt.Errorf("import Frida: %w", err)
		}
		record("frida", s)
	}

	if opts.CronometerPath != "" {
		s, err := ImportCronometer(ctx, conn, opts.CronometerPath, baseOpts)
		if err != nil {
			return res, fmt.Errorf("import Cronometer: %w", err)
		}
		record("cronometer", s)
	}

	if opts.OFFParquetPath != "" {
		s, err := ImportOFFParquet(ctx, conn, opts.OFFParquetPath, OFFImportOptions{
			ImportOptions: baseOpts,
			Country:       opts.OFFCountry,
		})
		if err != nil {
			return res, fmt.Errorf("import OFF Parquet: %w", err)
		}
		record("open_food_facts_parquet", s)
	}

	if opts.OFFJSONLPath != "" {
		s, err := ImportOFFJSONL(ctx, conn, opts.OFFJSONLPath, OFFImportOptions{
			ImportOptions: baseOpts,
			Country:       opts.OFFCountry,
		})
		if err != nil {
			return res, fmt.Errorf("import OFF JSONL: %w", err)
		}
		record("open_food_facts_jsonl", s)
	}

	if opts.ExistingDBPath != "" {
		src, err := openSQLiteReadOnly(opts.ExistingDBPath)
		if err != nil {
			return res, fmt.Errorf("open existing DB %s: %w", opts.ExistingDBPath, err)
		}
		migrated, migErr := MigratePersonalDataDB(ctx, src, conn)
		closeErr := src.Close()
		if migErr != nil {
			return res, fmt.Errorf("migrate personal data: %w", migErr)
		}
		if closeErr != nil {
			return res, fmt.Errorf("close existing DB: %w", closeErr)
		}
		res.Migrated = migrated

		recomputed, err := RecomputeNutrientSnapshots(ctx, conn)
		if err != nil {
			return res, fmt.Errorf("recompute nutrient snapshots: %w", err)
		}
		res.Recomputed = recomputed
	}

	// Verify personal tables list integrity (no-op safeguard).
	_ = slices.Contains(PersonalTables, "diary_entries")

	if err := db.EnsureFTS(ctx, conn); err != nil {
		return res, err
	}
	return res, nil
}
