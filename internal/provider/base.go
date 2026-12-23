package provider

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/theontho/nutritiontracker/internal/db"
	"github.com/theontho/nutritiontracker/internal/model"
)

const defaultBatchSize = 1000

// ImportStats summarizes the outcome of a dataset import run.
type ImportStats struct {
	Imported      int
	Updated       int
	Skipped       int
	FallbackAdded int
	BySource      map[string]int
	Unresolved    []string
}

// TotalWritten returns the total number of rows inserted or updated.
func (s ImportStats) TotalWritten() int {
	return s.Imported + s.Updated
}

func (s *ImportStats) recordWrite(source string, updated bool) {
	if updated {
		s.Updated++
	} else {
		s.Imported++
	}
	if s.BySource == nil {
		s.BySource = make(map[string]int)
	}
	s.BySource[source]++
}

// ImportOptions configures bulk database import behavior.
type ImportOptions struct {
	BatchSize   int
	DisableFTS  bool
	Progress    func(stats ImportStats)
	OwnerUserID *int64
}

func (o ImportOptions) effectiveBatchSize(fallback int) int {
	if o.BatchSize > 0 {
		return o.BatchSize
	}
	if fallback > 0 {
		return fallback
	}
	return defaultBatchSize
}

// FoodUpserter performs batched upserts into the foods table, matching
// (source, source_code) conflicts while preserving owner_user_id and is_private.
type FoodUpserter struct {
	conn        *sql.DB
	opts        ImportOptions
	batchSize   int
	ftsPaused   bool
	tx          *sql.Tx
	existsStmt  *sql.Stmt
	upsertStmt  *sql.Stmt
	insertStmt  *sql.Stmt
	pending     int
	closed      bool
	upsertQuery string
	insertQuery string
}

var foodMetaColumns = []string{
	"source",
	"source_code",
	"owner_user_id",
	"is_private",
	"name",
	"brand",
	"barcode",
	"image_url",
	"serving_quantity",
	"serving_unit",
	"serving_size_text",
	"ingredients_text",
	"allergens_tags",
	"dietary_tags",
	"categories_tags",
	"labels_tags",
	"countries_tags",
	"nutriscore_grade",
	"nova_group",
	"product_quantity",
	"product_quantity_unit",
	"base_quantity",
	"base_unit",
	"density_g_per_ml",
}

func buildFoodSQLQueries() (insertSQL, upsertSQL string) {
	allCols := make([]string, 0, len(foodMetaColumns)+len(model.NutrientFields))
	allCols = append(allCols, foodMetaColumns...)
	allCols = append(allCols, model.NutrientFields...)

	placeholders := make([]string, len(allCols))
	for i := range placeholders {
		placeholders[i] = "?"
	}

	colList := strings.Join(allCols, ", ")
	valList := strings.Join(placeholders, ", ")

	insertSQL = fmt.Sprintf(
		"INSERT INTO foods (%s) VALUES (%s) RETURNING id",
		colList,
		valList,
	)

	updates := make([]string, 0, len(allCols))
	for _, col := range allCols {
		switch col {
		case "source", "source_code":
			continue
		case "owner_user_id":
			updates = append(updates, "owner_user_id = COALESCE(foods.owner_user_id, excluded.owner_user_id)")
		case "is_private":
			updates = append(updates, "is_private = foods.is_private")
		default:
			updates = append(updates, fmt.Sprintf("%s = excluded.%s", col, col))
		}
	}
	updates = append(updates, "updated_at = datetime('now')")

	upsertSQL = fmt.Sprintf(
		"INSERT INTO foods (%s) VALUES (%s) "+
			"ON CONFLICT(source, source_code) WHERE source_code IS NOT NULL "+
			"DO UPDATE SET %s RETURNING id",
		colList,
		valList,
		strings.Join(updates, ", "),
	)
	return insertSQL, upsertSQL
}

// NewFoodUpserter creates a batched upserter on conn.
// When opts.DisableFTS is true, FTS triggers are dropped for bulk speed and
// rebuilt when Close is called.
func NewFoodUpserter(ctx context.Context, conn *sql.DB, opts ImportOptions) (*FoodUpserter, error) {
	if err := db.SeedFoodSources(ctx, conn); err != nil {
		return nil, fmt.Errorf("seed food sources: %w", err)
	}
	if !opts.DisableFTS {
		if err := db.EnsureFTS(ctx, conn); err != nil {
			return nil, fmt.Errorf("ensure fts: %w", err)
		}
	}

	insertSQL, upsertSQL := buildFoodSQLQueries()
	u := &FoodUpserter{
		conn:        conn,
		opts:        opts,
		batchSize:   opts.effectiveBatchSize(defaultBatchSize),
		insertQuery: insertSQL,
		upsertQuery: upsertSQL,
	}

	if opts.DisableFTS {
		if err := pauseFTSTriggers(ctx, conn); err != nil {
			return nil, err
		}
		u.ftsPaused = true
	}

	if err := u.beginBatch(ctx); err != nil {
		if u.ftsPaused {
			_ = resumeFTSTriggers(ctx, conn)
		}
		return nil, err
	}

	return u, nil
}

func pauseFTSTriggers(ctx context.Context, conn *sql.DB) error {
	for _, name := range []string{"foods_ai", "foods_ad", "foods_au"} {
		if _, err := conn.ExecContext(ctx, "DROP TRIGGER IF EXISTS "+name); err != nil {
			return fmt.Errorf("drop FTS trigger %s: %w", name, err)
		}
	}
	return nil
}

func resumeFTSTriggers(ctx context.Context, conn *sql.DB) error {
	const restoreSQL = `
CREATE VIRTUAL TABLE IF NOT EXISTS foods_fts USING fts5(
	name, brand,
	content='foods',
	content_rowid='id',
	tokenize='porter unicode61'
);
CREATE TRIGGER IF NOT EXISTS foods_ai AFTER INSERT ON foods BEGIN
	INSERT INTO foods_fts(rowid, name, brand) VALUES (new.id, new.name, new.brand);
END;
CREATE TRIGGER IF NOT EXISTS foods_ad AFTER DELETE ON foods BEGIN
	INSERT INTO foods_fts(foods_fts, rowid, name, brand) VALUES ('delete', old.id, old.name, old.brand);
END;
CREATE TRIGGER IF NOT EXISTS foods_au AFTER UPDATE ON foods BEGIN
	INSERT INTO foods_fts(foods_fts, rowid, name, brand) VALUES ('delete', old.id, old.name, old.brand);
	INSERT INTO foods_fts(rowid, name, brand) VALUES (new.id, new.name, new.brand);
END;
INSERT INTO foods_fts(foods_fts) VALUES('rebuild');
`
	if _, err := conn.ExecContext(ctx, restoreSQL); err != nil {
		return fmt.Errorf("rebuild foods_fts: %w", err)
	}
	return nil
}

func (u *FoodUpserter) beginBatch(ctx context.Context) error {
	tx, err := u.conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin import batch: %w", err)
	}
	ok := false
	defer func() {
		if !ok {
			_ = tx.Rollback()
		}
	}()

	existsStmt, err := tx.PrepareContext(
		ctx,
		"SELECT id FROM foods WHERE source = ? AND source_code = ?",
	)
	if err != nil {
		return fmt.Errorf("prepare exists lookup: %w", err)
	}
	defer func() {
		if !ok {
			_ = existsStmt.Close()
		}
	}()

	upsertStmt, err := tx.PrepareContext(ctx, u.upsertQuery)
	if err != nil {
		return fmt.Errorf("prepare upsert statement: %w", err)
	}
	defer func() {
		if !ok {
			_ = upsertStmt.Close()
		}
	}()

	insertStmt, err := tx.PrepareContext(ctx, u.insertQuery)
	if err != nil {
		return fmt.Errorf("prepare insert statement: %w", err)
	}

	ok = true
	u.tx = tx
	u.existsStmt = existsStmt
	u.upsertStmt = upsertStmt
	u.insertStmt = insertStmt
	u.pending = 0
	return nil
}

func (u *FoodUpserter) closeStmts() {
	if u.insertStmt != nil {
		_ = u.insertStmt.Close()
		u.insertStmt = nil
	}
	if u.upsertStmt != nil {
		_ = u.upsertStmt.Close()
		u.upsertStmt = nil
	}
	if u.existsStmt != nil {
		_ = u.existsStmt.Close()
		u.existsStmt = nil
	}
}

func foodSQLArgs(food *model.FoodCreate, ownerUserID *int64) ([]any, error) {
	if err := food.NormalizeAndValidate(); err != nil {
		return nil, err
	}

	allergensJSON, err := marshalTags(food.AllergensTags)
	if err != nil {
		return nil, err
	}
	dietaryJSON, err := marshalTags(food.DietaryTags)
	if err != nil {
		return nil, err
	}
	categoriesJSON, err := marshalTags(food.CategoriesTags)
	if err != nil {
		return nil, err
	}
	labelsJSON, err := marshalTags(food.LabelsTags)
	if err != nil {
		return nil, err
	}
	countriesJSON, err := marshalTags(food.CountriesTags)
	if err != nil {
		return nil, err
	}

	var sourceCode any
	if food.SourceCode != nil && *food.SourceCode != "" {
		sourceCode = *food.SourceCode
	}

	isPrivate := 0
	if food.IsPrivate {
		isPrivate = 1
	}

	baseQty := 100.0
	if food.BaseQuantity != nil {
		baseQty = *food.BaseQuantity
	}
	baseUnit := food.BaseUnit
	if baseUnit == "" {
		baseUnit = "g"
	}

	args := make([]any, 0, len(foodMetaColumns)+len(model.NutrientFields))
	args = append(args,
		food.Source,
		sourceCode,
		ownerUserID,
		isPrivate,
		food.Name,
		nullableStr(food.Brand),
		nullableStr(food.Barcode),
		nullableStr(food.ImageURL),
		nullableFloat(food.ServingQuantity),
		nullableStr(food.ServingUnit),
		nullableStr(food.ServingSizeText),
		nullableStr(food.IngredientsText),
		allergensJSON,
		dietaryJSON,
		categoriesJSON,
		labelsJSON,
		countriesJSON,
		nullableStr(food.NutriscoreGrade),
		nullableInt(food.NovaGroup),
		nullableFloat(food.ProductQuantity),
		nullableStr(food.ProductQuantityUnit),
		baseQty,
		baseUnit,
		nullableFloat(food.DensityGPerML),
	)
	args = append(args, food.Nutrients.SQLValues()...)
	return args, nil
}

func marshalTags(tags []string) (string, error) {
	if len(tags) == 0 {
		return "[]", nil
	}
	b, err := json.Marshal(tags)
	if err != nil {
		return "", fmt.Errorf("marshal tags: %w", err)
	}
	return string(b), nil
}

func nullableStr(p *string) any {
	if p == nil {
		return nil
	}
	return *p
}

func nullableFloat(p *float64) any {
	if p == nil || math.IsNaN(*p) || math.IsInf(*p, 0) {
		return nil
	}
	return *p
}

func nullableInt(p *int) any {
	if p == nil {
		return nil
	}
	return *p
}

// Upsert inserts or updates a single food record within the current batch.
// It returns the row ID and whether an existing (source, source_code) row was updated.
func (u *FoodUpserter) Upsert(ctx context.Context, food *model.FoodCreate) (int64, bool, error) {
	if u.closed {
		return 0, false, errors.New("food upserter is closed")
	}
	args, err := foodSQLArgs(food, u.opts.OwnerUserID)
	if err != nil {
		return 0, false, err
	}

	var id int64
	updated := false
	hasSourceCode := food.SourceCode != nil && *food.SourceCode != ""
	if hasSourceCode {
		var existingID int64
		lookupErr := u.existsStmt.QueryRowContext(ctx, food.Source, *food.SourceCode).Scan(&existingID)
		if lookupErr == nil {
			updated = true
		} else if !errors.Is(lookupErr, sql.ErrNoRows) {
			return 0, false, fmt.Errorf("lookup existing food (%s, %s): %w", food.Source, *food.SourceCode, lookupErr)
		}
		if err := u.upsertStmt.QueryRowContext(ctx, args...).Scan(&id); err != nil {
			return 0, false, fmt.Errorf("upsert food (%s, %s): %w", food.Source, *food.SourceCode, err)
		}
	} else {
		if err := u.insertStmt.QueryRowContext(ctx, args...).Scan(&id); err != nil {
			return 0, false, fmt.Errorf("insert food %q: %w", food.Name, err)
		}
	}

	u.pending++
	if u.pending >= u.batchSize {
		if err := u.Flush(ctx); err != nil {
			return id, updated, err
		}
	}
	return id, updated, nil
}

// Flush commits the current batch transaction and starts a fresh one.
func (u *FoodUpserter) Flush(ctx context.Context) error {
	if u.closed || u.tx == nil {
		return nil
	}
	u.closeStmts()
	if err := u.tx.Commit(); err != nil {
		u.tx = nil
		return fmt.Errorf("commit import batch: %w", err)
	}
	u.tx = nil
	u.pending = 0
	return u.beginBatch(ctx)
}

// Abort rolls back any uncommitted batch and restores FTS triggers if paused.
func (u *FoodUpserter) Abort(ctx context.Context) {
	if u.closed {
		return
	}
	u.closed = true
	u.closeStmts()
	if u.tx != nil {
		_ = u.tx.Rollback()
		u.tx = nil
	}
	if u.ftsPaused {
		_ = resumeFTSTriggers(ctx, u.conn)
		u.ftsPaused = false
	}
}

// Close commits any remaining rows and rebuilds FTS if it was paused.
func (u *FoodUpserter) Close(ctx context.Context) error {
	if u.closed {
		return nil
	}
	u.closed = true
	u.closeStmts()
	var commitErr error
	if u.tx != nil {
		if err := u.tx.Commit(); err != nil {
			commitErr = fmt.Errorf("commit final import batch: %w", err)
		}
		u.tx = nil
	}
	var ftsErr error
	if u.ftsPaused {
		ftsErr = resumeFTSTriggers(ctx, u.conn)
		u.ftsPaused = false
	}
	if commitErr != nil {
		return commitErr
	}
	return ftsErr
}

// UpsertFood upserts a single food record in its own transaction.
func UpsertFood(ctx context.Context, conn *sql.DB, food *model.FoodCreate, ownerUserID *int64) (int64, bool, error) {
	u, err := NewFoodUpserter(ctx, conn, ImportOptions{
		BatchSize:   1,
		OwnerUserID: ownerUserID,
	})
	if err != nil {
		return 0, false, err
	}
	id, updated, err := u.Upsert(ctx, food)
	if err != nil {
		u.Abort(ctx)
		return 0, false, err
	}
	if err := u.Close(ctx); err != nil {
		return id, updated, err
	}
	return id, updated, nil
}

// --- Numeric parsing & unit conversion helpers ---

var unitFactorsToGrams = map[string]float64{
	"kg":  1000.0,
	"g":   1.0,
	"mg":  0.001,
	"ug":  0.000001,
	"mcg": 0.000001,
}

// NormalizeUnitString canonicalizes a unit string, converting Unicode micro signs to "u".
func NormalizeUnitString(unit string) string {
	s := strings.TrimSpace(strings.ToLower(unit))
	s = strings.ReplaceAll(s, "\u00b5", "u")
	s = strings.ReplaceAll(s, "\u03bc", "u")
	return s
}

// ConvertMassUnit converts value from sourceUnit to targetUnit (g, mg, ug/mcg, kg, or kcal->kcal).
func ConvertMassUnit(value float64, sourceUnit, targetUnit string) (float64, error) {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, fmt.Errorf("non-finite value %v", value)
	}
	src := NormalizeUnitString(sourceUnit)
	dst := NormalizeUnitString(targetUnit)
	if src == dst {
		return value, nil
	}
	if src == "kcal" || dst == "kcal" {
		return 0, fmt.Errorf("cannot convert %q to %q", sourceUnit, targetUnit)
	}
	srcFactor, okSrc := unitFactorsToGrams[src]
	if !okSrc {
		return 0, fmt.Errorf("unknown source unit %q", sourceUnit)
	}
	dstFactor, okDst := unitFactorsToGrams[dst]
	if !okDst {
		return 0, fmt.Errorf("unknown target unit %q", targetUnit)
	}
	return value * srcFactor / dstFactor, nil
}

// KJToKcal converts kilojoules to kilocalories rounded to 1 decimal place.
func KJToKcal(kj float64) float64 {
	return math.Round((kj/4.184)*10) / 10
}

// Round2 rounds a float64 to 2 decimal places.
func Round2(v float64) float64 {
	return math.Round(v*100) / 100
}

// ParseNumeric parses a food composition cell value into *float64.
// It handles numeric types, JSON numbers, strings with comma decimals,
// parenthesized estimates ("(0.07)"), trace markers ("Tr" -> 0.0),
// below-limit markers ("<0.1" -> 0.0), unknown markers ("N", "-", "NULL", "n/a" -> nil),
// and rejects NaN/Inf.
func ParseNumeric(raw any) *float64 {
	if raw == nil {
		return nil
	}
	switch v := raw.(type) {
	case float64:
		return finiteFloatPtr(v)
	case float32:
		return finiteFloatPtr(float64(v))
	case int:
		return finiteFloatPtr(float64(v))
	case int64:
		return finiteFloatPtr(float64(v))
	case int32:
		return finiteFloatPtr(float64(v))
	case uint:
		return finiteFloatPtr(float64(v))
	case uint64:
		return finiteFloatPtr(float64(v))
	case json.Number:
		f, err := v.Float64()
		if err != nil {
			return nil
		}
		return finiteFloatPtr(f)
	case string:
		return ParseNumericString(v)
	default:
		return ParseNumericString(fmt.Sprint(raw))
	}
}

// ParseNumericString parses a string value from a food composition dataset.
func ParseNumericString(raw string) *float64 {
	text := strings.TrimSpace(raw)
	if text == "" {
		return nil
	}
	lower := strings.ToLower(text)
	switch lower {
	case "n", "-", "--", "—", "null", "n/a", "na", "nd":
		return nil
	case "tr", "trace":
		return FloatPtr(0)
	}
	// Parenthesized estimate, e.g. "(0.07)".
	if strings.HasPrefix(text, "(") && strings.HasSuffix(text, ")") {
		text = strings.TrimSpace(text[1 : len(text)-1])
		if text == "" {
			return nil
		}
	}
	// Below-limit-of-quantification value, e.g. "<0.1" or "< 0.5", represents trace (0.0).
	if strings.HasPrefix(text, "<") {
		bound := normalizeDecimalString(strings.TrimSpace(text[1:]))
		f, err := strconv.ParseFloat(bound, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f < 0 {
			return nil
		}
		return FloatPtr(0)
	}
	normalized := normalizeDecimalString(text)
	f, err := strconv.ParseFloat(normalized, 64)
	if err != nil {
		return nil
	}
	return finiteFloatPtr(f)
}

func normalizeDecimalString(s string) string {
	if strings.Contains(s, ",") {
		if strings.Contains(s, ".") {
			// Thousands separator comma with decimal dot, e.g. "1,234.5".
			return strings.ReplaceAll(s, ",", "")
		}
		// European comma decimal, e.g. "12,5".
		if strings.Count(s, ",") == 1 {
			return strings.ReplaceAll(s, ",", ".")
		}
	}
	return s
}

func finiteFloatPtr(v float64) *float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return nil
	}
	return &v
}

// ParseStrictFloat parses a plain numeric string (dot or comma decimal) without
// treating "Tr" or "<0.1" specially.
func ParseStrictFloat(raw string) *float64 {
	text := strings.TrimSpace(raw)
	if text == "" {
		return nil
	}
	f, err := strconv.ParseFloat(normalizeDecimalString(text), 64)
	if err != nil {
		return nil
	}
	return finiteFloatPtr(f)
}

// StrPtr returns a pointer to s, or nil if s is empty.
func StrPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// FloatPtr returns a pointer to a copy of v.
func FloatPtr(v float64) *float64 {
	return &v
}

// IntPtr returns a pointer to a copy of v.
func IntPtr(v int) *int {
	return &v
}

func trimBOM(s string) string {
	return strings.TrimPrefix(s, "\ufeff")
}
